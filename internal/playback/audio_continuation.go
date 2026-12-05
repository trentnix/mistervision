package playback

import (
	"context"
	"sync"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/player"
)

// AudioEntry identifies a queue occurrence. Repeated item IDs can have different keys.
type AudioEntry struct {
	Key  string
	Item media.Item
}

type preparedAudio struct {
	entry   AudioEntry
	serial  uint64
	session *playbackSession
	source  *mediaSource
	cancel  context.CancelFunc
}

func (p *preparedAudio) close() {
	p.cancel()
	p.source.close()
}

type audioContinuation struct {
	ctx                     context.Context
	client                  media.Playback
	config                  Config
	decoder                 player.AudioContinuation
	entries                 <-chan AudioEntry
	results                 chan *preparedAudio
	key                     string
	serial                  uint64
	cancel                  context.CancelFunc
	ready, accepted, active *preparedAudio
	workers                 sync.WaitGroup
	retired                 sync.WaitGroup
	previousReport          <-chan struct{}
}

func newAudioContinuation(ctx context.Context, client media.Playback, config Config, decoder player.AudioContinuation, entries <-chan AudioEntry) *audioContinuation {
	return &audioContinuation{ctx: ctx, client: client, config: config, decoder: decoder, entries: entries, results: make(chan *preparedAudio)}
}

func (a *audioContinuation) discard() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.ready != nil {
		a.ready.close()
		a.retired.Go(a.ready.session.releaseStream)
		a.ready = nil
	}
}

func (a *audioContinuation) prepare(entry AudioEntry) {
	if entry.Key == a.key {
		return
	}
	a.discard()
	a.key = entry.Key
	a.serial++
	serial := a.serial
	if entry.Key == "" || entry.Item.Type != "Audio" {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	a.workers.Go(func() {
		session, err := preparePlayback(ctx, a.client, a.config, Request{Item: entry.Item}, trackPreparation{})
		if err != nil || session == nil {
			return
		}
		source, err := openMedia(ctx, a.client, session.stream.URL, player.URL, a.config.Diagnostics)
		if err != nil {
			session.releaseStream()
			return
		}
		ready := &preparedAudio{entry: entry, serial: serial, session: session, source: source, cancel: cancel}
		select {
		case a.results <- ready:
		case <-ctx.Done():
			ready.close()
			ready.session.releaseStream()
		}
	})
}

// accept closes a result from a superseded request. A canceled worker may
// finish preparing the same occurrence after the user changes the queue twice.
func (a *audioContinuation) accept(next *preparedAudio) {
	if next.serial == a.serial && a.ready == nil {
		a.ready = next
	} else {
		next.close()
		a.retired.Go(next.session.releaseStream)
	}
}

// prime sends the source while the current track is still filling the audio device.
func (a *audioContinuation) prime(process *playerProcess) {
	if a.ready != nil {
		_ = a.decoder.PrepareAudio(process.control, a.ready.source.url)
	}
}

// reply responds while the last samples are still queued in the device.
func (a *audioContinuation) reply(ctx context.Context, process *playerProcess, started bool) {
	if !started {
		_ = a.decoder.ContinueAudio(process.control, "")
		return
	}
	// An update already queued by the browser takes precedence over lookahead.
	select {
	case entry, ok := <-a.entries:
		if ok {
			a.prepare(entry)
		}
	default:
	}
	select {
	case next := <-a.results:
		a.accept(next)
	default:
	}
	if a.ready == nil || ctx.Err() != nil {
		_ = a.decoder.ContinueAudio(process.control, "")
		return
	}
	if a.decoder.ContinueAudio(process.control, a.ready.source.url) != nil {
		return
	}
	a.accepted = a.ready
	a.ready, a.cancel = nil, nil
	a.key = ""
}

// advance switches the decoder loop to a new track. The source is accepted
// here, but the browser and provider do not see a start until position arrives.
func (a *audioContinuation) advance(previous *playbackSession, original *mediaSource, startup *time.Timer) *playbackSession {
	next := a.accepted
	if next == nil {
		return previous
	}
	a.accepted = nil
	if previous.item.RunTimeTicks > 0 && previous.state.PositionTicks >= previous.item.RunTimeTicks-2*10000000 {
		previous.state.PositionTicks = previous.item.RunTimeTicks
		previous.played = true
	}
	a.previousReport = previous.reporter.done
	a.retired.Go(func() {
		if previous.finish(false, nil, nil) {
			previous.trace.record("playback.audio-handoff-report-failed")
		}
	})
	if a.active != nil {
		a.active.close()
	} else {
		original.close()
	}
	a.active = next
	session := next.session
	session.trace = previous.trace
	session.state.CanSeek = previous.state.CanSeek
	session.state.IsPaused = previous.state.IsPaused
	if !session.state.IsPaused {
		startup.Reset(decoderStartupTimeout)
	}
	return session
}

func (a *audioContinuation) startTrack(ctx context.Context, session *playbackSession, duration int64, callbacks Callbacks) {
	session.reporter = progressReporterAfter(ctx, session.stream.Reports, false, a.previousReport)
	session.trace.record("playback.audio-handoff")
	if callbacks.AudioChanged != nil {
		item := session.item
		if item.RunTimeTicks <= 0 {
			item.RunTimeTicks = duration
		}
		callbacks.AudioChanged(a.active.entry.Key, item)
	}
}

// needsFallback reports an attempt that ended before the successor started.
func (a *audioContinuation) needsFallback(session *playbackSession) bool {
	return a.accepted != nil || a.active != nil && !session.started
}

func (a *audioContinuation) close() {
	a.discard()
	if a.active != nil {
		a.active.close()
	}
	if next := a.accepted; next != nil {
		next.close()
		a.retired.Go(next.session.releaseStream)
	}
}

func (a *audioContinuation) wait() {
	a.workers.Wait()
	a.retired.Wait()
}
