package browser

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
)

// localQueueLookup owns the background catalog request for the playing item.
type localQueueLookup struct {
	cancel     context.CancelFunc
	generation int
	menu       int // Options generation waiting for this catalog.
	remote     []localQueueCommand
}

type localQueueCommand struct {
	command remote.Command
	items   []media.Item
}

// deferLocalQueueCommand preserves the catalog that is already loading. Using
// the small visible page here would lose tracks outside it.
func (s *browserSession) deferLocalQueueCommand(command remote.Command, items []media.Item) bool {
	l := &s.localQueue
	if l.cancel == nil || s.playbackQueue.active || s.media.pending || s.media.queued != nil || s.controller.stoppedByUser {
		return false
	}
	if len(l.remote) < maxPendingRemoteRequests {
		l.remote = append(l.remote, localQueueCommand{command, items})
	}
	return true
}

func (l *localQueueLookup) cancelPending() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.generation++
	l.menu = 0
	l.remote = nil
}

// prepareLocalQueue makes the current track and its successors available for playback.
// Complete album pages are reused. Longer lists load in the background without
// delaying playback. Existing whole-library shuffle keeps its rolling batches.
func (s *browserSession) prepareLocalQueue() {
	lookup := &s.localQueue
	if s.playbackQueue.active {
		return
	}
	item := s.controller.item
	parent, hasParent := s.model.Parent()
	albumHandoff := s.controller.active.nextAudio != nil && hasParent && parent.Location.Kind == "album-tracks" && item.Type == "Audio"
	if s.remote.source == nil && !albumHandoff {
		return
	}
	lookup.cancelPending()
	if s.shuffle.library != "" {
		state := remote.QueueState{Repeat: remote.RepeatNone, Shuffled: true}
		for i, track := range s.shuffle.items {
			key := "shuffle-" + strconv.Itoa(i)
			state.Entries = append(state.Entries, remote.Entry{ID: track.ID, Key: key})
			if i == s.shuffle.position {
				state.Current = key
			}
		}
		if s.remote.source != nil {
			s.remote.source.Publish(state)
		}
		return
	}
	if s.remote.source != nil {
		s.remote.source.Publish(remote.QueueState{Entries: []remote.Entry{{ID: item.ID, Key: "local"}}, Current: "local", Repeat: remote.RepeatNone})
	}
	// Keep playlists paged, even when a remote source is connected. Loading a
	// complete queue would delay large playlists and impose the remote size cap.
	if hasParent && parent.Location.Kind == "playlist" {
		return
	}
	// A locally opened episode waits for the completion prompt. Publishing it
	// must not transfer advancement to a queue. Explicit Repeat or Shuffle
	// commands can still adopt it through handleRemote.
	if item.Type == "Episode" {
		return
	}
	if item.Type != "Audio" || !hasParent || (parent.Start == 0 && !parent.More()) {
		s.adoptLocalQueue()
		return
	}
	if parent.Location.Kind == "" {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, remoteRequestTimeout)
	lookup.cancel = cancel
	generation, client := lookup.generation, s.client
	row := parent.Start + parent.Selected
	go func() {
		defer cancel()
		queue, err := loadMusicQueue(ctx, client, parent.Location)
		s.send(s.ctx, localQueueResult{generation, item.ID, queue, err, row, parent.Location.Kind == "album-tracks"})
	}()
}

type localQueueResult struct {
	generation int
	itemID     string
	queue      localMusicQueue
	err        error
	row        int
	album      bool
}

func (r localQueueResult) apply(s *browserSession) bool {
	l, q := &s.localQueue, &s.playbackQueue
	if r.generation != l.generation {
		return false
	}
	commands, menu := l.remote, l.menu
	l.cancelPending()
	if !s.controller.running || s.controller.stoppedByUser || q.active || s.media.pending || s.media.queued != nil || s.controller.item.ID != r.itemID {
		return false
	}
	index := r.queue.indexFor(r.itemID, r.row)
	if !r.album && index < 0 {
		index = slices.IndexFunc(r.queue.items, func(item media.Item) bool { return item.ID == r.itemID })
	}
	err := r.err
	if err == nil && index < 0 {
		err = errMusicQueueSelection
	}
	menuChanged := false
	if menu != 0 {
		menuChanged = (musicOptionsResult{generation: menu, connection: s.connection.generation, index: index, queue: r.queue, err: err}).apply(s)
	}
	if !q.active && err == nil {
		if r.album {
			s.adoptQueue(r.queue, index)
		} else {
			q.replace(r.queue.items, index)
			s.activatePlayingQueue()
		}
	}
	if !q.active {
		if len(commands) > 0 {
			s.model.Notice = requestFailure(messageQueueOptionsFailed, err)
		}
		return menuChanged || len(commands) > 0
	}
	for _, pending := range commands {
		if len(pending.items) > 0 {
			s.applyQueueItems(pending.command, pending.items)
		} else {
			s.handleRemote(pending.command)
		}
	}
	return menuChanged || len(commands) > 0
}

// localMusicQueue retains source rows when a listing contains entries that
// cannot play. Album catalogs use their original track indices.
type localMusicQueue struct {
	items []media.Item
	rows  []int
}

func (q localMusicQueue) indexFor(itemID string, row int) int {
	index := row
	if q.rows != nil {
		index = slices.Index(q.rows, row)
	}
	if index < 0 || index >= len(q.items) || q.items[index].ID != itemID {
		return -1
	}
	return index
}

func loadMusicQueue(ctx context.Context, client media.Server, loc media.Location) (localMusicQueue, error) {
	var queue localMusicQueue
	var err error
	if loc.Kind == "playlist" {
		queue.items, queue.rows, err = playlistQueue(ctx, client, loc)
	} else {
		queue.items, err = client.AudioQueue(ctx, loc)
	}
	if err == nil && len(queue.items) == 0 {
		err = errors.New("empty music queue")
	}
	return queue, err
}

// queueRows keeps occurrence positions in the source list, including gaps left by photos.
func queueRows(items []media.Item, playlist bool, start int) ([]media.Item, []int) {
	var tracks []media.Item
	var rows []int
	for i, item := range items {
		if item.Type == "Audio" || playlist && playback.Supported(item) && !media.IsLive(item) {
			tracks = append(tracks, item)
			rows = append(rows, start+i)
		}
	}
	return tracks, rows
}

// playlistQueue resolves the same playable entries as ordinary playlist advancement.
func playlistQueue(ctx context.Context, c itemLister, loc media.Location) ([]media.Item, []int, error) {
	var items []media.Item
	var rows []int
	const limit = 200
	for start := 0; ; {
		page, err := c.List(ctx, loc, start, limit)
		if err != nil {
			return nil, nil, err
		}
		n := len(page.Items)
		if start+n > 10000 {
			return nil, nil, errors.New("playlist exceeds queue limit")
		}
		entries, positions := queueRows(page.Items, true, start)
		items = append(items, entries...)
		rows = append(rows, positions...)
		start += n
		if n == 0 || page.TotalRecordCount != nil && start >= *page.TotalRecordCount || page.TotalRecordCount == nil && n < limit {
			return items, rows, nil
		}
	}
}
