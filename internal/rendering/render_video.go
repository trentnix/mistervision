package rendering

import (
	"image"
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
	return renderVideoOverlayOn(ui.NewOverlay(w, h), p, now, nil, &caption.Renderer{}, 0)
}

func renderVideoOverlayOn(c *ui.Canvas, p PlaybackPresentation, now time.Time, labels control.Labels, captions *caption.Renderer, subtitleOffset int) []byte {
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
		drawSubtitle(c, captions, p.Subtitle, h-safeY(w, h)-8, h-8, subtitleOffset)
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
	menuTop := bottom - 46 - extra
	if p.ShowDestination && p.SeekThumbnail != nil {
		drawControlsThumbnail(c, p.SeekThumbnail, menuTop)
	}
	drawSubtitle(c, captions, p.Subtitle, menuTop-4, menuTop-2, subtitleOffset)
	c.Shade(0, menuTop, w, h-menuTop, 210)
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
	if p.ShowDestination {
		drawSeekCard(&status, p, now, centerY-13)
		return
	}
	drawRoundedOverlay(c, (w-boxWidth)/2, (top+bottom-boxHeight)/2, boxWidth, boxHeight)
	center(&status, centerY-12, p.WaitLabel, 0xffffff, 1)
	drawWaitProgress(c, now, centerY+5)
}

func drawWaitProgress(c *ui.Canvas, now time.Time, y int) {
	// Reduce in int64 before narrowing: MiSTer uses a 32-bit int.
	step := int((now.UnixMilli() / 150) % 8)
	for i := range 8 {
		color := uint32(0x505050)
		if i == step {
			color = titleColor
		}
		c.Rect(c.Width/2-46+i*12, y, 8, 4, color)
	}
}

// drawSeekCard anchors the readout and extends the same panel upward when a
// thumbnail arrives. The status and time stay on one line below the picture.
func drawSeekCard(c *ui.Canvas, p PlaybackPresentation, now time.Time, readoutTop int) {
	const inset, readoutHeight = 7, 34
	label := p.WaitLabel
	if label == "" {
		label = "Seek to"
	}
	timeText := runtime(p.DestinationTicks)
	clock := *c
	if face, ok := c.Typeface.(*browsingTypeface); ok {
		larger := *face
		larger.bodyHeight = 13
		clock.Typeface = &larger
	}
	timeWidth := clock.MeasureText(timeText, 1)
	// Reserve room for both handoff labels so the card stays put when they change.
	labelWidth := max(c.MeasureText(label, 1), c.MeasureText("Seeking...", 1), c.MeasureText("Loading...", 1))
	width := min(c.Width-2*inset, max(184, labelWidth+timeWidth+5*inset))
	x := (c.Width - width) / 2
	imageWidth := width - 2*inset
	imageHeight := seekImageHeight(c, p.SeekThumbnail, imageWidth, min(c.Height/4, readoutTop-inset))
	top := readoutTop
	if imageHeight > 0 {
		top -= imageHeight + inset
	}
	drawRoundedOverlay(c, x, top, width, readoutTop+readoutHeight-top)
	if imageHeight > 0 {
		drawSeekImage(c, p.SeekThumbnail, x+inset, top+inset, imageWidth, imageHeight)
	}

	edge := x + width - 2*inset
	timeX := edge - timeWidth
	c.Text(x+2*inset, readoutTop+11, label, dimColor, timeX-inset)
	clock.Text(timeX, readoutTop+8, timeText, 0xffffff, edge)

	if p.WaitLabel != "" {
		left, trackWidth := x+2*inset, width-4*inset
		y := readoutTop + 26
		c.Rect(left, y, trackWidth, 2, 0x555555)
		dash := min(17, trackWidth)
		step := int((now.UnixMilli() / 110) % 8)
		c.Rect(left+step*(trackWidth-dash)/7, y, dash, 2, titleColor)
	}
}

// drawControlsThumbnail docks the picture above the open control panel.
func drawControlsThumbnail(c *ui.Canvas, thumbnail *image.RGBA, bottom int) {
	const inset = 4
	width := min(98, c.Width/4)
	height := seekImageHeight(c, thumbnail, width, c.Height/6)
	if height <= 0 {
		return
	}
	x, y := c.Width-width-24, bottom-height-inset
	c.Shade(x-inset, y-inset, width+2*inset, height+2*inset, 210)
	drawSeekImage(c, thumbnail, x, y, width, height)
}

func seekImageHeight(c *ui.Canvas, im *image.RGBA, width, limit int) int {
	if im == nil || im.Bounds().Empty() || width <= 0 || limit <= 0 {
		return 0
	}
	size := im.Bounds().Size()
	return min(limit, max(1, width*size.Y*c.Height*4/(size.X*c.Width*3)))
}

func drawSeekImage(c *ui.Canvas, im *image.RGBA, x, y, w, h int) {
	// Blit preserves the canvas alpha, so give the thumbnail an opaque backing.
	c.Rect(x, y, w, h, 0)
	c.Image(im, x, y, w, h)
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
