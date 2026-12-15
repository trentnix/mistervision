package playback

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"mistervision/internal/media"
	playerapi "mistervision/internal/player"
)

const decoderStartupTimeout = 30 * time.Second

// playbackSession owns one server play session. Its loop updates decoder
// state and queues snapshots to progressReporter without waiting for HTTP.
type playbackSession struct {
	trace                 *playbackTrace
	tracks                VideoTracks
	client                media.Playback
	item                  media.Item
	start                 int64
	audioDurationReported bool
	audioHandoffPending   bool
	stream                media.PreparedStream
	liveTV                bool
	state                 media.PlayState
	played, started       bool
	reporter              *progressReporter
	reports               *ReportOrder
	preferences           *Preferences
	preferenceKey         string
}

// rememberChoices saves only choices used by a running recorded video.
// Preparation failures and canceled replacements must not replace saved choices.
func (s *playbackSession) rememberChoices() {
	if s.started && !s.liveTV && s.item.Type != "Audio" {
		s.preferences.save(s.preferenceKey, s.tracks)
	}
}

// finish follows decoder, output, and source cleanup. Stop/save and stream
// release remain ordered, but an explicit handoff lets them outlive Run.
func (s *playbackSession) finish(failed bool, async <-chan struct{}, cleanupDone func()) bool {
	var reportFailed bool
	if s.reporter != nil {
		reportFailed = s.reporter.finish(s.state, s.started, s.played, failed, async)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if s.reporter != nil {
			<-s.reporter.done
		}
		s.releaseStream()
		if cleanupDone != nil {
			cleanupDone()
		}
	}()
	select {
	case <-async:
	case <-done:
	}
	return reportFailed
}

// releaseStream gives backend cleanup its own deadline even when the playback
// context or final progress report timed out.
func (s *playbackSession) releaseStream() {
	if s.stream.Release == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.stream.Release(ctx)
}

// update converts decoder seconds to an item position using the session offset.
// The first accepted position ends the startup timeout and starts reporting.
// Once video starts, paused feedback cannot advance its saved position.
func (s *playbackSession) update(seconds float64, position func(int64), startup *time.Timer) {
	if s.state.IsPaused && s.started && s.item.Type != "Audio" {
		return
	}
	s.state.PositionTicks = s.start + int64(seconds*10000000)
	if !s.liveTV && s.item.RunTimeTicks > 0 {
		s.state.PositionTicks = min(s.state.PositionTicks, s.item.RunTimeTicks)
	}
	if position != nil {
		position(s.state.PositionTicks)
	}
	if !s.started {
		s.started = true
		s.trace.record("playback.first-position", slog.Int64("position_ticks", s.state.PositionTicks))
		startup.Stop()
		s.reporter.start(s.state, s.reports, s.preferenceKey)
		s.rememberChoices()
	}
}

// report queues the latest state after playback starts. Periodic reports also
// save recorded media's resume position. Queueing cannot wait for HTTP.
func (s *playbackSession) report(save bool) {
	if s.started {
		s.reporter.progress(s.state, save, s.played)
	}
}

// control dispatches a playback command on the session loop. Pause state
// changes after command delivery. Picture state waits for player acknowledgment.
// Seeking here applies only to audio. Video seeks replace the session.
func (s *playbackSession) control(p *playerProcess, callbacks Callbacks, control Control, startup *time.Timer) {
	switch control.Kind {
	case SetPicture:
		setter, ok := p.decoder.(playerapi.PictureSetter)
		if !ok || s.item.Type == "Audio" || control.Picture > PictureZoom43 || setter.SetPicture(p.control, control.Picture, control.Request) != nil {
			if callbacks.Picture != nil {
				callbacks.Picture(PictureResult{Request: control.Request, Err: errors.New("cannot change picture mode")})
			}
		}
	case Report:
		if s.started {
			s.report(false)
		}
	case TogglePause, SetPaused, Resume:
		paused := !s.state.IsPaused
		if control.Kind != TogglePause {
			paused = control.Kind == SetPaused
		}
		if paused == s.state.IsPaused {
			return
		}
		if p.pause(paused) != nil {
			return
		}
		s.state.IsPaused = paused
		s.trace.record("playback.pause", slog.Bool("paused", paused))
		if !s.started || s.audioHandoffPending {
			if paused {
				startup.Stop()
			} else {
				startup.Reset(decoderStartupTimeout)
			}
		}
		if callbacks.Paused != nil {
			callbacks.Paused(paused)
		}
		s.report(false)
	case SeekAudioStep, SeekAudioRelative:
		if s.item.Type != "Audio" || !s.started || (control.Kind == SeekAudioStep && control.Seconds != -10 && control.Seconds != 10) {
			return
		}
		seeker, ok := p.decoder.(playerapi.AudioSeeker)
		var err error
		if !ok {
			err = errors.New("music seeking requires the audio helper or MPlayer")
		} else if seeker.Seek(p.control, control.Seconds) != nil {
			err = errors.New("cannot seek music")
		} else {
			p.poll()
		}
		if err != nil && callbacks.ControlError != nil {
			callbacks.ControlError(err)
		}
	case Refresh:
		if s.state.IsPaused {
			p.refresh()
		}
	default:
		if callbacks.ControlError != nil {
			callbacks.ControlError(errors.New("unsupported playback command"))
		}
	}
}

// monitor consumes process completion exactly once. Cancellation and startup
// timeout reap the decoder before returning the final track to Run for cleanup.
func (s *playbackSession) monitor(ctx context.Context, cancel context.CancelFunc, p *playerProcess, request Request, meter playerapi.Meter, continuation *audioContinuation) (*playbackSession, error) {
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	report := time.NewTicker(10 * time.Second)
	defer report.Stop()
	startup := time.NewTimer(decoderStartupTimeout)
	defer startup.Stop()
	var audioTimer *time.Ticker
	var audioTick <-chan time.Time
	if meter != nil {
		audioTimer = time.NewTicker(50 * time.Millisecond)
		audioTick = audioTimer.C
		defer audioTimer.Stop()
	}
	loader := subtitleLoader{results: make(chan SubtitleResult, 1)}
	defer loader.stop()
	if s.tracks.ClientSubtitles && s.tracks.Text == nil {
		if sub, ok := s.tracks.Stream("Subtitle", s.tracks.Selection.SubtitleIndex); ok && sub.ClientSubtitle() {
			loader.start(ctx, s.client, s.item.ID, s.tracks.SourceID, sub.Index, 0)
		}
	}
	controls := request.Controls
	videoStarted := p.videoStarted
	var nextAudio <-chan AudioEntry
	var preparedAudio <-chan *preparedAudio
	if continuation != nil {
		nextAudio, preparedAudio = continuation.entries, continuation.results
	}
	for {
		select {
		case entry, ok := <-nextAudio:
			if !ok {
				nextAudio = nil
			}
			continuation.prepare(entry)
		case next := <-preparedAudio:
			continuation.accept(next)
			if s.started && continuation.ready == next {
				continuation.prime(p)
			}
		case text := <-p.captions:
			if s.liveTV && request.Callbacks.Caption != nil {
				request.Callbacks.Caption(text)
			}
		case result := <-p.pictures:
			if result.Err == nil {
				s.tracks.Picture = result.Mode
				s.rememberChoices()
			}
			if request.Callbacks.Picture != nil {
				request.Callbacks.Picture(result)
			}
		case result := <-loader.results:
			if result.serial != loader.serial {
				continue
			}
			if result.Err == nil {
				s.tracks.Selection.SubtitleIndex = result.Index
				s.tracks.Text = result.Text
				index := result.Index
				s.state.SubtitleStreamIndex = &index
				s.report(false)
				s.rememberChoices()
			}
			if request.Callbacks.Subtitle != nil {
				request.Callbacks.Subtitle(result)
			}
		case <-audioTick:
			levels := AudioLevels{}
			if !s.state.IsPaused {
				levels = meter.Levels()
			}
			if request.Callbacks.Levels != nil {
				request.Callbacks.Levels(levels)
			}
		case levels := <-p.levels:
			if s.state.IsPaused {
				levels = AudioLevels{}
			}
			if request.Callbacks.Levels != nil {
				request.Callbacks.Levels(levels)
			}
		case format := <-p.videoFormat:
			s.trace.videoFormat("playback.decoder-input", format)
		case <-videoStarted:
			videoStarted = nil
			s.trace.record("playback.first-frame")
			if request.Callbacks.VideoStarted != nil {
				request.Callbacks.VideoStarted()
			}
		case control, ok := <-controls:
			if !ok {
				controls = nil
				continue
			}
			if control.Kind == SelectSubtitle {
				sub, ok := s.tracks.Stream("Subtitle", control.Index)
				if s.tracks.ClientSubtitles && (control.Index == -1 || ok && sub.ClientSubtitle()) {
					loader.start(ctx, s.client, s.item.ID, s.tracks.SourceID, control.Index, control.Request)
				}
			} else {
				s.control(p, request.Callbacks, control, startup)
			}
		case waiting := <-p.buffering:
			s.trace.buffering(waiting)
			if request.Callbacks.Buffering != nil {
				request.Callbacks.Buffering(waiting)
			}
		case feedback := <-p.progress:
			s = s.applyProgress(ctx, p, request.Callbacks, startup, continuation, feedback, true)
		case <-poll.C:
			p.poll()
		case <-report.C:
			s.trace.record("playback.progress", slog.Int64("position_ticks", s.state.PositionTicks), slog.Bool("paused", s.state.IsPaused))
			s.report(true)
		case <-startup.C:
			s.trace.record("playback.startup-timeout")
			cancel()
			s.trace.decoderExit(<-p.done)
			return s, ErrStartupTimeout
		case <-ctx.Done():
			cancel()
			s.trace.decoderExit(<-p.done)
			return s, nil
		case err := <-p.done:
			s.trace.decoderExit(err)
			// Reap first, then apply all progress already parsed from the final output.
			for len(p.progress) > 0 {
				s = s.applyProgress(ctx, p, request.Callbacks, startup, continuation, <-p.progress, false)
			}
			select {
			case format := <-p.videoFormat:
				s.trace.videoFormat("playback.decoder-input", format)
			default:
			}
			if ctx.Err() != nil {
				return s, nil
			}
			if !s.started {
				return s, ErrNotStarted
			}
			if err != nil {
				return s, ErrInterrupted
			}
			s.played = s.played || !s.liveTV && s.item.RunTimeTicks > 0 && s.state.PositionTicks >= s.item.RunTimeTicks-2*10000000
			return s, nil
		}
	}
}

// applyProgress receives positions and source changes in decoder order.
// A final drain can apply feedback without sending commands to a reaped process.
func (s *playbackSession) applyProgress(ctx context.Context, p *playerProcess, callbacks Callbacks, startup *time.Timer, continuation *audioContinuation, value playerapi.Feedback, running bool) *playbackSession {
	switch value.Kind {
	case playerapi.FeedbackPosition:
		duration := s.audioDuration(value.Duration)
		if !s.started && continuation != nil {
			if continuation.active != nil {
				if ctx.Err() != nil {
					return s
				}
				continuation.startTrack(ctx, s, duration, callbacks)
				duration = 0 // The handoff already sent the track with its duration.
			} else if running {
				_ = continuation.decoder.EnableAudioContinuation(p.control)
				continuation.prime(p)
			}
		}
		if duration > 0 && callbacks.AudioDuration != nil {
			callbacks.AudioDuration(duration)
		}
		s.update(value.Position, callbacks.Position, startup)
	case playerapi.FeedbackAudioNext:
		if running && continuation != nil {
			continuation.reply(ctx, p, s.started)
			if continuation.accepted != nil {
				// The previous track no longer has a startup deadline. Guard
				// the interval before the player acknowledges the successor.
				s.audioHandoffPending = true
				if !s.state.IsPaused {
					startup.Reset(decoderStartupTimeout)
				}
			}
		}
	case playerapi.FeedbackAudioChanged:
		if continuation != nil && ctx.Err() == nil {
			s = continuation.advance(s, p.source, startup)
			if running {
				p.poll()
			}
		}
	}
	return s
}

// audioDuration reports the total when it first becomes known for this track.
// Decoder estimates are for presentation. Server reporting uses catalog metadata.
func (s *playbackSession) audioDuration(seconds float64) int64 {
	if s.item.Type != "Audio" || s.audioDurationReported {
		return 0
	}
	duration := s.item.RunTimeTicks
	if duration <= 0 && seconds > 0 && seconds < 1e9 {
		duration = int64(seconds * 10000000)
	}
	s.audioDurationReported = duration > 0
	return duration
}
