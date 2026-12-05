package rendering

import "mistervision/internal/ui"

func (p *screenPainter) musicJump(letter string) {
	const width, padding, gap, letterSize = 168, 10, 8, 44
	title := "Jump to letter"
	if letter == "…" {
		title = "Finding letters..."
	}
	heading := p.listText(title, width-12, 16, 0xffffff, true)
	// Reserve one font band for every letter, including the space below the baseline.
	band := p.listText("Ag", width-12, letterSize, titleColor, true).Bounds()
	glyph := p.headingText(letter, width-12, letterSize, 1, titleColor)

	height := 2*padding + heading.Bounds().Dy() + gap + band.Dy()
	top := (p.height - height) / 2
	drawRoundedOverlay(p.canvas, (p.width-width)/2, top, width, height)
	draw := func(label *ui.RasterImage, y int) {
		bounds := label.Bounds()
		p.canvas.Blit(label, (p.width-bounds.Dx())/2, y, bounds.Dx(), bounds.Dy())
	}
	draw(heading, top+padding)
	draw(glyph, top+padding+heading.Bounds().Dy()+gap-band.Min.Y)
}
