package browser

import (
	"context"
	"errors"
	"image"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

const (
	seekPreviewSettle        = 100 * time.Millisecond
	seekPreviewLookupTimeout = 2 * time.Second
)

type seekPreviewState struct {
	item    *seekPreviewItem
	pending *seekPreviewRequest
}

type seekPreviewItem struct {
	itemID, sourceID string
	loader           media.SeekPreview
	unavailable      bool
	frame            *image.RGBA
	frameAt          int64
	attemptedTarget  *int64 // Same request identity across seek preparation and decoder startup.
}

type seekPreviewRequest struct {
	item   *seekPreviewItem
	target int64
	cancel context.CancelFunc
}

func (p *seekPreviewState) reset() {
	if p.pending != nil {
		p.pending.cancel()
	}
	p.item = nil
}

func (p *seekPreviewState) thumbnail(c *PlaybackController, view rendering.PlaybackPresentation) *image.RGBA {
	item := p.item
	if view.ShowDestination && item != nil && item.itemID == c.item.ID &&
		item.sourceID == c.tracks.SourceID && item.frameAt == view.DestinationTicks {
		return item.frame
	}
	return nil
}

// updateSeekPreview starts at most one background request at a time. It can
// look up a destination during the handoff without delaying the seek.
func (s *browserSession) updateSeekPreview(now time.Time) {
	p, c := &s.seekPreview, s.controller
	if !c.running || c.stoppedByUser || !c.state.PlayingVideo || media.IsLive(c.item) || c.tracks.SourceID == "" {
		if p.item != nil {
			p.reset()
		}
		return
	}
	source, ok := s.client.(media.SeekPreviewSource)
	if !ok {
		return
	}
	if p.item == nil || p.item.itemID != c.item.ID || p.item.sourceID != c.tracks.SourceID {
		p.reset()
		p.item = &seekPreviewItem{itemID: c.item.ID, sourceID: c.tracks.SourceID}
	}
	item, state := p.item, &c.state
	target, show := state.seekDestination()
	if job := p.pending; job != nil {
		// Keep the slot until the worker returns. The loader can retain a
		// decoded sheet and must be used by only one worker at a time.
		if job.item != item || !show || job.target != *target {
			job.cancel()
		}
		return
	}
	if !show || item.unavailable || item.attemptedTarget == target || (item.frame != nil && item.frameAt == *target) {
		return
	}
	if state.SeekTarget != nil && now.Before(state.SeekDeadline.Add(-videoSeekDelay+seekPreviewSettle)) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, seekPreviewLookupTimeout)
	job := &seekPreviewRequest{item: item, target: *target, cancel: cancel}
	p.pending = job
	item.attemptedTarget = target
	loader := item.loader
	go func() {
		result := seekPreviewResult{job: job, loader: loader}
		if result.loader == nil {
			result.loader, result.err = source.OpenSeekPreview(ctx, item.itemID, item.sourceID)
		}
		if result.err == nil && result.loader != nil {
			result.frame, result.err = result.loader.Thumbnail(ctx, job.target)
		}
		if err := ctx.Err(); err != nil {
			result.err = err
		}
		s.send(s.ctx, result)
	}()
}

type seekPreviewResult struct {
	job    *seekPreviewRequest
	loader media.SeekPreview
	frame  *image.RGBA
	err    error
}

func (r seekPreviewResult) apply(s *browserSession) bool {
	p := &s.seekPreview
	p.pending = nil
	r.job.cancel()
	item := r.job.item
	if p.item != item {
		return false
	}
	item.loader = r.loader
	item.unavailable = (r.loader == nil && r.err == nil) || errors.Is(r.err, media.ErrNotFound)
	if r.err != nil || r.frame == nil || r.frame.Bounds().Empty() {
		return false
	}
	target, show := s.controller.state.seekDestination()
	if !show || *target != r.job.target {
		return false
	}
	item.frame, item.frameAt = r.frame, r.job.target
	return true
}
