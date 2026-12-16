package browser

import (
	"context"
	"log/slog"
	"time"

	"mistervision/internal/connection"
	"mistervision/internal/media"
	"mistervision/internal/playback"
)

// mediaNavigation owns adjacent-photo, music, and playlist navigation. It is separate
// from PlaybackController, which owns only the current item's decoder.
type mediaNavigation struct {
	cancel     context.CancelFunc
	generation int
	pending    bool
	paused     bool // Explicit pause intent for the next item. New navigation starts playing.
	nextTrack  int
	queued     *mediaSelection
}

// changing covers both halves of a neighbor change, from lookup to decoder exit.
func (m *mediaNavigation) changing() bool {
	return m.pending || m.queued != nil
}

// reset invalidates delayed lookups and discards any selected successor.
func (m *mediaNavigation) reset() {
	m.cancel()
	m.generation++
	m.pending = false
	m.queued = nil
	m.nextTrack = 0
	m.paused = false
}

// mediaSelection holds a resolved item while the current decoder stops.
type mediaSelection struct {
	parent View
	item   media.Item
}

// playbackOwner identifies who can advance or stop playback. Derive it from
// the current session so it cannot drift out of sync with decoder events.
type playbackOwner uint8

const (
	playbackIdle playbackOwner = iota
	playbackSingle
	playbackLocalSequence
	playbackQueued
)

func (s *browserSession) playbackOwner() playbackOwner {
	switch {
	case s.playbackQueue.active:
		return playbackQueued
	case s.model.MusicQueueActive():
		return playbackLocalSequence
	case s.controller.running && (!s.controller.stoppedByUser || s.model.Current().Detail != nil):
		if s.inPlaylist() {
			return playbackLocalSequence
		}
		return playbackSingle
	case s.localPlaybackPending():
		return playbackLocalSequence
	default:
		return playbackIdle
	}
}

// decoderReadyForInput excludes a retiring decoder, even when its successor
// has already been selected. Pause and Back still apply to the transition.
func (s *browserSession) decoderReadyForInput() bool {
	return s.controller.running && !s.controller.stoppedByUser && s.media.queued == nil && !s.playbackQueue.switching
}

// changeTrack uses the same queue or neighboring item for local and remote
// commands. Standalone video has no previous or next track.
func (s *browserSession) changeTrack(direction int) bool {
	if s.controller.stoppedByUser && !s.playbackQueue.switching {
		return false
	}
	switch s.playbackOwner() {
	case playbackQueued:
		return s.moveQueue(direction, false)
	case playbackLocalSequence:
		if s.media.changing() {
			return false
		}
		s.navigateMedia(direction)
		return true
	default:
		return false
	}
}

// navigateMedia looks for the previous (-1) or next (1) photo, track, or playlist entry.
// Only one neighbor request runs at a time. The displayed item remains selected
// until a matching result arrives and any current decoder has stopped.
func (s *browserSession) navigateMedia(direction int) {
	parent, ok := s.model.Parent()
	if !ok || s.model.Current().Detail == nil || s.media.pending {
		return
	}
	// A pending catalog belongs to the old row. Keep any remote commands
	// for the successor until the change settles.
	s.localQueue.cancelLookup()
	s.media.cancel()
	s.media.generation++
	generation := s.media.generation
	kind := s.model.Current().Detail.Type
	if parent.Location.Kind == "playlist" && kind != "Photo" {
		kind = "playlist"
	}
	rows := s.model.Rows
	work, stop := context.WithCancel(s.ctx)
	s.media.cancel = stop
	s.media.pending = true
	s.media.nextTrack = direction
	s.media.paused = false
	client := s.client
	go func() {
		parent, item, err := adjacentMedia(work, client, parent, kind, direction, rows)
		s.send(work, neighborResult{generation: generation, parent: parent, item: item, err: err})
	}()
}

func (s *browserSession) startPlayback(startTicks *int64, paused bool) {
	s.cancelQueueRequests()
	s.startItemPlayback(playback.Request{Item: *s.model.Current().Detail, StartTicks: startTicks}, paused)
}

func (s *browserSession) startPreviewPlayback(startTicks *int64) {
	s.cancelQueueRequests()
	item := *s.model.Current().Detail
	preview := s.previewTracks()
	if preview.tracks.RunTimeTicks > 0 {
		item.RunTimeTicks = preview.tracks.RunTimeTicks
	}
	s.startItemPlayback(playback.Request{Item: item, StartTicks: startTicks, InitialTracks: preview.initial(), VideoSourceID: preview.tracks.SourceID}, false)
}

func (s *browserSession) startItemPlayback(request playback.Request, paused bool) {
	selected := request.Item
	s.preview.reset()
	if selected.Type != "Audio" || !(s.playbackQueue.active && s.options.playbackMenu()) {
		s.options.close()
	}
	if !s.message.preserveOnPlayback {
		s.message = browserMessage{}
	}
	s.music.levels = playback.AudioLevels{}

	if selected.Type != "Audio" {
		s.output.Clear()
		s.selection.cancel()
		s.selection.generation++
	}
	s.model.EndMusicQueue()
	if selected.Type == "Audio" {
		s.model.StartMusicQueue()
	}
	s.controller.Start(request, paused, time.Now())
	s.loadSegments(selected)
	s.chapters.visible = false
	s.loadChapters(&selected, request.StartTicks)
	s.preparePostPlay(selected)
	s.media.paused = false
	s.prepareLocalQueue()
	s.media.nextTrack = 0
	s.model.Notice = ""
}

// handlePlayback applies decoder feedback, then handles item completion.
// Seek handoffs stay inside the controller and do not advance queues.
func (s *browserSession) handlePlayback(event PlaybackEvent) bool {
	if event.Kind == PlaybackAudioChanged {
		return s.applyAudioChange(event)
	}
	if event.Kind == PlaybackLevels {
		if s.controller.running && event.ID == s.controller.active.id {
			s.music.levels = event.Levels
			s.music.levelTime = time.Now()
		}
		return false
	}
	progressSeen, subtitleLoading := s.controller.state.ProgressSeen, s.controller.subtitleLoading
	transition := s.controller.Handle(event, time.Now())
	if s.setup.Kind != connection.SetupHidden {
		// Consume decoder shutdown and save acknowledgments without
		// restarting navigation or metadata requests for a retired session.
		if transition.Ended {
			s.output.Clear()
		}
		return transition.Ended
	}
	if event.Kind == PlaybackCleanupDone {
		if transition.SavedItemID != "" {
			s.refreshHome()
			if detail := s.model.Current().Detail; detail != nil && detail.ID == transition.SavedItemID {
				s.refreshPreview()
			}
		}
		return false
	}
	// Decoder feedback and server reports precede application on the UI loop.
	// Record accepted transitions so diagnostics distinguish preparation from
	// controls that are ready for input. Ignore stale decoder generations.
	if s.controller.running && event.ID == s.controller.active.id {
		if event.Kind == PlaybackPosition && !progressSeen && s.controller.state.ProgressSeen {
			s.config.Diagnostics.Record("browser.playback-ready", slog.Int("generation", event.ID), slog.Int64("position_ticks", event.Ticks))
		}
		if event.Kind == PlaybackSubtitle && subtitleLoading && !s.controller.subtitleLoading && event.Subtitle.Err == nil {
			s.config.Diagnostics.Record("browser.subtitle", slog.Int("generation", event.ID), slog.Int("index", s.controller.tracks.Selection.SubtitleIndex))
		}
	}
	if s.controller.notice != "" {
		s.model.Notice = s.controller.notice
	}
	return transition.Ended && s.finishPlayback(event.Err, transition.Advance)
}

// finishPlayback releases the item's UI and advances or restores navigation.
// A reporting failure can show a warning and still allow normal advancement.
func (s *browserSession) finishPlayback(completionErr error, advance bool) bool {
	s.output.Clear()
	s.segments.close()
	s.chapters.reset()
	if !(s.playbackQueue.active && s.options.playbackMenu()) || completionErr != nil || s.controller.stoppedByUser {
		s.options.close()
	}
	s.model.Notice = ""
	if completionErr != nil {
		s.showPlaybackError(completionErr)
	}
	if s.controller.item.Type != "Audio" && !media.IsLive(s.controller.item) {
		s.refreshHome()
	}
	if s.showPostPlay(advance) || s.queueEnded(advance) {
		return true
	}
	advance = advance && (s.model.MusicQueueActive() || s.inPlaylist())
	if advance && s.media.queued != nil {
		queued := s.media.queued
		s.media.queued = nil
		return s.selectNeighbor(queued.parent, queued.item)
	} else if advance {
		direction := s.media.nextTrack
		if direction == 0 {
			direction = 1
		}
		s.navigateMedia(direction)
	} else {
		s.localQueue.remote = nil
		s.media.reset()
		wasAudio := s.model.MusicQueueActive()
		s.model.EndMusicQueue()
		if ((wasAudio || s.inPlaylist()) && s.controller.stoppedByUser) || (s.model.Current().Detail != nil && media.IsLive(*s.model.Current().Detail)) {
			s.model.ReturnToParent()
		}
		s.selection.key = ""
		s.loadSelection()
	}

	return true
}

func (s *browserSession) handleNeighbor(r neighborResult) bool {
	if r.generation != s.media.generation {
		return false
	}
	s.media.pending = false
	direction := s.media.nextTrack
	s.media.nextTrack = 0
	if s.controller.running && (s.model.MusicQueueActive() || s.inPlaylist()) {
		if r.item != nil && r.err == nil {
			s.media.queued = &mediaSelection{parent: r.parent, item: *r.item}
			s.chapters.visible = false
			s.controller.StopForTrackChange()
			if !s.controller.running {
				return s.finishPlayback(nil, true)
			}
		}
		if s.media.queued == nil {
			s.replayQueueCommands()
		}
		if r.err != nil {
			s.model.Notice = neighborFailure(direction, "track")
		}
		return false
	}
	if r.err == nil && r.item != nil {
		return s.selectNeighbor(r.parent, *r.item)
	}
	if r.err != nil {
		s.localQueue.remote = nil
		s.model.Notice = neighborFailure(direction, "item")
		s.model.EndMusicQueue()
	} else if s.model.MusicQueueActive() || s.inPlaylist() {
		s.model.ReturnToParent()
		s.loadSelection()
		// A queued addition can start playback after the final local item.
		s.replayQueueCommands()
	}
	return true
}

// selectNeighbor commits the row once, whether the lookup or decoder finished first.
func (s *browserSession) selectNeighbor(parent View, item media.Item) bool {
	if !s.model.SelectAdjacent(parent, item) {
		return false
	}
	s.selection.key = ""
	s.loadSelection()
	if item.Type == "Audio" || s.inPlaylist() {
		s.startItemPlayback(playback.Request{Item: item, StartTicks: new(int64)}, s.media.paused)
		s.replayQueueCommands()
	}
	return true
}

// inPlaylist describes list membership, including an idle video preview.
// Use playbackOwner for commands that require active or pending playback.
func (s *browserSession) inPlaylist() bool {
	parent, ok := s.model.Parent()
	item := s.model.Current().Detail
	return ok && parent.Location.Kind == "playlist" && item != nil && playback.Supported(*item) && !media.IsLive(*item)
}

// localPlaybackPending identifies a local track transition, excluding photos
// and canceled playback. Its pause intent remains valid between decoders.
func (s *browserSession) localPlaybackPending() bool {
	return !s.controller.stoppedByUser && s.media.changing() &&
		(s.model.MusicQueueActive() || s.inPlaylist())
}

// wantsPause reads intent from the owner of the next audible playback.
func (s *browserSession) wantsPause() bool {
	if s.playbackQueue.switching {
		return s.playbackQueue.paused
	}
	if s.localPlaybackPending() {
		return s.media.paused
	}
	return s.controller.wantsPause()
}

// setPaused routes local and remote intent to playback or its pending successor.
// While lookup runs, the current decoder also pauses so it does not keep playing
// after the user presses Pause. A stopping decoder receives no further commands.
func (s *browserSession) setPaused(paused bool, now time.Time) bool {
	changed := paused != s.wantsPause()
	switch {
	case s.playbackQueue.switching:
		s.playbackQueue.paused = paused
	case s.localPlaybackPending():
		s.media.paused = paused
		if s.media.queued == nil && s.controller.running {
			s.controller.SetPaused(paused)
		}
	case s.controller.running && !s.controller.stoppedByUser:
		s.controller.SetPaused(paused)
	default:
		return false
	}
	if changed {
		s.controller.state.showTransport(paused, now)
	}
	return true
}
