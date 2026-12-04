package browser

import (
	"errors"
	"log/slog"
	"time"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

var errMusicQueueSelection = errors.New("selected track no longer matches the playback queue")

// ensureMusicQueue resolves the playing occurrence without restarting its decoder.
func (s *browserSession) ensureMusicQueue() {
	if s.playbackQueue.active {
		return
	}
	if s.localQueue.cancel != nil {
		s.localQueue.menu = s.options.generation
		s.options.busy = true
		s.options.message = messageQueueLoading
		return
	}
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
	s.requestMusicQueue(parent.Location, parent.Start+parent.Selected)
}

// requestMusicQueue resolves a menu request or the Play Album shortcut.
func (s *browserSession) requestMusicQueue(loc media.Location, row int) {
	work, generation, connection := s.optionsRequest(messageQueueLoading)
	client, itemID := s.client, s.options.itemID
	go func() {
		queue, err := loadMusicQueue(work, client, loc)
		index := 0
		if err == nil && itemID != "" {
			index = queue.indexFor(itemID, row)
			if index < 0 {
				err = errMusicQueueSelection
			}
		}
		s.send(s.ctx, musicOptionsResult{generation: generation, connection: connection, queue: queue, index: index, err: err})
	}()
}

type musicOptionsResult struct {
	generation, connection, index int
	queue                         localMusicQueue
	err                           error
}

func (r musicOptionsResult) apply(s *browserSession) bool {
	if !s.options.visible || r.generation != s.options.generation || r.connection != s.connection.generation {
		return false
	}
	if s.options.page == musicAlbumLookup {
		s.options.close()
		if r.err != nil {
			s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: playAlbum, Text: requestFailure(messageQueueOptionsFailed, r.err), Until: time.Now().Add(6 * time.Second)}}
			if errors.Is(r.err, media.ErrUnauthorized) {
				s.requireSignIn(r.err)
			}
		} else {
			s.startAlbum(r.queue)
		}
		return true
	}
	if !s.controller.running || s.controller.stoppedByUser || s.controller.item.ID != s.options.itemID || s.media.pending || s.playbackQueue.switching {
		s.options.close()
		return true
	}
	s.config.Diagnostics.Record("browser.music-options", slog.Bool("failed", r.err != nil), slog.String("error_kind", diagnostics.ErrorKind(r.err)))
	s.options.busy = false
	if s.options.cancel != nil {
		s.options.cancel()
		s.options.cancel = nil
	}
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
	s.adoptQueue(r.queue, r.index)
	s.options.message = ""
	if s.options.page == musicReturnToAlbum {
		s.showPlayingAlbum()
	}
	return true
}
