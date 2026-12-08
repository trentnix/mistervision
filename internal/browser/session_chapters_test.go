package browser

import (
	"context"
	"image"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

func TestChapterPickerBrowsesWithoutSeekingAndJumpsWhilePaused(t *testing.T) {
	s := testSession(t)
	c := s.controller
	now := c.state.LastAdvance
	c.SetPaused(true)
	cards := []media.Chapter{
		{Name: "Opening", StartTicks: 0},
		{Name: "Next scene", StartTicks: 900000000},
	}
	s.chapters.itemID = c.item.ID
	r := chaptersResult{entries: cards, thumbnail: image.NewRGBA(image.Rect(0, 0, 3, 2))}
	if !r.apply(s) {
		t.Fatal("chapter images should enable the picker")
	}
	s.dispatchKeyAt(control.MusicBrowse, now)
	if s.chapters.visible {
		t.Fatal("chapter shortcut intercepted input with the controls hidden")
	}
	s.dispatchKeyAt(control.Up, now)
	s.dispatchKeyAt(control.MusicBrowse, now)
	s.dispatchKeyAt(control.Next, now)
	scene := rendering.Scene{Playback: c.Snapshot(now)}
	s.presentChapters(&scene)
	p := scene.Playback
	if p.Chapters == nil || p.Chapters.Cards[1].Name != cards[1].Name || !p.Chapters.Cards[0].Current {
		t.Fatalf("chapter focus or current marker is wrong: %+v", p.Chapters)
	}
	if c.state.SeekTarget != nil || !c.wantsPause() {
		t.Fatal("moving focus changed playback")
	}
	s.dispatchKeyAt(control.Back, now)
	if s.chapters.visible || c.state.SeekTarget != nil || c.stoppedByUser {
		t.Fatal("Back should only close the strip")
	}
	s.controls = control.KeyboardLabels()
	s.dispatchKeyAt(control.Down, now)
	s.dispatchKeyAt(control.Chapters, now)
	s.dispatchKeyAt(control.Next, now)
	s.dispatchKeyAt(control.Open, now)
	if s.chapters.visible || c.pendingTarget != cards[1].StartTicks || c.seekPhase != seekPreparing || !c.wantsPause() {
		t.Fatal("Jump did not start the selected seek with pause intent intact")
	}
}

type chapterTestServer struct {
	media.Server
	hasImage bool
	entries  []media.Chapter
	image    func(string) (image.Image, error)
}

func (s chapterTestServer) Chapters(context.Context, string) ([]media.Chapter, error) {
	if s.entries != nil {
		return s.entries, nil
	}
	return []media.Chapter{{Name: "Opening", Thumbnail: "thumbnail"}}, nil
}

func (s chapterTestServer) ChapterThumbnail(_ context.Context, _, ref string) (image.Image, error) {
	if s.image != nil {
		return s.image(ref)
	}
	if !s.hasImage {
		return nil, media.ErrNotFound
	}
	return image.NewRGBA(image.Rect(0, 0, 3, 2)), nil
}

func TestChapterPickerRequiresAnImageAndDiscardsOldResponses(t *testing.T) {
	for _, hasImage := range []bool{false, true} {
		s := testSession(t)
		s.client = chapterTestServer{hasImage: hasImage}
		s.loadChapters(&s.controller.item, nil)
		select {
		case result := <-s.events:
			if applied := result.apply(s); applied != hasImage {
				t.Fatalf("result applied=%v with image=%v", applied, hasImage)
			}
			s.chapters.reset()
			if result.apply(s) || len(s.chapters.entries) != 0 {
				t.Fatal("media change retained stale chapter data")
			}
		case <-time.After(time.Second):
			t.Fatal("chapter request did not complete")
		}
	}
}

func TestPreviewChaptersStartAtSelectionWithDraftTracks(t *testing.T) {
	s := testSession(t)
	f := newControllerFixture(t)
	s.controller, f.c.running = f.c, false
	s.client = chapterTestServer{hasImage: true}
	stream := media.MediaStream{Type: "Subtitle", Index: 2, Language: "eng"}
	item := media.Item{ID: "movie", Name: "Movie", Type: "Movie", MediaSources: []media.MediaSource{{ID: "source", MediaStreams: []media.MediaStream{stream}}}}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	s.previewTracks().setTracks(playback.VideoTrackMetadata(item))
	s.openPreviewTracks()
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Open)
	s.dispatchKey(control.Back)

	p := &s.chapters
	p.itemID = item.ID
	p.entries = []media.Chapter{{Name: "Opening"}, {Name: "Next scene", StartTicks: 900000000}}
	scene := rendering.Scene{}
	s.presentChapters(&scene)
	if scene.PreviewChapterAction != control.MusicBrowse || !scene.PreviewChaptersAvailable {
		t.Fatal("preview did not advertise the controller chapter shortcut")
	}
	s.dispatchKey(control.MusicBrowse)
	s.dispatchKey(control.Next)
	s.presentChapters(&scene)
	if scene.PreviewChapters == nil || scene.PreviewChapters.Cards[1].Name != "Next scene" || scene.PreviewChapters.Cards[0].Current {
		t.Fatal("preview strip did not reflect focus or incorrectly marked a playing chapter")
	}
	s.dispatchKey(control.Back)
	if s.chapters.visible || s.model.Current().Detail == nil || len(f.calls) != 1 {
		t.Fatal("Back should return to the preview without playing")
	}

	s.dispatchKey(control.MusicBrowse)
	s.dispatchKey(control.Next)
	s.dispatchKey(control.Open)
	if len(f.calls) != 2 || s.chapters.visible || len(p.entries) != 2 {
		t.Fatal("chapter selection did not start playback with the preview data")
	}
	request := f.calls[1].request
	if request.StartTicks == nil || *request.StartTicks != 900000000 {
		t.Fatal("playback did not start at the selected chapter")
	}
	if tracks := request.InitialTracks; tracks == nil || tracks.Subtitle == nil || *tracks.Subtitle != stream {
		t.Fatal("chapter selection lost the subtitle choice from the preview")
	}
}

func TestChapterPickerFindsThumbnailAfterMissingImages(t *testing.T) {
	s := testSession(t)
	s.ctx = t.Context()
	s.client = chapterTestServer{
		entries: []media.Chapter{
			{Thumbnail: "missing-1"},
			{StartTicks: 10000000, Thumbnail: "missing-2"},
			{StartTicks: 20000000, Thumbnail: "missing-3"},
			{StartTicks: 30000000, Thumbnail: "available"},
		},
		image: func(ref string) (image.Image, error) {
			if ref == "missing-1" {
				return nil, context.DeadlineExceeded
			}
			if ref == "available" {
				return image.NewRGBA(image.Rect(0, 0, 3, 2)), nil
			}
			return nil, media.ErrNotFound
		},
	}
	start := int64(0)
	s.loadChapters(&s.controller.item, &start)
	if !receiveChapters(t, s).apply(s) || s.chapters.images[3].thumbnail == nil || len(s.chapters.entries) != 4 {
		t.Fatal("the fourth thumbnail did not enable the chapter picker")
	}
}

func TestChapterPickerRetriesTransientPreviewFailureOnPlayback(t *testing.T) {
	for _, timing := range []string{"before playback", "during playback"} {
		t.Run(timing, func(t *testing.T) {
			s := testSession(t)
			s.ctx = t.Context()
			c := s.controller
			c.running = false
			calls := 0
			s.client = chapterTestServer{
				entries: []media.Chapter{{Thumbnail: "available"}, {StartTicks: 10000000, Thumbnail: "missing"}},
				image: func(ref string) (image.Image, error) {
					if ref == "missing" {
						return nil, media.ErrNotFound
					}
					calls++
					if calls == 1 {
						return nil, media.ErrUnavailable
					}
					return image.NewRGBA(image.Rect(0, 0, 3, 2)), nil
				},
			}
			s.loadChapters(&c.item, nil)
			result := receiveChapters(t, s)
			if timing == "during playback" {
				c.running = true
				s.loadChapters(&c.item, nil)
			}
			if result.apply(s) {
				t.Fatal("the failed preview displayed chapters")
			}
			if timing == "before playback" {
				c.running = true
				s.loadChapters(&c.item, nil)
			}
			if !receiveChapters(t, s).apply(s) || s.chapters.images[0].thumbnail == nil || calls != 2 {
				t.Fatalf("playback did not recover the thumbnail on the second call (calls=%d)", calls)
			}
		})
	}
}

func receiveChapters(t *testing.T, s *browserSession) chaptersResult {
	t.Helper()
	select {
	case result := <-s.events:
		r, ok := result.(chaptersResult)
		if !ok {
			t.Fatalf("got %T, want the chapter result", result)
		}
		return r
	case <-time.After(time.Second):
		t.Fatal("chapter request did not complete")
		return chaptersResult{}
	}
}

func TestChapterPickerRetriesNeighborWhenReopened(t *testing.T) {
	for _, mode := range []string{"transient failure", "late transient failure", "not found"} {
		t.Run(mode, func(t *testing.T) {
			s := testSession(t)
			s.ctx = t.Context()
			calls := 0
			s.client = chapterTestServer{
				entries: []media.Chapter{{Thumbnail: "first"}, {StartTicks: 10000000, Thumbnail: "next"}},
				image: func(ref string) (image.Image, error) {
					if ref == "next" {
						calls++
						if mode == "not found" {
							return nil, media.ErrNotFound
						}
						if calls == 1 {
							return nil, media.ErrUnavailable
						}
					}
					return image.NewRGBA(image.Rect(0, 0, 3, 2)), nil
				},
			}
			c := s.controller
			now := c.state.LastAdvance
			c.state.PositionTicks = 0
			s.loadChapters(&c.item, &c.state.PositionTicks)
			receiveChapters(t, s).apply(s)
			open := func() {
				t.Helper()
				s.dispatchKeyAt(control.Up, now)
				s.dispatchKeyAt(control.MusicBrowse, now)
				if !s.chapters.visible {
					t.Fatal("chapter picker did not open")
				}
			}
			open()
			first := receiveChapterImage(t, s)
			if mode != "late transient failure" {
				first.apply(s)
				if s.chapters.fetching {
					t.Fatal("an image failure started a retry during the same visit")
				}
			}
			s.dispatchKeyAt(control.Back, now)
			open()
			if mode == "late transient failure" {
				first.apply(s)
			}
			if mode == "not found" {
				if s.chapters.fetching || calls != 1 {
					t.Fatal("reopening retried a permanently missing image")
				}
				return
			}
			receiveChapterImage(t, s).apply(s)
			if s.chapters.images[1].thumbnail == nil || calls != 2 {
				t.Fatalf("reopening did not recover the missing image after %d attempts", calls)
			}
		})
	}
}

func receiveChapterImage(t *testing.T, s *browserSession) chapterImageResult {
	t.Helper()
	select {
	case result := <-s.events:
		r, ok := result.(chapterImageResult)
		if !ok {
			t.Fatalf("got %T, want the chapter image result", result)
		}
		return r
	case <-time.After(time.Second):
		t.Fatal("chapter image request did not complete")
		return chapterImageResult{}
	}
}

func TestPreviewChaptersStayOpenAcrossInputDevices(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	item := media.Item{ID: "movie", Type: "Movie", Name: "Movie"}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	s.chapters.itemID = item.ID
	s.chapters.entries = []media.Chapter{{Name: "Opening"}, {Name: "Next scene", StartTicks: 100000000}}
	s.handleInput(control.Event{Action: control.Chapters, Labels: control.KeyboardLabels()}, time.Now())

	other := control.Labels{control.Next: "Right", control.Back: "A", control.Open: "B"}
	s.handleInput(control.Event{Action: control.Next, Labels: other}, time.Now())
	scene := rendering.Scene{}
	s.presentChapters(&scene)
	if scene.PreviewChapters == nil || scene.PreviewChapters.Cards[1].Name != "Next scene" {
		t.Fatal("changing devices dismissed the chapter picker or left it unresponsive")
	}
	s.handleInput(control.Event{Action: control.Back, Labels: other}, time.Now())
	if s.chapters.visible || s.model.Current().Detail == nil {
		t.Fatal("Back must close the picker and keep the preview on screen")
	}
}
