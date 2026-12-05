package rendering

import (
	"mistervision/internal/input/control"
)

// options draws a modal over the current preview or music background. It uses
// the shared browsing typeface and leaves navigation badges in their usual font.
func (p *screenPainter) options(menu *OptionsMenu) {
	c := p.canvas
	face := *p.cache.face
	face.bodyHeight = 10
	body := *c
	body.Typeface = &face
	c = &body
	w, h := p.width, p.height
	c.Shade(12, p.safeY, w-24, h-2*p.safeY, 235)
	const labelSize, valueSize = 20, 18
	top, step, rowHeight := p.safeY+48, 30, 26
	center(c, p.safeY+14, menu.Title, 0xffffff, 2)
	for i, text := range menu.Rows {
		y := top + i*step
		if i == menu.Selected {
			c.Rect(24, y, w-48, rowHeight, 0x0d377c)
		}
		right := w - 36
		if i < len(menu.Trailing) {
			if duration := p.primaryText(menu.Trailing[i], 72, valueSize, 1, 0xdbe9fa); duration != nil {
				box := duration.Bounds()
				c.Blit(duration, right-box.Dx(), y+(rowHeight-box.Dy())/2, box.Dx(), box.Dy())
				right -= box.Dx() + 12
			}
		}
		label := p.headingText(text, right-36, labelSize, 1, 0xffffff)
		if label == nil {
			continue
		}
		box := label.Bounds()
		c.Blit(label, 36, y+(rowHeight-box.Dy())/2, box.Dx(), box.Dy())
	}
	if menu.Message != "" {
		c.Wrap(36, top+len(menu.Rows)*step+6, w-72, 3, menu.Message, 0xffffff)
	}
	action := menu.Action
	if action == "" {
		action = "Select"
	}
	canSelect := !menu.Busy && (len(menu.Rows) > 0 || menu.Action == "Retry")
	var hints []controlHint
	if canSelect && len(menu.Rows) > 1 {
		hints = append(hints, pairedHint(p.scene.Controls, control.Up, control.Down, "Choose"))
	}
	hints = append(hints, hint(p.scene.Controls, control.Back, "Back"))
	if canSelect {
		hints = append(hints, hint(p.scene.Controls, control.Open, action))
	}
	drawControls(c, p.bottom, controlRows(w, hints))
}
