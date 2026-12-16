package browser

import (
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// PlaybackController coordinates one item's playback on the browser event loop.
// Call its methods from that loop only. Decoder goroutines return PlaybackEvents
// through the launch bridge instead of mutating controller state.
//
// Library navigation and music queues belong to the browser. Drawing and framebuffer
// ownership belong to the renderer and output adapters.
type PlaybackController struct {
	// State stays private. Rendering receives a value snapshot.
	segments        []media.Segment
	segmentPrompt   segmentPrompt
	tracks          playback.VideoTracks
	trackOptions    playback.TrackOptions
	picker          trackPicker
	captions        captionState
	subtitleDelay   time.Duration
	subtitleRequest int
	subtitleLoading bool
	state           playbackState
	item            media.Item
	launch          playbackLaunch

	// The active decoder may be stopping while a replacement is being prepared.
	// A zero process ID means that slot has no decoder.
	active        playbackProcess
	pending       playbackProcess
	running       bool // Remains true across a seek, even between decoder processes.
	stoppedByUser bool
	saves         map[int]videoSave // Decoder generation -> outstanding video cleanup.

	seekPhase      seekPhase
	pendingTarget  int64                // Offset requested by the pending replacement.
	pauseRequested bool                 // User intent. Decoder feedback and seek pauses never change it.
	pendingPause   playback.ControlKind // Explicit pause/resume awaiting command delivery.
	notice         string
	pictureRequest int
	picturePending bool
}

func newPlaybackController(launch playbackLaunch) *PlaybackController {
	return &PlaybackController{launch: launch}
}

// videoSave tracks cleanup separately from the optional confirmed resume point.
// A seek or a new item can start before an older decoder finishes reporting.
type videoSave struct {
	itemID string
	resume *int64
}

// activate tracks cleanup only for decoders that can save recorded video.
// A canceled replacement behind the start gate never owns a resume position.
func (c *PlaybackController) activate(process playbackProcess) {
	c.active = process
	if isVideoPreview(&c.item) {
		if c.saves == nil {
			c.saves = make(map[int]videoSave)
		}
		c.saves[process.id] = videoSave{itemID: c.item.ID}
	}
}

// pendingSave blocks manual watched changes until every save has finished.
// Only a decoder that reported progress can supply a resume position.
func (c *PlaybackController) pendingSave(itemID string) (*int64, bool) {
	pending := false
	for _, save := range c.saves {
		if save.itemID != itemID {
			continue
		}
		pending = true
		if save.resume != nil {
			return save.resume, true
		}
	}
	return nil, pending
}

// rememberPosition supersedes older progress even if this decoder's cleanup
// finished first. A seek destination alone is never a confirmed position.
func (c *PlaybackController) rememberPosition() {
	if !c.state.ProgressSeen || !isVideoPreview(&c.item) {
		return
	}
	for id, save := range c.saves {
		if save.itemID != c.item.ID {
			continue
		}
		save.resume = nil
		if id == c.active.id && (c.stoppedByUser || c.seekPhase != seekInactive) {
			save.resume = new(c.state.PositionTicks)
		}
		c.saves[id] = save
	}
}

// Start begins a new item after the preceding item has finished. The request
// supplies the item, optional start position, and any initial track choices.
func (c *PlaybackController) Start(request playback.Request, paused bool, now time.Time) {
	item := request.Item
	// Reopening immediately must not read the old server resume position while
	// the preceding Stop is still saving the position we already know locally.
	if request.StartTicks == nil && isVideoPreview(&item) {
		request.StartTicks, _ = c.pendingSave(item.ID)
	}
	c.tracks = playback.VideoTracks{TrackOptions: playback.TrackOptions{Selection: media.TrackSelection{AudioIndex: -1, SubtitleIndex: -1}}}
	c.trackOptions = c.tracks.TrackOptions
	c.picker = trackPicker{}
	c.captions = captionState{}
	c.pictureRequest = 0
	c.picturePending = false
	c.subtitleDelay = 0
	c.subtitleRequest = 0
	c.subtitleLoading = false
	c.segments = nil
	c.segmentPrompt = segmentPrompt{}
	c.item = item
	c.pauseRequested = paused
	c.pendingPause = ""
	c.seekPhase = seekInactive
	c.stoppedByUser = false
	c.notice = ""
	c.state = playbackState{
		PlayingVideo: item.Type != "Audio",
		LastAdvance:  now,
	}
	c.activate(c.launch(request))
	c.running = true
}

// Snapshot copies the visible playback state. Later events cannot change it.
func (c *PlaybackController) Snapshot(now time.Time) rendering.PlaybackPresentation {
	presentation := c.state.presentation(&c.item, now)
	presentation.Active = c.running
	presentation.Audio = c.item.Type == "Audio"
	if c.running && !c.stoppedByUser && now.Before(c.state.transportUntil) {
		presentation.Transport = c.state.transport
		const fade = 100 * time.Millisecond
		remaining := min(fade, c.state.transportUntil.Sub(now))
		presentation.TransportOpacity = uint8((remaining*255 + fade/2) / fade)
	}
	presentation.Notice = c.notice
	c.trackPresentation(&presentation, now)
	if segment, ok := c.segmentAt(now); ok {
		presentation.SkipLabel = segmentLabel(segment.Kind)
	}
	return presentation
}

// Key handles the track picker, seeking, and overlays for the current decoder.
// The session routes pause, stop, and navigation to the playback owner.
func (c *PlaybackController) Key(key control.Action, now time.Time) {
	if c.picker.visible {
		c.trackKey(key, now)
		return
	}
	if key == control.Select && c.hasTracks() && c.seekPhase == seekInactive {
		c.openTracks()
		return
	}
	if c.seekPhase != seekInactive && key != control.ToggleControls {
		if !media.IsLive(c.item) && (key == control.SeekBackward || key == control.SeekForward) {
			c.retargetSeek(key, now)
		}
		return
	}
	switch key {
	case control.Options:
		c.skipSegment(now)
	case control.SeekBackward, control.SeekForward:
		if c.item.Type == "Audio" {
			c.seekAudio(key)
		} else {
			c.state.seekVideo(&c.item, key, now)
		}
	case control.ToggleControls:
		c.state.ToggleControls(now)
		// Once requested manually, the skip prompt follows the controls.
		c.segmentPrompt.until = time.Time{}
	}
}

func (c *PlaybackController) stopByUser() {
	c.pendingPause = ""
	c.picker.visible = false
	c.stoppedByUser = true
	c.state.HideControls()
	c.clearSeek()
	c.cancelPendingSeek()
	c.active.stopWithAsyncCleanup()
	if c.active.id == 0 {
		// No completion event will arrive if the old decoder already stopped.
		c.finishVideo()
	}
}

// StopForTrackChange cancels any seek before the browser advances a playlist.
// A retargeted seek can be between decoders, with no end event left to wait for.
func (c *PlaybackController) StopForTrackChange() {
	c.picker.visible = false
	c.clearSeek()
	c.cancelPendingSeek()
	c.active.stop()
	if c.active.id == 0 {
		c.finishVideo()
	}
}

// Refresh requests a redraw of paused video after its overlay changes.
// It returns false if the decoder is busy. The caller must retry on a later frame.
func (c *PlaybackController) Refresh() bool {
	return c.sendCommand(playback.Refresh)
}

// sendCommand never blocks the UI loop. The caller can retry on a later event
// when delivery is required, as with pause restoration on a position update.
func (c *PlaybackController) sendCommand(kind playback.ControlKind) bool {
	select {
	case c.active.controls <- playback.Control{Kind: kind}:
		return true
	default:
		return false
	}
}

// finishVideo ends decoder activity without changing browser navigation.
func (c *PlaybackController) finishVideo() {
	c.running = false
	c.state.PlayingVideo = false
	c.state.Paused = false
}

// Close cancels both tracked decoders before waiting, so a gated replacement
// cannot keep shutdown waiting for the original decoder to finish first.
func (c *PlaybackController) Close() {
	c.active.stop()
	c.pending.stop()
	c.active.wait()
	c.pending.wait()
}

// seekAudio uses the decoder's seekable audio source without replacing the
// player or changing pause state. Progress feedback supplies the actual position.
func (c *PlaybackController) seekAudio(key control.Action) {
	if !c.running || !c.state.ProgressSeen {
		return
	}
	seconds := 10
	if key == control.SeekBackward {
		seconds = -seconds
	}
	select {
	case c.active.controls <- playback.Control{Kind: playback.SeekAudioStep, Seconds: seconds}:
	default:
	}
}
