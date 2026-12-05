package musicviz

import (
	"math"
	"mistervision/internal/ui"
)

// equalizer draws one segmented column per measured band, from bass to treble.
// Height follows the latest audio window directly, including the return to silence.
type equalizer struct{}

func (equalizer) Draw(c *ui.Canvas, f Frame, _ float64) {
	const maxSteps = 24
	width := c.Width * 3 / 4
	left := (c.Width - width) / 2
	top, bottom := c.Height/8-c.Height/20, c.Height*7/10
	if !f.VisualBounds.Empty() {
		top, bottom = f.VisualBounds.Min.Y, f.VisualBounds.Max.Y
	}
	if bottom <= top {
		return
	}
	steps := min(maxSteps, max(1, (bottom-top)/3))
	// Move the stack down by half a segment pitch to close the gap above the baseline.
	stackOffset := ((bottom-top)/steps + 1) / 2
	// The fixed scale leaves room for transients even during loud passages.
	// Squaring the normalized dB level keeps low-energy neighboring bands short.
	const floorDB, peakDB = -54, -6
	palette := [...]uint32{0x43c961, 0x63d155, 0xe2d84c, 0xf4cf43, 0xf7a63e, 0xff8935, 0xf35540}
	for i, band := range f.Bands {
		count := 1
		if band > 0 {
			level := max(0, min(1, (20*math.Log10(band)-floorDB)/(peakDB-floorDB)))
			count += int(math.Round(float64(steps-1) * level * level))
		}
		x := left + i*width/len(f.Bands)
		slot := left + (i+1)*width/len(f.Bands) - x
		for j := range count {
			y := bottom - (j+1)*(bottom-top)/steps
			h := bottom - j*(bottom-top)/steps - y
			color := palette[j*len(palette)/steps]
			if j == 0 {
				// A thin, dim reference line stays visible when the band is silent.
				y = bottom - 1
				h = 1
				color = 0x357246
			} else {
				y += stackOffset
			}
			c.Rect(x+slot/8, y, slot*3/4, max(1, h-1), color)
		}
	}
}
