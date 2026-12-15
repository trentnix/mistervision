package rendering

import (
	"mistervision/internal/caption"
	"mistervision/internal/input/control"
	"mistervision/internal/ui"
)

// drawTrackMenu uses the same layout on the preview and during playback.
func drawTrackMenu(c *ui.Canvas, menu *TrackMenu, labels control.Labels) {
	body, heading := *c, *c
	if face, ok := c.Typeface.(*browsingTypeface); ok {
		regular, bold := *face, *face
		regular.bodyHeight = 10
		bold.bodyHeight, bold.bold = 11, true
		body.Typeface, heading.Typeface = &regular, &bold
	}
	w, h := c.Width, c.Height
	width := min(520, w-48)
	left := (w - width) / 2
	sy := safeY(w, h)
	top := max(sy+2, (h-250)/2)
	tabs := menu.Tabs
	if tabs == nil {
		tabs = []string{"Subtitles", "Audio", "Picture"}
	}

	var hints []controlHint
	if len(tabs) > 1 {
		hints = append(hints, pairedHint(labels, control.Previous, control.Next, "Tabs"))
	}
	if menu.Tab == 0 && menu.Delay != "" {
		hints = append(hints, hint(labels, control.TrackPrevious, "Earlier"), hint(labels, control.TrackNext, "Later"))
	}
	hints = append(hints, hint(labels, control.Back, "Back"))
	if len(menu.Rows) > 0 {
		hints = append(hints, hint(labels, control.Open, "Apply"))
	}

	// Keep the existing footer width, wrapping, and baseline outside the card.
	badgeBottom := h - 8 - sy
	controls := controlRows(w, hints)
	footer := controlsTop(badgeBottom, controls) - 6
	cardBottom := min(h-top, footer-4)
	c.Shade(left, top, width, cardBottom-top, 225)
	c.Rect(left, top, width, 34, 0x121e30)
	drawTrackTabs(&heading, left+8, top+5, width-16, tabs, menu.Tab)
	c.Shade(12, footer, w-24, h-sy+8-footer, 225)
	drawControls(c, badgeBottom, controls)

	listTop := top + 41
	listBottom := cardBottom - 6
	lines := messageLines(menu.Message, width-32, 3)
	if len(menu.Rows) == 0 {
		y := (listTop + listBottom - len(lines)*14) / 2
		for i, line := range lines {
			center(&body, y+i*14, line, dimColor, 1)
		}
		return
	}
	listBottom -= len(lines) * 14
	for i, line := range lines {
		center(&body, listBottom+i*14, line, dimColor, 1)
	}
	if menu.Delay != "" {
		listBottom -= 16
		center(&body, listBottom, menu.Delay, titleColor, 1)
	}
	drawTrackRows(&body, left+12, listTop, width-24, listBottom, menu)
}

// drawTrackTabs gives each category a fixed slot so changing tabs keeps the
// panel and its contents in place.
func drawTrackTabs(c *ui.Canvas, x, y, width int, tabs []string, active int) {
	for i, title := range tabs {
		left, right := x+i*width/len(tabs)+3, x+(i+1)*width/len(tabs)-3
		textColor := uint32(dimColor)
		if i == active {
			c.Rect(left, y+22, right-left, 2, titleColor)
			textColor = titleColor
		}
		c.Text(max(left+4, (left+right-c.MeasureText(title, 1))/2), y+5, title, textColor, right-4)
	}
}

// drawTrackRows keeps the selected choice visible independently of row focus.
func drawTrackRows(c *ui.Canvas, x, top, width, bottom int, menu *TrackMenu) {
	const rowHeight = 24
	visible := max(1, (bottom-top)/rowHeight)
	start := max(0, min(menu.Selected-visible/2, len(menu.Rows)-visible))
	end := min(len(menu.Rows), start+visible)
	const selectedLabel = "Selected"
	labelRight := x + width - 32
	labelX := labelRight - c.MeasureText(selectedLabel, 1)
	for i := start; i < end; i++ {
		y := top + (i-start)*rowHeight
		row := menu.Rows[i]
		if i == menu.Selected {
			c.Rect(x, y, width, rowHeight-2, 0x173b70)
			c.Rect(x, y, 3, rowHeight-2, 0x8bc6ff)
		}
		if row.Active {
			c.Text(labelX, y+5, selectedLabel, 0xffffff, labelRight)
		}
		right := labelX - 18
		if row.Detail != "" {
			detailX := right - c.MeasureText(row.Detail, 1)
			c.Text(detailX, y+5, row.Detail, 0xffffff, right)
			right = detailX - 12
		}
		c.Text(x+12, y+5, row.Label, 0xffffff, right)
	}
	if start > 0 {
		c.BitmapText(x+width-16, top+6, "^", titleColor, x+width)
	}
	if end < len(menu.Rows) {
		c.BitmapText(x+width-16, top+(end-start-1)*rowHeight+6, "v", titleColor, x+width)
	}
}

// drawSubtitle keeps the offset cue within the viewport and above the controls.
func drawSubtitle(c *ui.Canvas, captions *caption.Renderer, text string, bottom, limit, offset int) {
	image := captions.Image(text, c.Width, c.Height)
	if image == nil {
		return
	}
	height := image.Bounds().Dy()
	y := bottom - height
	if offset != 0 {
		// Limit the input before adding it so even extreme settings cannot overflow.
		offset = min(max(offset, -c.Height), c.Height)
		y = min(max(0, y+offset), max(0, limit-height))
	}
	c.Overlay(image, (c.Width-image.Bounds().Dx())/2, y)
}
