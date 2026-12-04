package rendering

import (
	"image"
	"mistervision/internal/ui"
)

// drawTransportIndicator draws a small badge inside the CRT-safe upper right.
// Its 320×240 design coordinates keep the glyph square on a 4:3 display.
// minY leaves space for an active skip prompt.
func drawTransportIndicator(c *ui.Canvas, indicator TransportIndicator, opacity uint8, minY int) {
	if indicator == TransportHidden || opacity == 0 {
		return
	}
	x := func(col int) int { return c.Width - ((320-col)*c.Width+160)/320 }
	top := max(minY, (16*c.Height+120)/240)
	y := func(row int) int { return top + (row*c.Height+120)/240 }
	const left, right = 278, 303
	const ink = 0xf7f7f4
	rect := func(col, row, width, height int, color uint32) {
		c.Rect(x(col), y(row), x(col+width)-x(col), y(row+height)-y(row), color)
	}
	bounds := image.Rect(x(left), top, x(right), y(23))
	c.WithOpacity(bounds, opacity, func() {
		drawRoundedOverlay(c, x(left), top, x(right)-x(left), y(23)-top)
		if indicator == TransportPause {
			rect(left+7, 5, 4, 13, ink)
			rect(left+14, 5, 4, 13, ink)
			return
		}
		const glyphWidth = 13
		for row := -6; row <= 6; row++ {
			rect(left+(right-left-glyphWidth)/2, 11+row, glyphWidth-2*max(row, -row), 1, ink)
		}
	})
}
