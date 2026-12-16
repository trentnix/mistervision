package browser

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"mistervision/internal/diagnostics"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

// ensureMusicQueue shares a single catalog lookup with the remote and decoder.
func (s *browserSession) ensureMusicQueue() {
	l := &s.localQueue
	startedHere := l.cancel == nil
	s.adoptLocalQueue()
	if l.cancel == nil {
		return
	}
	l.menu = s.options.generation
	s.options.busy = true
	s.options.message = messageQueueLoading
	if startedHere {
		generation := l.generation
		s.options.cancel = func() {
			// A remote command may have joined since the menu opened.
			if generation == l.generation && len(l.remote) == 0 {
				l.cancelLookup()
			}
		}
	}
}

// requestAlbum starts a new album from the browser, without a playing selection.
func (s *browserSession) requestAlbum(loc media.Location) {
	s.options.busy = true
	s.options.message = messageQueueLoading
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	s.options.cancel = cancel
	generation, connection, client := s.options.generation, s.connection.generation, s.client
	go func() {
		defer cancel()
		queue, err := loadLocalCatalog(ctx, client, loc)
		s.send(s.ctx, albumResult{generation, connection, queue, err})
	}()
}

type albumResult struct {
	generation, connection int
	queue                  localCatalog
	err                    error
}

func (r albumResult) apply(s *browserSession) bool {
	if !s.options.visible || r.generation != s.options.generation || r.connection != s.connection.generation {
		return false
	}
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

func (s *browserSession) finishMusicOptions(err error) {
	s.config.Diagnostics.Record("browser.music-options", slog.Bool("failed", err != nil), slog.String("error_kind", diagnostics.ErrorKind(err)))
	s.options.busy = false
	s.options.cancel = nil
	if err != nil {
		s.options.message = requestFailure(messageQueueOptionsFailed, err)
		if s.options.page == musicReturnToAlbum {
			s.options.close()
			s.model.Notice = requestFailure(messageQueueOptionsFailed, err)
			s.stopPlayback()
		}
		if errors.Is(err, media.ErrUnauthorized) {
			s.requireSignIn(err)
		}
		return
	}
	s.options.message = ""
	if s.options.page == musicReturnToAlbum {
		s.showPlayingAlbum()
	}
}
