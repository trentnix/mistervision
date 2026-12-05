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
	seeking := p.ShowDestination
	if label := p.WaitLabel; !p.ControlsVisible && (label != "" || seeking) {
		// Emphasize status text without changing captions or playback controls.
		status := *c
		if face, ok := c.Typeface.(*browsingTypeface); ok {
			larger := *face
			larger.bodyHeight = 9
			larger.bold = true
			status.Typeface = &larger
		}
		// Match the display's 4:3 shape after logical CRT pixels are stretched.
		boxWidth := 140
		boxHeight := (boxWidth*h + w/2) / w
		drawRoundedOverlay(c, (w-boxWidth)/2, (h-boxHeight)/2, boxWidth, boxHeight)
		if seeking {
			center(&status, h/2-12, "Seek to", 0xffffff, 1)
			center(&status, h/2+5, runtime(p.DestinationTicks), 0xffffff, 1)
			return c.Pixels
		}
		center(&status, h/2-12, label, 0xffffff, 1)
		// Reduce in int64 before narrowing: MiSTer uses a 32-bit int.
		step := int((now.UnixMilli() / 150) % 8)
		for i := 0; i < 8; i++ {
			color := uint32(0x505050)
			if i == step {
				color = titleColor
			}
			c.Rect(w/2-46+i*12, h/2+5, 8, 4, color)
		}
	}
	if !p.ControlsVisible {
		return c.Pixels
	}
	sy := safeY(w, h)
	bottom := h - 8 - sy
	rows := controlRows(w, videoControlHints(labels, p))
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
	return append(hints, hint(labels, control.Back, "Stop"), playPauseHint(labels, p.Paused))
}
