package browser

import (
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
)

// playbackQueue owns local and remote queue entries, metadata, and decoder handoff.
// A replacement waits for decoder cleanup before starting the selected entry.
type playbackQueue struct {
	paused bool
	queue  remote.Queue
	items  map[string]media.Item
	// localRows maps queue occurrence keys to browser rows when adopting a local
	// queue. Repeated media IDs must not move the highlight to their first row.
	localRows map[string]int
	// active gives this queue ownership of track advancement. During switching,
	// Current already identifies the next item while the old decoder stops.
	active, switching bool
	albumList         bool // The album owns navigation while its decoder continues.
	// returnDepth restores the browser stack when the queue ends.
	returnDepth int
	interrupted *Request // Listing to restart after a remote takeover.
	// start is consumed once by the next decoder start. Nil starts at zero.
	start *int64
}

// replace installs one catalog snapshot without changing playback or navigation.
func (q *playbackQueue) replace(items []media.Item, index int) {
	q.items = nil
	q.localRows = nil
	q.queue.Replace(q.remember(items), index)
}

// replaceLocal installs a queue and maps occurrence keys back to listing rows.
func (q *playbackQueue) replaceLocal(catalog localCatalog, index int) {
	q.replace(catalog.items, index)
	q.localRows = make(map[string]int, len(catalog.items))
	for i := range catalog.items {
		row := i
		if catalog.rows != nil {
			row = catalog.rows[i]
		}
		q.localRows[q.queue.EntryAt(i).Key] = row
	}
}

// remember indexes metadata once while preserving duplicate queue occurrences.
func (q *playbackQueue) remember(items []media.Item) []string {
	if q.items == nil {
		q.items = make(map[string]media.Item, len(items))
	}
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
		q.items[item.ID] = item
	}
	return ids
}

func (s *browserSession) activatePlayingQueue() {
	q := &s.playbackQueue
	q.active = true
	q.returnDepth = s.queueReturnDepth()
	s.publishRemoteQueue()
}

// queueReturnDepth preserves idle previews. Active playlist entries, channels
// and songs return to their parent list.
func (s *browserSession) queueReturnDepth() int {
	depth := len(s.model.Stack)
	item := s.model.Current().Detail
	playlistPlaying := s.inPlaylist() && (s.controller.running || s.localPlaybackPending())
	if item != nil && (playlistPlaying || item.Type == "Audio" || media.IsLive(*item)) {
		return max(1, depth-1)
	}
	return depth
}

// openQueueView reserves a player view without overwriting the return screen,
// including when a remote queue takes over an already adopted local movie.
func (s *browserSession) openQueueView() {
	q := &s.playbackQueue
	if !q.active {
		q.returnDepth = s.queueReturnDepth()
		if req := s.requests.current; req.Generation == s.model.Generation && (s.model.Current().fetching || s.model.switchingLibraryView()) {
			q.interrupted = &req
		}
		q.active = true
	}
	if q.returnDepth == len(s.model.Stack) {
		s.model.Stack = append(s.model.Stack, View{})
	}
}

func (s *browserSession) startSelectedQueueItem(offset *int64) {
	// Retire the episode selection before the queue requests artwork.
	s.postPlay.close()
	s.openQueueView()
	s.playbackQueue.start = offset
	s.about.Visible = false
	s.model.ExitConfirm = false
	s.requests.cancel()
	s.model.Generation++
	s.media.reset()
	s.switchQueueItem()
}

// switchQueueItem stops the old decoder before handing off to the selected entry.
func (s *browserSession) switchQueueItem() {
	q := &s.playbackQueue
	q.switching = true
	if s.controller.running {
		s.controller.stopByUser()
		if s.controller.running {
			return
		}
	}
	s.startQueueItem()
}

// startQueueItem updates the browser selection and starts the chosen queue entry.
func (s *browserSession) startQueueItem() {
	q := &s.playbackQueue
	item, ok := q.items[q.queue.Current().ID]
	if !ok {
		s.endQueue()
		return
	}
	q.switching = false
	s.showQueueItem(item)
	start := q.start
	q.start = nil
	if start == nil {
		zero := int64(0)
		start = &zero
	}
	s.publishRemoteQueue()
	s.startItemPlayback(playback.Request{Item: item, StartTicks: start}, q.paused)
}

// showQueueItem updates navigation and artwork for a decoder start or handoff.
func (s *browserSession) showQueueItem(item media.Item) {
	q := &s.playbackQueue
	if q.albumList && (item.Type != "Audio" || item.AlbumID != "" && item.AlbumID != s.model.Current().Location.ParentID) {
		s.reopenAlbumPlayer(item)
	}
	if q.albumList {
		return
	}
	// Appending or reordering can keep an adopted movie playing in its
	// preview. Reserve a new view before the first different item replaces it.
	if q.returnDepth == len(s.model.Stack) {
		if current := s.model.Current().Detail; current != nil && current.ID == item.ID {
			return
		}
		s.openQueueView()
	}
	// Keep a visible library row in step with track changes. Remote queues can
	// contain items from other libraries, so only update an existing matching row.
	if len(s.model.Stack) > 1 {
		parent := &s.model.Stack[len(s.model.Stack)-2]
		row, local := q.localRows[q.queue.Current().Key]
		for i, entry := range parent.Page.Items {
			if entry.ID == item.ID && (!local || parent.Start+i == row) {
				parent.Selected = i
				parent.Target = parent.Start + i
				parent.centerSelection(s.model.Rows)
				break
			}
		}
	}
	s.model.Current().Detail = &item
	s.model.Current().Title = item.Name
	s.loadSelection()
}

// moveQueue advances according to repeat and shuffle settings. Natural marks EOF.
func (s *browserSession) moveQueue(direction int, natural bool) bool {
	q := &s.playbackQueue
	if !q.active || !q.queue.Move(direction, natural) {
		return false
	}
	q.start = nil
	q.paused = false
	s.switchQueueItem()
	return true
}

// queueEnded handles a stopped item, advancing only on an explicit switch or EOF.
func (s *browserSession) queueEnded(advance bool) bool {
	q := &s.playbackQueue
	if !q.active {
		return false
	}
	if q.switching {
		s.startQueueItem()
		return true
	}
	if advance && s.moveQueue(1, true) {
		return true
	}
	s.endQueue()
	return true
}

// stopPlayback handles local Back and remote Stop, even between decoders.
func (s *browserSession) stopPlayback() {
	s.cancelQueueRequests()
	owner := s.playbackOwner()
	if owner == playbackIdle {
		return
	}
	s.media.reset()
	s.playbackQueue.switching = false
	if s.controller.running {
		s.controller.stopByUser()
		if !s.controller.running {
			s.finishPlayback(nil, false)
		}
	} else if owner == playbackQueued {
		s.endQueue()
	} else if owner == playbackLocalSequence {
		s.model.ReturnToParent()
		s.loadSelection()
	}
}

// endQueue releases track advancement and restores the previous browser view.
func (s *browserSession) endQueue() {
	q := &s.playbackQueue
	s.options.close()
	depth, interrupted := q.returnDepth, q.interrupted
	*q = playbackQueue{}
	s.model.EndMusicQueue()
	if depth > 0 && depth < len(s.model.Stack) {
		s.model.Stack = s.model.Stack[:depth]
		if interrupted != nil {
			s.model.Generation++
			if pending := &s.model.library.pending; pending.generation == interrupted.Generation {
				pending.generation = s.model.Generation
			}
			interrupted.Generation = s.model.Generation
			s.load(interrupted)
		} else {
			s.resumeMusicList()
		}
	}
	s.selection.key = ""
	s.loadSelection()
	s.publishRemoteQueue()
}
