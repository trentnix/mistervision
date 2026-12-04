package browser

import (
	"context"
	"errors"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
)

const (
	remoteRequestTimeout     = 30 * time.Second
	maxPendingRemoteRequests = 32
)

// remoteRequests resolves remote additions in order without changing the active queue.
type remoteRequests struct {
	cancel     context.CancelFunc
	generation int
	resolving  bool
	requests   []remote.Command
}

type remoteItemsResult struct {
	generation int
	command    remote.Command
	items      []media.Item
	err        error
}

func (r remoteItemsResult) apply(s *browserSession) bool {
	q := &s.remoteRequests
	if r.generation != q.generation {
		return false
	}
	q.resolving = false
	q.cancel = nil
	if r.err != nil {
		s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: titleRemotePlayback, Text: requestFailure(messageRemoteItemsFailed, r.err), Until: time.Now().Add(8 * time.Second)}}
	} else {
		s.applyQueueItems(r.command, r.items)
	}
	if len(q.requests) > 0 {
		cmd := q.requests[0]
		q.requests[0] = remote.Command{}
		q.requests = q.requests[1:]
		s.resolveRemotePlay(cmd)
	}
	return true
}

// cancelQueueRequests invalidates queue lookups without stopping the decoder.
func (s *browserSession) cancelQueueRequests() {
	s.localQueue.cancelPending()
	q := &s.remoteRequests
	if q.cancel != nil {
		q.cancel()
	}
	q.cancel = nil
	q.generation++
	q.resolving = false
	q.requests = nil
}

func (s *browserSession) requestRemotePlay(cmd remote.Command) {
	q := &s.remoteRequests
	if cmd.PlayMode == remote.PlayNow || cmd.PlayMode == remote.PlayShuffle || cmd.PlayMode == remote.PlayMix {
		s.cancelQueueRequests()
	}
	if q.resolving {
		if len(q.requests) < maxPendingRemoteRequests {
			q.requests = append(q.requests, cmd)
		}
		return
	}
	s.resolveRemotePlay(cmd)
}

func (s *browserSession) resolveRemotePlay(cmd remote.Command) {
	q := &s.remoteRequests
	ctx, cancel := context.WithTimeout(s.ctx, remoteRequestTimeout)
	q.cancel = cancel
	q.resolving = true
	generation, client := q.generation, s.client
	go func() {
		defer cancel()
		catalog, ok := client.(media.RemoteCatalog)
		if !ok {
			s.send(ctx, remoteItemsResult{generation: generation, command: cmd, err: errors.New("remote queues are not supported by this server")})
			return
		}
		items, err := catalog.RemoteItems(ctx, cmd.IDs, cmd.PlayMode == remote.PlayMix)
		if err == nil {
			for _, item := range items {
				if !playback.Supported(item) {
					err = errors.New("unsupported remote media")
					break
				}
			}
			if len(items) == 0 {
				err = errors.New("empty remote queue")
			}
		}
		s.send(s.ctx, remoteItemsResult{generation, cmd, items, err})
	}()
}
