package browser

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
)

// ensureMusicQueue resolves the playing occurrence without restarting its decoder.
func (s *browserSession) ensureMusicQueue() {
	if s.playbackQueue.active {
		return
	}
	s.remoteRequests.cancelLocal()
	if s.shuffle.library != "" {
		s.playbackQueue.radio = s.shuffle.library
		s.adoptLocalQueue()
		return
	}
	parent, ok := s.model.Parent()
	if !ok || parent.Start == 0 && !parent.More() {
		s.adoptLocalQueue()
		return
	}
	work, generation, connection := s.optionsRequest(messageQueueLoading)
	client := s.client
	itemID, row := s.options.itemID, parent.Start+parent.Selected
	go func() {
		var items []media.Item
		var rows []int
		var err error
		if parent.Location.Kind == "playlist" {
			items, rows, err = playlistQueue(work, client, parent.Location)
			row = slices.Index(rows, row)
		} else {
			items, err = client.AudioQueue(work, parent.Location)
		}
		// Queue indices represent occurrences, so duplicate tracks retain the
		// selected occurrence. Do not silently choose the first matching ID.
		if err == nil && (row < 0 || row >= len(items) || items[row].ID != itemID) {
			err = errors.New("selected track no longer matches the playback queue")
		}
		s.send(s.ctx, musicOptionsResult{generation: generation, connection: connection, items: items, rows: rows, row: row, err: err})
	}()
}

type musicOptionsResult struct {
	generation, connection, row int
	rows                        []int
	items                       []media.Item
	err                         error
}

func (r musicOptionsResult) apply(s *browserSession) bool {
	if !s.options.visible || r.generation != s.options.generation || r.connection != s.connection.generation {
		return false
	}
	if !s.controller.running || s.controller.stoppedByUser || s.controller.item.ID != s.options.itemID || s.media.pending || s.playbackQueue.switching {
		s.options.close()
		return true
	}
	s.config.Diagnostics.Record("browser.music-options", slog.Bool("failed", r.err != nil), slog.String("error_kind", diagnostics.ErrorKind(r.err)))
	s.options.busy = false
	s.options.cancel()
	if r.err != nil {
		s.options.message = requestFailure(messageQueueOptionsFailed, r.err)
		if s.options.page == musicReturnToAlbum {
			s.options.close()
			s.model.Notice = requestFailure(messageQueueOptionsFailed, r.err)
			s.handleMusicKey(control.Back)
		}
		if errors.Is(r.err, media.ErrUnauthorized) {
			s.requireSignIn(r.err)
		}
		return true
	}
	// The menu is dismissed by item completion or replacement, so adoption here
	// still refers to the same audible track and never starts another decoder.
	s.adoptLocalQueue()
	q := &s.playbackQueue
	q.replace(r.items, r.row)
	q.localRows = make(map[string]int, len(r.items))
	for i, entry := range q.queue.Snapshot().Entries {
		row := i
		if r.rows != nil {
			row = r.rows[i]
		}
		q.localRows[entry.Key] = row
	}
	s.options.message = ""
	s.publishRemoteQueue()
	if s.options.page == musicReturnToAlbum {
		s.showPlayingAlbum()
	}
	return true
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
