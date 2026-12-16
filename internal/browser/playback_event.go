package browser

import (
	"errors"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/playback"
)

// PlaybackEvent carries decoder feedback without browser navigation or artwork.
type PlaybackEvent struct {
	Item     media.Item // Audio item committed by a decoder handoff.
	Key      string     // Occurrence key for PlaybackAudioChanged.
	SourceID string     // Resolved file for PlaybackVideoTarget.
	Caption  string     // Latest live caption screen. Empty clears the preceding screen.
	Picture  playback.PictureResult
	Tracks   playback.VideoTracks
	Subtitle playback.SubtitleResult
	Kind     PlaybackEventKind
	ID       int // Decoder generation assigned by the launch bridge.
	Levels   playback.AudioLevels
	Ticks    int64 // Duration, position, or resolved recorded-video start offset.
	Value    bool  // Used by PlaybackPaused and PlaybackBuffering.
	Err      error // Used by PlaybackEnded.
}

// PlaybackEventKind identifies which fields of [PlaybackEvent] are meaningful.
type PlaybackEventKind uint8

const (
	PlaybackPrepared PlaybackEventKind = iota
	PlaybackPosition
	PlaybackPaused
	PlaybackBuffering
	PlaybackEnded
	PlaybackVideoStarted
	PlaybackControlFailed
	PlaybackLevels
	PlaybackCleanupDone
	PlaybackTrackInfo
	PlaybackSubtitle
	PlaybackPicture
	PlaybackCaption
	PlaybackAudioChanged
	PlaybackAudioDuration
	PlaybackVideoTarget
)

// PlaybackTransition tells the browser when to leave playback, advance the
// queue, or refresh a preview after the last outstanding save for an item.
type PlaybackTransition struct {
	Ended       bool
	Advance     bool
	SavedItemID string
}

// Handle applies feedback to the owning decoder. A seek handoff keeps the
// current item open. A failed handoff can end playback without advancing.
func (c *PlaybackController) Handle(event PlaybackEvent, now time.Time) PlaybackTransition {
	if event.ID == 0 {
		return PlaybackTransition{}
	}
	switch event.Kind {
	case PlaybackVideoTarget:
		if c.running && event.ID == c.active.id && !c.stoppedByUser && !c.state.ProgressSeen && !c.state.VideoStarted {
			c.tracks.SourceID = event.SourceID
			c.state.loadingDestination = &event.Ticks
		}
	case PlaybackPicture:
		if !c.running || c.stoppedByUser || event.ID != c.active.id || event.Picture.Request != c.pictureRequest || c.seekPhase != seekInactive {
			return PlaybackTransition{}
		}
		c.picturePending = false
		if event.Picture.Err != nil {
			c.trackOptions.Picture = c.tracks.Picture
			c.notice = messagePictureFailed
		} else {
			c.tracks.Picture = event.Picture.Mode
			c.trackOptions.Picture = event.Picture.Mode
			c.notice = ""
			c.picker.visible = false
		}
	case PlaybackTrackInfo:
		if event.ID == c.pending.id {
			info := event.Tracks
			c.pending.tracks = &info
		} else if c.running && event.ID == c.active.id {
			c.applyVideoTracks(event.Tracks)
		}
	case PlaybackSubtitle:
		if !c.running || c.stoppedByUser || event.ID != c.active.id || c.seekPhase != seekInactive || c.state.SeekTarget != nil || event.Subtitle.Request != c.subtitleRequest {
			return PlaybackTransition{}
		}
		c.subtitleLoading = false
		if event.Subtitle.Err != nil {
			c.notice = messageSubtitleFailed
		} else {
			c.tracks.Selection.SubtitleIndex = event.Subtitle.Index
			c.tracks.Text = event.Subtitle.Text
			picture := c.trackOptions.Picture
			c.trackOptions = c.tracks.TrackOptions
			if c.picturePending {
				c.trackOptions.Picture = picture
			}
			c.notice = ""
			c.picker.visible = false
		}
	case PlaybackCleanupDone:
		save, ok := c.saves[event.ID]
		delete(c.saves, event.ID)
		if !ok || c.running {
			return PlaybackTransition{}
		}
		if _, pending := c.pendingSave(save.itemID); !pending {
			return PlaybackTransition{SavedItemID: save.itemID}
		}
	case PlaybackPrepared:
		c.replacementReady(event.ID, now)
	case PlaybackEnded:
		// A reporting error does not turn a completed item into a failed stream.
		if errors.Is(event.Err, playback.ErrProgress) {
			event.Err = nil
		}
		return c.decoderEnded(event, now)
	default:
		// Playback feedback belongs only to the current decoder.
		if !c.running || event.ID != c.active.id {
			return PlaybackTransition{}
		}
		switch event.Kind {
		case PlaybackCaption:
			if !c.stoppedByUser {
				c.captions.available = true
				c.captions.text = event.Caption
			}
		case PlaybackVideoStarted:
			if !c.state.VideoStarted && c.state.PlayingVideo {
				c.state.VideoStarted = true
				c.state.loadingDestination = nil
				if !c.state.ProgressSeen {
					c.state.LastAdvance = now
					if c.state.SeekTarget == nil {
						c.state.finishSeekControls(now)
					}
				}
			}
		case PlaybackControlFailed:
			if event.Err != nil {
				c.notice = messageControlFailed
			}
		case PlaybackPaused:
			// Feedback describes the decoder, not the user's latest intent.
			c.state.Paused = event.Value
			c.state.LastAdvance = now
		case PlaybackBuffering:
			c.state.Buffering = event.Value
			c.state.BufferingKnown = true
		case PlaybackPosition:
			c.updatePosition(event.Ticks, now)
		case PlaybackAudioDuration:
			if c.item.Type == "Audio" && !c.stoppedByUser && c.item.RunTimeTicks <= 0 && event.Ticks > 0 {
				c.item.RunTimeTicks = event.Ticks
			}
		}
	}
	return PlaybackTransition{}
}

func (c *PlaybackController) replacementReady(id int, now time.Time) {
	if id != c.pending.id {
		return
	}
	c.pending.ready = true
	if c.active.id == 0 {
		c.activatePendingSeek(now)
	} else {
		// Keep the replacement gated until the original's end event arrives.
		c.active.stopWithAsyncCleanup()
	}
}

func (c *PlaybackController) updatePosition(ticks int64, now time.Time) {
	firstPosition := !c.state.ProgressSeen
	if firstPosition && c.state.SeekTarget == nil {
		c.state.loadingDestination = nil
		c.state.finishSeekControls(now)
	}
	if firstPosition || ticks != c.state.PositionTicks {
		c.state.LastAdvance = now
	}
	c.state.ProgressSeen = true
	c.state.PositionTicks = ticks
	c.updateSegmentPrompt(now)
	if firstPosition && c.pauseRequested {
		c.SetPaused(true)
	}
}

func (c *PlaybackController) decoderEnded(event PlaybackEvent, now time.Time) PlaybackTransition {
	if !c.running {
		return PlaybackTransition{}
	}
	if event.ID == c.pending.id {
		// A pending process cannot finish normally: it is still behind its gate.
		c.replacementFailed(event.Err, now)
		return PlaybackTransition{Ended: !c.running}
	}
	if event.ID != c.active.id {
		return PlaybackTransition{}
	}
	c.rememberPosition()
	if c.seekPhase != seekInactive && !c.stoppedByUser {
		c.active = playbackProcess{}
		// Retargeting can leave no replacement while the debounce runs. Do not
		// navigate away or open a gate until the latest replacement is ready.
		if c.pending.id != 0 && c.pending.ready {
			c.activatePendingSeek(now)
		}
		return PlaybackTransition{}
	}
	c.clearSeek()
	c.running = false
	c.state.PlayingVideo = false
	// Keep the music menu through the gap while the browser finds another track.
	if c.item.Type != "Audio" || c.stoppedByUser || event.Err != nil {
		c.state.HideControls()
	}
	c.active.stop()
	c.notice = ""
	return PlaybackTransition{Ended: true, Advance: !c.stoppedByUser && event.Err == nil}
}
