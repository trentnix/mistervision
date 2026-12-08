package browser

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

// chapterPicker follows one video from its preview through playback and seeks.
// Keep the current viewport cached, with at most one image request in flight.
type chapterPicker struct {
	ctx             context.Context
	cancel          context.CancelFunc
	generation      uint64
	itemID          string
	entries         []media.Chapter
	images          map[int]chapterImage
	visit           uint64
	visible         bool
	focus           int
	fetching        bool
	retryOnPlayback bool
}

func (p *chapterPicker) reset() {
	if p.cancel != nil {
		p.cancel()
	}
	*p = chapterPicker{generation: p.generation + 1}
}

type chaptersResult struct {
	generation uint64
	entries    []media.Chapter
	imageIndex int
	thumbnail  *image.RGBA
	preview    bool
	err        error
}

// loadChapters keeps the preview's metadata and thumbnails when the same
// item starts playing. Playback gets one fresh attempt after a transient
// preview failure. A different item cancels any pending requests.
func (s *browserSession) loadChapters(item *media.Item, start *int64) {
	p := &s.chapters
	source, ok := s.client.(media.ChapterSource)
	if !ok || !isVideoPreview(item) {
		if p.itemID != "" {
			p.reset()
		}
		return
	}
	preview := !s.controller.running
	if p.itemID == item.ID && (preview || !p.retryOnPlayback) {
		return
	}
	p.reset()
	id, duration := item.ID, item.RunTimeTicks
	p.itemID = id
	p.ctx, p.cancel = context.WithCancel(s.ctx)
	ctx, generation := p.ctx, p.generation
	position := item.UserData.PlaybackPositionTicks
	if start != nil {
		position = *start
	}
	go func() {
		work, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		entries, err := source.Chapters(work, id)
		result := chaptersResult{generation: generation, preview: preview, err: err}
		if err == nil {
			result.entries = validChapters(entries, duration)
			// Verify an image before advertising the action. Try from the resume
			// chapter so the first opening usually has that thumbnail ready.
			start := max(0, chapterAt(result.entries, position))
			for offset := 0; offset < len(result.entries) && work.Err() == nil; offset++ {
				i := (start + offset) % len(result.entries)
				ref := result.entries[i].Thumbnail
				if ref == "" {
					continue
				}
				// Leave room for later candidates if one thumbnail is slow.
				probe, cancelProbe := context.WithTimeout(work, 2*time.Second)
				thumbnail, err := fetchChapterImage(probe, source, id, ref)
				cancelProbe()
				if thumbnail != nil {
					result.thumbnail, result.imageIndex, result.err = thumbnail, i, nil
					break
				}
				// A later 404 cannot erase an earlier transient error.
				if result.err == nil || retryChapterLoad(err) {
					result.err = err
				}
			}
		}
		if result.thumbnail == nil && work.Err() != nil {
			result.err = work.Err()
		}
		s.send(ctx, result)
	}()
}

func validChapters(entries []media.Chapter, duration int64) []media.Chapter {
	slices.SortStableFunc(entries, func(a, b media.Chapter) int {
		return cmp.Compare(a.StartTicks, b.StartTicks)
	})
	valid := entries[:0]
	for _, entry := range entries {
		if entry.StartTicks < 0 || duration > 0 && entry.StartTicks >= duration {
			continue
		}
		if last := len(valid) - 1; last >= 0 && valid[last].StartTicks == entry.StartTicks {
			if valid[last].Thumbnail == "" && entry.Thumbnail != "" {
				valid[last].Thumbnail = entry.Thumbnail
			}
			continue
		}
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" {
			entry.Name = fmt.Sprintf("Chapter %d", len(valid)+1)
		}
		valid = append(valid, entry)
	}
	return valid
}

func chapterAt(entries []media.Chapter, position int64) int {
	return sort.Search(len(entries), func(i int) bool { return entries[i].StartTicks > position }) - 1
}

func fetchChapterImage(ctx context.Context, source media.ChapterSource, id, ref string) (*image.RGBA, error) {
	im, err := source.ChapterThumbnail(ctx, id, ref)
	if err != nil || im == nil || im.Bounds().Empty() {
		return nil, err
	}
	if rgba, ok := im.(*image.RGBA); ok {
		return rgba, nil
	}
	// Convert once for the compositor's fast path, outside the playback loop.
	rgba := image.NewRGBA(im.Bounds())
	draw.Draw(rgba, rgba.Bounds(), im, im.Bounds().Min, draw.Src)
	return rgba, nil
}

func retryChapterLoad(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, media.ErrUnavailable) ||
		errors.Is(err, media.ErrServerFailure)
}

func (r chaptersResult) apply(s *browserSession) bool {
	p := &s.chapters
	if r.generation != p.generation || p.itemID == "" {
		return false
	}
	s.config.Diagnostics.Record("browser.chapters", slog.Int("count", len(r.entries)), slog.Bool("has_image", r.thumbnail != nil),
		slog.String("error_kind", diagnostics.ErrorKind(r.err)))
	if r.thumbnail == nil {
		p.retryOnPlayback = r.preview && retryChapterLoad(r.err)
		c := s.controller
		if p.retryOnPlayback && c.running && !c.stoppedByUser && c.item.ID == p.itemID {
			// The preview request can fail after the decoder has started.
			s.loadChapters(&c.item, nil)
		}
		return false
	}
	p.entries = r.entries
	p.images = map[int]chapterImage{r.imageIndex: {thumbnail: r.thumbnail}}
	return true
}

type chapterImage struct {
	thumbnail *image.RGBA
	retry     bool
}

type chapterImageResult struct {
	generation uint64
	visit      uint64
	index      int
	image      chapterImage
}

func (r chapterImageResult) apply(s *browserSession) bool {
	p := &s.chapters
	if r.generation != p.generation || p.itemID == "" {
		return false
	}
	p.fetching = false
	// Reopening while a previous request is in flight must still allow a
	// retry in the new visit. Keep successes and permanent misses either way.
	if !r.image.retry || r.visit == p.visit {
		p.images[r.index] = r.image
	}
	s.loadChapterImages()
	return p.visible
}

func (s *browserSession) loadChapterImages() {
	p := &s.chapters
	if !p.visible || p.fetching {
		return
	}
	source, ok := s.client.(media.ChapterSource)
	if !ok {
		return
	}
	for i := range p.images {
		if i < p.focus-5 || i > p.focus+5 {
			delete(p.images, i)
		}
	}
	for _, i := range [3]int{p.focus, p.focus - 1, p.focus + 1} {
		if i < 0 || i >= len(p.entries) || p.entries[i].Thumbnail == "" {
			continue
		}
		if _, fetched := p.images[i]; fetched {
			continue
		}
		ctx, id, ref := p.ctx, p.itemID, p.entries[i].Thumbnail
		generation, visit := p.generation, p.visit
		p.fetching = true
		go func() {
			work, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			thumbnail, err := fetchChapterImage(work, source, id, ref)
			s.send(ctx, chapterImageResult{
				generation: generation, visit: visit, index: i,
				image: chapterImage{thumbnail: thumbnail, retry: retryChapterLoad(err)},
			})
		}()
		return
	}
}

func (s *browserSession) chapterShortcut() control.Action {
	for _, action := range [...]control.Action{control.Chapters, control.MusicBrowse} {
		if s.controls.Name(action) != "" {
			return action
		}
	}
	return ""
}

func (s *browserSession) canBrowseChapters() bool {
	c := s.controller
	return s.chapters.itemID == c.item.ID && len(s.chapters.entries) > 0 && c.running && !c.stoppedByUser && c.state.PlayingVideo &&
		c.state.ProgressSeen && !c.picker.visible && c.state.SeekTarget == nil && c.seekPhase == seekInactive
}

func (s *browserSession) onChapterPreview() bool {
	item := s.model.Current().Detail
	return s.setup.Kind == rendering.SetupHidden && isVideoPreview(item) && s.chapters.itemID == item.ID
}

func (s *browserSession) handleChapterKey(key control.Action, repeated bool, now time.Time) (handled, changed bool) {
	p, c := &s.chapters, s.controller
	if len(p.entries) == 0 {
		return false, false
	}
	shortcut := s.chapterShortcut()
	if c.running {
		if !s.canBrowseChapters() {
			p.visible = false
			return false, false
		}
	} else if s.about.Visible || s.media.pending || s.model.Notice != "" || !s.onChapterPreview() {
		return false, false
	}
	if !p.visible {
		if repeated || shortcut == "" || key != shortcut {
			return false, false
		}
		var position int64
		if c.running {
			if !c.state.ControlsVisible(now) || c.state.videoWaitLabel(now) != "" {
				return false, false
			}
			position = c.state.PositionTicks
		} else {
			position = s.model.Current().Detail.UserData.PlaybackPositionTicks
		}
		p.open(max(0, chapterAt(p.entries, position)))
		c.state.HideControls()
		s.loadChapterImages()
		return true, true
	}
	switch key {
	case control.Previous, control.Next:
		delta := 1
		if key == control.Previous {
			delta = -1
		}
		focus := max(0, min(p.focus+delta, len(p.entries)-1))
		if p.focus == focus {
			return true, false
		}
		p.focus = focus
		s.loadChapterImages()
		return true, true
	case control.Open, control.Back, shortcut:
		if repeated {
			return true, false
		}
		p.visible = false
		if key == control.Open {
			start := p.entries[p.focus].StartTicks
			if c.running {
				c.jumpTo(start, now)
			} else {
				s.startPreviewPlayback(&start)
			}
		}
		return true, true
	default:
		return true, false
	}
}

func (s *browserSession) presentChapters(scene *rendering.Scene) {
	p := &s.chapters
	if !scene.Playback.Active {
		if s.onChapterPreview() {
			// Reserve the footer row before the thumbnail probe finishes.
			scene.PreviewChapterAction = s.chapterShortcut()
			scene.PreviewChaptersAvailable = len(p.entries) > 0 && !s.media.pending && s.model.Notice == ""
			if scene.PreviewChaptersAvailable {
				scene.PreviewChapters = p.presentation(-1)
			}
		}
		return
	}
	if !s.canBrowseChapters() {
		return
	}
	if scene.Playback.WaitLabel == "" {
		scene.Playback.ChapterAction = s.chapterShortcut()
	}
	scene.Playback.Chapters = p.presentation(chapterAt(p.entries, scene.Playback.PositionTicks))
}

func (p *chapterPicker) open(focus int) {
	p.visible, p.focus = true, focus
	p.visit++
	for i, im := range p.images {
		if im.retry {
			delete(p.images, i)
		}
	}
}

func (p *chapterPicker) presentation(current int) *rendering.ChapterStrip {
	if !p.visible {
		return nil
	}
	strip := &rendering.ChapterStrip{}
	for slot := range strip.Cards {
		i := p.focus + slot - 1
		if i < 0 || i >= len(p.entries) {
			continue
		}
		chapter := p.entries[i]
		im, fetched := p.images[i]
		strip.Cards[slot] = rendering.ChapterCard{
			Name: chapter.Name, StartTicks: chapter.StartTicks, Current: i == current,
			Thumbnail: im.thumbnail, Loading: !fetched && chapter.Thumbnail != "",
		}
	}
	return strip
}
