package browser

import (
	"context"
	"errors"
	"slices"

	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
)

const queueItemLimit = 10_000

var errQueueSelection = errors.New("selected item no longer matches the playback queue")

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

// waitingForLocalQueue adopts the current item when possible. Remote commands
// wait until both the selected occurrence and its catalog are known.
func (s *browserSession) waitingForLocalQueue() bool {
	if s.playbackQueue.active {
		return false
	}
	if s.localPlaybackPending() {
		return true
	}
	s.adoptLocalQueue()
	return s.localQueue.cancel != nil
}

// deferQueueCommand bounds resolved items as well as the number of requests.
// Each command may represent a whole playlist, even when it has just one ID.
func (s *browserSession) deferQueueCommand(cmd remote.Command, items []media.Item) bool {
	l := &s.localQueue
	count := len(items)
	for _, pending := range l.remote {
		count += len(pending.items)
	}
	if len(l.remote) >= maxPendingRemoteRequests {
		s.remoteNotice(messageQueueBusy)
		return false
	}
	if count > queueItemLimit {
		s.remoteNotice(messageQueueLimit)
		return false
	}
	cmd.IDs = nil // Resolution is complete.
	l.remote = append(l.remote, localQueueCommand{cmd, items})
	return true
}

// replayQueueCommands detaches the batch first. A new track can need a paged
// lookup of its own, in which case the commands wait for that result.
func (s *browserSession) replayQueueCommands() {
	commands := s.localQueue.remote
	s.localQueue.remote = nil
	for _, pending := range commands {
		if len(pending.items) > 0 {
			s.applyQueueItems(pending.command, pending.items)
		} else {
			s.handleRemote(pending.command)
		}
	}
}

func (l *localQueueLookup) cancelLookup() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.generation++
	l.menu = 0
}

// prepareLocalQueue makes the current track and its successors available for playback.
// Complete album pages are reused. Longer lists load in the background without
// delaying playback.
func (s *browserSession) prepareLocalQueue() {
	if s.playbackQueue.active {
		return
	}
	item := s.controller.item
	parent, hasParent := s.model.Parent()
	albumHandoff := s.controller.active.nextAudio != nil && hasParent && parent.Location.Kind == "album-tracks" && item.Type == "Audio"
	if s.remote.source == nil && !albumHandoff {
		return
	}
	if s.remote.source != nil {
		s.remote.source.Publish(remote.QueueState{Entries: []remote.Entry{{ID: item.ID, Key: "local"}}, Current: "local", Repeat: remote.RepeatNone})
	}
	// Playlists stay paged and episodes keep their completion prompt unless
	// an explicit queue command takes over.
	if item.Type != "Episode" && !s.inPlaylist() {
		s.adoptLocalQueue()
	}
}

// adoptLocalQueue uses the current selection without restarting playback.
// A playlist can contain both music and video, including repeated entries.
func (s *browserSession) adoptLocalQueue() {
	lookup := &s.localQueue
	if s.playbackQueue.active || lookup.cancel != nil || !s.controller.running || s.controller.stoppedByUser || s.localPlaybackPending() {
		return
	}
	item := s.controller.item
	parent, ok := s.model.Parent()
	playlist := s.inPlaylist()
	if ok && (playlist || item.Type == "Audio") {
		if parent.Start != 0 || parent.More() {
			s.requestLocalQueue(parent, item.ID)
			return
		}
		items, rows := queueRows(parent.Page.Items, playlist, 0)
		queue := localCatalog{items: items, rows: rows}
		if index := queue.indexFor(item.ID, parent.Selected); index >= 0 {
			s.playbackQueue.replaceLocal(queue, index)
			s.activatePlayingQueue()
			return
		}
	}
	// A standalone video or remote song may have no matching browser row.
	s.playbackQueue.replace([]media.Item{item}, 0)
	s.activatePlayingQueue()
}

func (s *browserSession) requestLocalQueue(parent View, itemID string) {
	if s.client == nil || parent.Location.Kind == "" {
		return
	}
	lookup := &s.localQueue
	ctx, cancel := context.WithTimeout(s.ctx, remoteRequestTimeout)
	lookup.cancel = cancel
	loc, client := parent.Location, s.client
	result := localQueueResult{
		generation: lookup.generation,
		itemID:     itemID,
		row:        parent.Start + parent.Selected,
		ordered:    loc.Kind == "playlist" || loc.Kind == "album-tracks",
	}
	go func() {
		defer cancel()
		result.queue, result.err = loadLocalCatalog(ctx, client, loc)
		s.send(s.ctx, result)
	}()
}

type localQueueResult struct {
	generation int
	itemID     string
	queue      localCatalog
	err        error
	row        int
	ordered    bool // Albums and playlists identify exact occurrences by row.
}

func (r localQueueResult) apply(s *browserSession) bool {
	l, q := &s.localQueue, &s.playbackQueue
	if r.generation != l.generation {
		return false
	}
	menu := l.menu != 0 && s.options.visible && s.options.generation == l.menu
	l.cancelLookup()
	if !s.controller.running || s.controller.stoppedByUser || q.active || s.media.changing() || s.controller.item.ID != r.itemID {
		return false
	}
	index := r.queue.indexFor(r.itemID, r.row)
	exactRow := index >= 0
	if !r.ordered && !exactRow {
		// Audio-only results omit folders, so their indices can differ.
		index = slices.IndexFunc(r.queue.items, func(item media.Item) bool { return item.ID == r.itemID })
	}
	err := r.err
	if err == nil && index < 0 {
		err = errQueueSelection
	}
	if err == nil {
		if exactRow {
			q.replaceLocal(r.queue, index)
		} else {
			q.replace(r.queue.items, index)
		}
		s.activatePlayingQueue()
	}
	if menu {
		s.finishMusicOptions(err)
	}
	if len(l.remote) == 0 {
		return menu
	}
	if err != nil {
		l.remote = nil
		s.model.Notice = requestFailure(messageQueueOptionsFailed, err)
	} else {
		s.replayQueueCommands()
	}
	return true
}

// localCatalog retains source rows when a listing contains entries that
// cannot play. Album catalogs use their original track indices.
type localCatalog struct {
	items []media.Item
	rows  []int
}

func (q localCatalog) indexFor(itemID string, row int) int {
	index := row
	if q.rows != nil {
		index = slices.Index(q.rows, row)
	}
	if index < 0 || index >= len(q.items) || q.items[index].ID != itemID {
		return -1
	}
	return index
}

func loadLocalCatalog(ctx context.Context, client media.Server, loc media.Location) (localCatalog, error) {
	var queue localCatalog
	var err error
	if loc.Kind == "playlist" {
		queue.items, queue.rows, err = playlistQueue(ctx, client, loc)
	} else {
		queue.items, err = client.AudioQueue(ctx, loc)
	}
	if err == nil && len(queue.items) == 0 {
		err = errors.New("empty playback queue")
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
		if start+n > queueItemLimit {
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
