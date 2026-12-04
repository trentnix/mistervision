package browser

import (
	"time"

	"mistervision/internal/playback"
)

// stageNextAudio publishes the current natural successor without moving the
// queue. A new selection, repeat mode, or shuffle order replaces old lookahead.
func (s *browserSession) stageNextAudio() {
	c, q := s.controller, &s.playbackQueue
	p := &c.active
	if p.nextAudio == nil {
		return
	}
	var next playback.AudioEntry
	// Delay prefetch on long tracks so the server is less likely to time out
	// an idle stream before the decoder takes it.
	const lookaheadTicks = 20 * 10000000
	radioBoundary := q.radio != "" && q.queue.Index()+1 == q.queue.Len()
	if c.running && !c.stoppedByUser && q.active && !q.switching && !radioBoundary &&
		q.queue.Current().ID == c.item.ID && c.item.RunTimeTicks-c.state.PositionTicks <= lookaheadTicks {
		// A value copy borrows entries and moves only its cursor.
		queue := q.queue
		if queue.Move(1, true) {
			entry := queue.Current()
			if item := q.items[entry.ID]; entry.ID != "" && item.Type == "Audio" {
				next = playback.AudioEntry{Key: entry.Key, Item: item}
			}
		}
	}
	if next.Key == p.nextAudioKey {
		return
	}
	p.nextAudioKey = next.Key
	select {
	case <-p.nextAudio:
	default:
	}
	p.nextAudio <- next
}

// applyAudioChange moves the browser to the exact occurrence already accepted
// by the decoder and producing position feedback. A user stop or explicit skip
// still owns the next transition.
func (s *browserSession) applyAudioChange(event PlaybackEvent) bool {
	c, q := s.controller, &s.playbackQueue
	if !c.running || event.ID != c.active.id || c.stoppedByUser || !q.active || q.switching {
		return false
	}
	for i := 0; i < q.queue.Len(); i++ {
		entry := q.queue.EntryAt(i)
		if entry.Key != event.Key || entry.ID != event.Item.ID {
			continue
		}
		q.queue.Select(i)
		c.item = event.Item
		c.active.nextAudioKey = ""
		c.state.ProgressSeen = false
		c.state.PositionTicks = 0
		c.state.LastAdvance = time.Now()
		s.music.levels = playback.AudioLevels{}
		s.showQueueItem(event.Item)
		s.publishRemoteQueue()
		return true
	}
	// A remote replacement can discard occurrences while audio EOF is being
	// handled. Resume from the queue selected by that replacement.
	s.switchQueueItem()
	return true
}
