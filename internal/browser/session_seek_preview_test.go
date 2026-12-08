package browser

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
)

type seekThumbnailServer struct {
	media.Server
	started chan int64
	finish  chan struct{}
}

func (f seekThumbnailServer) OpenSeekPreview(context.Context, string, string) (media.SeekPreview, error) {
	return f, nil
}

func (f seekThumbnailServer) Thumbnail(ctx context.Context, ticks int64) (*image.RGBA, error) {
	f.started <- ticks
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.finish:
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}
}

func waitSeekPreview[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the seek preview")
		var zero T
		return zero
	}
}

func TestSeekThumbnailFollowsDestinationAndLeavesSeekDeadlineAlone(t *testing.T) {
	f := seekThumbnailServer{started: make(chan int64, 1), finish: make(chan struct{}, 1)}
	c := &PlaybackController{running: true, item: media.Item{ID: "movie", Type: "Movie"}}
	c.tracks.SourceID = "source"
	c.state.PlayingVideo = true
	s := &browserSession{ctx: t.Context(), client: f, controller: c, events: make(chan workerResult, 1)}
	now := time.Now()
	target := int64(60 * 10000000)
	c.state.SeekPresses = 2
	c.state.SeekDeadline = now.Add(videoSeekDelay)
	c.state.SeekTarget = &target
	s.updateSeekPreview(now)
	if s.seekPreview.pending != nil {
		t.Fatal("started before the preview input delay")
	}
	s.updateSeekPreview(now.Add(110 * time.Millisecond))
	waitSeekPreview(t, f.started)
	next := int64(90 * 10000000)
	deadline := c.state.SeekDeadline.Add(150 * time.Millisecond)
	c.state.SeekTarget, c.state.SeekDeadline = &next, deadline
	s.updateSeekPreview(now.Add(150 * time.Millisecond))
	obsolete := waitSeekPreview(t, s.events).(seekPreviewResult)
	if !errors.Is(obsolete.err, context.Canceled) {
		t.Fatalf("obsolete lookup was not canceled: %v", obsolete.err)
	}
	if s.handleResult(obsolete) || s.seekPreview.thumbnail(c, c.Snapshot(now)) != nil {
		t.Fatal("obsolete thumbnail shown")
	}
	s.updateSeekPreview(now.Add(260 * time.Millisecond))
	if got := waitSeekPreview(t, f.started); got != next {
		t.Fatalf("fetched %d, want %d", got, next)
	}
	f.finish <- struct{}{}
	if !s.handleResult(waitSeekPreview(t, s.events)) || s.seekPreview.thumbnail(c, c.Snapshot(now)) == nil {
		t.Fatal("current thumbnail missing")
	}
	if c.state.SeekDeadline != deadline {
		t.Fatal("thumbnail changed playback seek deadline")
	}
	c.state.SeekInFlight = true
	if s.seekPreview.thumbnail(c, c.Snapshot(now)) == nil {
		t.Fatal("thumbnail disappeared when the seek started")
	}
}

func TestSlowSeekThumbnailAppearsWhileReplacementLoads(t *testing.T) {
	playback := newControllerFixture(t)
	c := playback.c
	c.tracks.SourceID = "source"
	frames := seekThumbnailServer{started: make(chan int64, 1), finish: make(chan struct{}, 1)}
	s := &browserSession{ctx: t.Context(), client: frames, controller: c, events: make(chan workerResult, 1)}
	now := time.Now()
	c.Key(control.SeekForward, now)
	c.Key(control.SeekForward, now)
	s.updateSeekPreview(now.Add(seekPreviewSettle))
	target := waitSeekPreview(t, frames.started)
	c.Tick(c.state.SeekDeadline)
	if len(playback.calls) != 2 || *playback.calls[1].offset != target {
		t.Fatal("seek must start while the thumbnail request is pending")
	}
	loadingAt := c.state.SeekDeadline.Add(time.Second)
	c.Handle(PlaybackEvent{Kind: PlaybackPrepared, ID: 2}, loadingAt)
	c.Handle(PlaybackEvent{Kind: PlaybackEnded, ID: 1}, loadingAt)
	snapshot := c.Snapshot(loadingAt)
	if snapshot.WaitLabel != "Loading..." || !snapshot.ShowDestination || snapshot.DestinationTicks != target {
		t.Fatalf("loading lost the seek destination: %+v", snapshot)
	}
	frames.finish <- struct{}{}
	if !s.handleResult(waitSeekPreview(t, s.events)) || s.seekPreview.thumbnail(c, snapshot) == nil {
		t.Fatal("late thumbnail did not appear during loading")
	}
	c.Handle(PlaybackEvent{Kind: PlaybackVideoStarted, ID: 1}, loadingAt)
	if s.seekPreview.thumbnail(c, c.Snapshot(loadingAt)) == nil {
		t.Fatal("old decoder hid the thumbnail")
	}
	c.Handle(PlaybackEvent{Kind: PlaybackVideoStarted, ID: 2}, loadingAt)
	snapshot = c.Snapshot(loadingAt)
	if snapshot.WaitLabel != "" || snapshot.ShowDestination || s.seekPreview.thumbnail(c, snapshot) != nil {
		t.Fatalf("thumbnail stayed visible after the replacement started: %+v", snapshot)
	}
}

func TestResumeRequestsThumbnailAtResolvedPlaybackOffset(t *testing.T) {
	fixture := newControllerFixture(t)
	c := fixture.c
	frames := seekThumbnailServer{started: make(chan int64, 1), finish: make(chan struct{}, 1)}
	s := &browserSession{ctx: t.Context(), client: frames, controller: c, events: make(chan workerResult, 1)}
	now := time.Now()
	item := media.Item{ID: "resume", Type: "Movie"}
	item.UserData.PlaybackPositionTicks = 50_000_000
	c.Start(playback.Request{Item: item}, false, now)
	c.Handle(PlaybackEvent{Kind: PlaybackVideoTarget, ID: 1, SourceID: "old-source", Ticks: 90_000_000}, now)
	if c.Snapshot(now).ShowDestination {
		t.Fatal("stale decoder changed the resume destination")
	}
	const resolved = 70_000_000
	c.Handle(PlaybackEvent{Kind: PlaybackVideoTarget, ID: 2, SourceID: "selected-source", Ticks: resolved}, now)
	s.updateSeekPreview(now)
	if got := waitSeekPreview(t, frames.started); got != resolved {
		t.Fatalf("requested thumbnail at %d, want %d", got, resolved)
	}
	frames.finish <- struct{}{}
	if !s.handleResult(waitSeekPreview(t, s.events)) {
		t.Fatal("resume thumbnail did not request a redraw")
	}
	view := c.Snapshot(now)
	if view.WaitLabel != "Loading..." || view.DestinationTicks != resolved || s.seekPreview.thumbnail(c, view) == nil {
		t.Fatalf("resume overlay missing resolved start: %+v", view)
	}
}
