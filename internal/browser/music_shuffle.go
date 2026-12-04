package browser

import (
	"context"

	"mistervision/internal/media"
)

// shuffleQueue leaves the artist view intact. Its bounded history supports
// previous/next without changing the library's listing or pagination state.
type shuffleQueue struct {
	library  string
	items    []media.Item
	position int
}

func canShuffle(v View) bool {
	return v.Detail == nil && v.Location.Collection == "music" && v.Item() != nil && (v.Item().Type == "MusicArtist" || v.Location.Kind == "library-albums")
}

func (s *browserSession) startShuffle() {
	s.requests.cancel()
	s.model.Generation++
	s.model.Current().Loading = false
	s.model.Current().fetching = false
	s.shuffle = shuffleQueue{library: s.model.Current().Location.ParentID, position: -1}
	s.fetchShuffle()
}

func (s *browserSession) fetchShuffle() {
	if s.media.pending {
		return
	}
	s.media.cancel()
	s.media.generation++
	generation, library, client := s.media.generation, s.shuffle.library, s.client
	ctx, cancel := context.WithCancel(s.ctx)
	s.media.cancel, s.media.pending = cancel, true
	s.media.paused = false
	s.model.Notice = "Loading shuffle..."
	go func() {
		items, err := client.RandomTracks(ctx, library)
		s.send(ctx, shuffleResult{generation: generation, page: media.Page{Items: items}, err: err})
	}()
}

// cancelShuffleRefill prevents an outstanding random batch from replacing a
// different track selected while the batch was loading.
func (s *browserSession) cancelShuffleRefill() {
	if s.playbackQueue.radio != "" && s.media.pending {
		s.media.cancel()
		s.media.generation++
		s.media.pending = false
		s.shuffle = shuffleQueue{}
	}
}

func (s *browserSession) handleShuffle(r shuffleResult) bool {
	if r.generation != s.media.generation {
		return false
	}
	s.media.pending = false
	s.model.Notice = ""
	if r.err != nil || len(r.page.Items) == 0 {
		if s.playbackQueue.active && s.playbackQueue.radio != "" {
			if !s.controller.running {
				s.endQueue()
			}
			s.model.Notice = messageShuffleMoreFailed
			return true
		}
		if !s.controller.running {
			if s.model.MusicQueueActive() {
				s.model.ReturnToParent()
			}
			s.shuffle = shuffleQueue{}
			s.loadSelection()
		}
		if s.controller.running {
			s.model.Notice = messageShuffleMoreFailed
		} else {
			s.model.Notice = messageShuffleStartFailed
		}
		return true
	}
	if q := &s.playbackQueue; q.active && q.radio != "" {
		current := q.queue.Current().ID
		items := r.page.Items
		if len(items) > 1 && items[0].ID == current {
			items[0], items[1] = items[1], items[0]
		}
		next := min(64, q.queue.Len())
		history := make([]media.Item, 0, next+len(items))
		for i := q.queue.Len() - next; i < q.queue.Len(); i++ {
			history = append(history, q.items[q.queue.EntryAt(i).ID])
		}
		q.replace(append(history, items...), next)
		s.shuffle = shuffleQueue{}
		q.paused = s.media.paused
		s.switchQueueItem()
		return true
	}
	// Keep one previous batch. Avoid an immediate repeat at a batch boundary.
	items := r.page.Items
	if n := len(s.shuffle.items); n > 0 && len(items) > 1 && items[0].ID == s.shuffle.items[n-1].ID {
		items[0], items[1] = items[1], items[0]
	}
	if len(s.shuffle.items) > 64 {
		s.shuffle.items = append([]media.Item(nil), s.shuffle.items[len(s.shuffle.items)-64:]...)
	}
	s.shuffle.position = len(s.shuffle.items)
	s.shuffle.items = append(s.shuffle.items, items...)
	s.selectShuffleTrack()
	return true
}

func (s *browserSession) navigateShuffle(direction int) {
	if s.media.pending {
		return
	}
	next := s.shuffle.position + direction
	if next < 0 {
		return
	}
	if next >= len(s.shuffle.items) {
		s.fetchShuffle()
		return
	}
	s.shuffle.position = next
	s.media.paused = false
	s.selectShuffleTrack()
}

func (s *browserSession) selectShuffleTrack() {
	item := s.shuffle.items[s.shuffle.position]
	if s.controller.running {
		parent, _ := s.model.Parent()
		s.media.queued = &mediaSelection{parent: parent, item: item}
		s.controller.StopForTrackChange()
		return
	}
	if !s.model.MusicQueueActive() {
		s.model.Stack = append(s.model.Stack, View{Title: item.Name, Detail: &item})
	} else {
		s.model.Current().Detail = &item
		s.model.Current().Title = item.Name
	}
	s.selection.key = ""
	s.loadSelection()
	s.startPlayback(nil, s.media.paused)
}
