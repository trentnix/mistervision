package rendering

import (
	"fmt"
	"image"
	"math"
	"strings"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/ui"
)

// PreviewTracksLabel names the playback options on a video preview.
const PreviewTracksLabel = "Playback Options"

// details draws metadata and reserves space for the preview's button badges.
func (p *screenPainter) details() [][]controlHint {
	c := p.canvas
	cache := p.cache
	art := p.scene.Artwork
	w, h := p.width, p.height
	sy := p.safeY
	v := &p.scene.Content
	labels := p.scene.Controls
	action := "Play"
	if v.CanResume {
		action = "Resume"
	}
	var hints []controlHint
	if p.scene.OptionsAvailable {
		label := "Mark watched"
		if v.Detail.UserData.Played {
			label = "Mark unwatched"
		}
		hints = append(hints, hint(labels, control.Down, label))
	}
	if v.CanResume {
		hints = append(hints, hint(labels, control.Select, "Restart"))
	}
	if tracks := p.scene.PreviewTrackAction; tracks != "" {
		hints = append(hints, hint(labels, tracks, PreviewTracksLabel))
	}
	if v.Error != "" || p.scene.SelectionError != "" {
		hints = append(hints, hint(labels, control.Retry, "Retry"))
	}
	navigation := []controlHint{hint(labels, control.Back, "Back"), hint(labels, control.Open, action)}
	var rows [][]controlHint
	if chapters := p.scene.PreviewChapterAction; chapters != "" {
		if p.scene.PreviewChaptersAvailable {
			navigation = append([]controlHint{hint(labels, chapters, "Chapters")}, navigation...)
		}
		rows = controlRows(w, hints, navigation)
	} else {
		rows = controlRowsWithTrailingPair(w, append(hints, navigation...))
	}
	extra := max(0, len(rows)-1) * controlRowHeight

	hero := max(80, min(150, h-88)-extra)
	full := max(h*3/4, hero)
	p.previewBackdrop(full)
	p.clock()
	// Preview metadata and synopsis need stronger strokes on low-resolution CRTs.
	// Restore the shared face before the caller draws navigation and notices.
	originalFace := c.Typeface
	face := *cache.face
	face.bold = true
	face.bodyHeight = 9
	c.Typeface = &face
	defer func() { c.Typeface = originalFace }()
	overviewBottom := controlsTop(p.bottom, rows) - 4
	if p.footerMessage() != "" {
		overviewBottom -= 12
	}
	statusY := overviewBottom - 10
	hasTrackSummary := p.scene.PreviewTrackSummary != (TrackSummary{})
	if p.scene.OptionsAvailable || p.scene.PreviewTrackAction != "" || hasTrackSummary {
		overviewBottom -= 14
	}
	cy := hero - 22 + 3
	ty := max(hero+4, h-8-sy-34-50-extra)
	if strings.TrimSpace(v.Detail.Overview) == "" {
		// Without a synopsis, anchor the title and metadata above the controls
		// instead of reserving an empty description block.
		ty = overviewBottom - 12
		cy = ty - 23
	}
	if art.Logo != nil {
		c.Image(art.Logo, (w-480)/2, cy-22, 480, 44)
	} else {
		if title := p.headingText(itemTitle(*v.Detail), w-48, 28, 1, 0xffffff); title != nil {
			c.Blit(title, (w-title.Bounds().Dx())/2, cy-6, title.Bounds().Dx(), title.Bounds().Dy())
		}
	}
	metadataX := 24
	if v.Detail.ProductionYear > 0 {
		year := fmt.Sprint(v.Detail.ProductionYear)
		c.Text(metadataX, ty, year, dimColor, w)
		metadataX += c.MeasureText(year, 1) + 8
	}
	if v.Detail.CommunityRating > 0 {
		for y := 0; y < 5; y++ {
			inset := int(math.Abs(float64(y - 2)))
			c.Rect(metadataX+inset, ty+1+y, 5-2*inset, 1, 0xffd700)
		}
		rating := fmt.Sprintf("%.1f", v.Detail.CommunityRating)
		c.Text(metadataX+9, ty, rating, dimColor, w)
		metadataX += 17 + c.MeasureText(rating, 1)
	}
	item := *v.Detail
	if p.scene.PreviewDurationTicks > 0 {
		item.RunTimeTicks = p.scene.PreviewDurationTicks
	}
	s, col := subtitle(item)
	if media.IsLive(*v.Detail) {
		center(c, ty, truncate(s, w-48, 1), col, 1)
	} else {
		c.Text(max(metadataX, w-24-c.MeasureText(s, 1)), ty, s, col, w-24)
	}
	// Share the reserved status line with watched feedback.
	if p.scene.OptionsAvailable && p.scene.WatchedMessage != "" {
		center(c, statusY, truncate(p.scene.WatchedMessage, w-48, 1), 0xffffff, 1)
	} else if hasTrackSummary {
		p.drawPreviewTrackSummary(statusY - 4)
	}
	lines := min(3, (overviewBottom-(ty+16))/10)
	if lines > 0 {
		c.Wrap(24, ty+16, w-48, lines, v.Detail.Overview, 0xffffff)
	}

	return rows
}

// drawPreviewTrackSummary fits both choices on one line, lending unused space
// from the shorter choice to the longer one.
func (p *screenPainter) drawPreviewTrackSummary(y int) {
	const size = 18
	summary := p.scene.PreviewTrackSummary
	width := p.width - 64
	if summary.Audio == "" || summary.Subtitles == "" {
		if label := p.headingText(summary.Audio+summary.Subtitles, width, size, 1, dimColor); label != nil {
			box := label.Bounds()
			p.canvas.Blit(label, (p.width-box.Dx())/2, y, box.Dx(), box.Dy())
		}
		return
	}
	separator := p.headingText("·", width, size, 1, dimColor)
	audio := p.headingText(summary.Audio, width, size, 1, dimColor)
	subs := p.headingText(summary.Subtitles, width, size, 1, dimColor)
	if separator == nil || audio == nil || subs == nil {
		return
	}
	available := width - separator.Bounds().Dx()
	if audio.Bounds().Dx()+subs.Bounds().Dx() > available {
		audioWidth := available - min(available/2, subs.Bounds().Dx())
		subsWidth := available - min(available/2, audio.Bounds().Dx())
		audio = p.headingText(summary.Audio, audioWidth, size, 1, dimColor)
		subs = p.headingText(summary.Subtitles, subsWidth, size, 1, dimColor)
		if audio == nil || subs == nil {
			return
		}
	}
	x := (p.width - audio.Bounds().Dx() - separator.Bounds().Dx() - subs.Bounds().Dx()) / 2
	for _, label := range []*ui.RasterImage{audio, separator, subs} {
		box := label.Bounds()
		p.canvas.Blit(label, x, y, box.Dx(), box.Dy())
		x += box.Dx()
	}
}

// previewBackdrop shares cached, shaded artwork between media previews and the
// next-episode screen. Widescreen output already supplies the matching gradient.
func (p *screenPainter) previewBackdrop(full int) {
	c, art := p.canvas, p.scene.Artwork
	p.cache.backdrop(c, art, true, nil, image.Rectangle{}, func(layer *ui.Canvas) {
		if p.background != nil {
			copy(layer.Pixels, c.Pixels)
			return
		}
		drawCRTBackdrop(layer, art.Backdrop, full, true)
	})
}
