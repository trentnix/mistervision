package rendering

import (
	"time"

	"mistervision/internal/caption"
	"mistervision/internal/input/control"
	"mistervision/internal/ui"
)

// videoBackdrop draws the cached companion UI while an external player owns video.
func (p *screenPainter) videoBackdrop() {
	c := p.canvas
	cache := p.cache
	art := p.scene.Artwork
	w, h := p.width, p.height
	v := &p.scene.Content

	if p.background == nil {
		cache.videoBackdrop(c, art.Backdrop)
	}
	center(c, h/2-4, truncate(v.Detail.Name, w-48, 1), titleColor, 1)
}

// renderVideoOverlay returns straight-alpha BGRA pixels independent of the
// decoder and display that will present them.
func renderVideoOverlay(w, h int, p PlaybackPresentation, now time.Time) []byte {
	return renderVideoOverlayOn(ui.NewOverlay(w, h), p, now, nil, &caption.Renderer{})
}

func renderVideoOverlayOn(c *ui.Canvas, p PlaybackPresentation, now time.Time, labels control.Labels, captions *caption.Renderer) []byte {
	w, h := c.Width, c.Height
	if c.Typeface == nil {
		cache := &sceneCache{}
		c.Typeface = cache.typeface(w, h)
	}
	if p.Tracks != nil {
		drawTrackMenu(c, p.Tracks, labels)
		return c.Pixels
	}
	if p.Chapters != nil {
		top := drawChapters(c, p.Chapters, labels)
		if p.WaitLabel != "" {
			drawVideoWait(c, p, now, top)
		}
		return c.Pixels
	}
	if p.Notice != "" {
		drawNotice(c, "", p.Notice, safeY(w, h), 6)
	}
	indicatorTop := 0
	if p.SkipLabel != "" && p.WaitLabel == "" && !p.HasDestination && p.Notice == "" {
		drawSegmentPrompt(c, p.SkipLabel, labels)
		indicatorTop = safeY(w, h) + 12 + 30 + 4
	}
	drawTransportIndicator(c, p.Transport, p.TransportOpacity, indicatorTop)
	if !p.ControlsVisible {
		drawSubtitle(c, captions, p.Subtitle, h-safeY(w, h)-8)
	}
	if !p.ControlsVisible {
		if p.WaitLabel != "" || p.ShowDestination {
			drawVideoWait(c, p, now, h)
		}
		return c.Pixels
	}
	sy := safeY(w, h)
	bottom := h - 8 - sy
	rows := videoControlRows(w, labels, p)
	extra := max(0, len(rows)-1) * controlRowHeight
	drawSubtitle(c, captions, p.Subtitle, bottom-50-extra)
	c.Shade(0, bottom-46-extra, w, h-bottom+46+extra, 210)
	center(c, bottom-36-extra, truncate(p.Title, w-48, 1), titleColor, 1)
	label := runtime(p.PositionTicks)
	if p.HasDestination {
		label = "Seek to " + runtime(p.DestinationTicks)
	}
	if p.WaitLabel != "" {
		position := p.PositionTicks
		if p.HasDestination {
			position = p.DestinationTicks
		}
		label = p.WaitLabel + " " + runtime(position)
	}
	if p.Seekable && p.DurationTicks > 0 {
		label += " / " + runtime(p.DurationTicks)
	}
	center(c, bottom-22-extra, label, dimColor, 1)
	drawControls(c, bottom, rows)
	return c.Pixels
}

// drawVideoWait draws the same playback status with or without the chapter strip.
func drawVideoWait(c *ui.Canvas, p PlaybackPresentation, now time.Time, bottom int) {
	status := *c
	if face, ok := c.Typeface.(*browsingTypeface); ok {
		larger := *face
		larger.bodyHeight = 9
		larger.bold = true
		status.Typeface = &larger
	}
	// Match the display's 4:3 shape after logical CRT pixels are stretched.
	const boxWidth = 140
	w, h := c.Width, c.Height
	boxHeight := (boxWidth*h + w/2) / w
	top := 0
	if bottom < h {
		top = safeY(w, h) + 4
		boxHeight = min(boxHeight, bottom-top-4)
	}
	centerY := (top + bottom) / 2
	drawRoundedOverlay(c, (w-boxWidth)/2, (top+bottom-boxHeight)/2, boxWidth, boxHeight)
	if p.ShowDestination {
		center(&status, centerY-12, "Seek to", 0xffffff, 1)
		center(&status, centerY+5, runtime(p.DestinationTicks), 0xffffff, 1)
		return
	}
	center(&status, centerY-12, p.WaitLabel, 0xffffff, 1)
	// Reduce in int64 before narrowing: MiSTer uses a 32-bit int.
	step := int((now.UnixMilli() / 150) % 8)
	for i := range 8 {
		color := uint32(0x505050)
		if i == step {
			color = titleColor
		}
		c.Rect(w/2-46+i*12, centerY+5, 8, 4, color)
	}
}

func videoControlRows(width int, labels control.Labels, p PlaybackPresentation) [][]controlHint {
	return controlRowsWithTrailingPair(width, videoControlHints(labels, p))
}

// videoControlHints places contextual playback actions before Stop and Play/Pause.
func videoControlHints(labels control.Labels, p PlaybackPresentation) []controlHint {
	var hints []controlHint
	if p.Seekable {
		hints = append(hints, hint(labels, control.Previous, "-30s"), hint(labels, control.Next, "+30s"))
	}
	if p.QueueNavigation {
		hints = append(hints, hint(labels, control.TrackPrevious, "Previous"), hint(labels, control.TrackNext, "Next"))
	}
	if p.TracksAvailable {
		hints = append(hints, hint(labels, control.Select, "Options"))
	}
	if p.ChapterAction != "" {
		hints = append(hints, hint(labels, p.ChapterAction, "Chapters"))
	}
	return append(hints, hint(labels, control.Back, "Stop"), playPauseHint(labels, p.Paused))
}
