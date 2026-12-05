package ui

import "image"

// Overlay composites an unscaled straight-alpha image onto either kind of
// canvas. It clips to the canvas and preserves antialiasing and transparency.
func (c *Canvas) Overlay(source *image.NRGBA, x, y int) {
	if source == nil {
		return
	}
	if c.raster != nil {
		c.Blit(source, x, y, source.Bounds().Dx(), source.Bounds().Dy())
		return
	}
	bounds := source.Bounds()
	for yy := max(0, y); yy < min(c.Height, y+bounds.Dy()); yy++ {
		for xx := max(0, x); xx < min(c.Width, x+bounds.Dx()); xx++ {
			s := (yy-y)*source.Stride + (xx-x)*4
			a := int(source.Pix[s+3])
			if a == 0 {
				continue
			}
			d := (yy*c.Width + xx) * 4
			old := 255
			if c.transparent {
				old = int(c.Pixels[d+3])
			}
			out := a + (old*(255-a)+127)/255
			for k := 0; k < 3; k++ {
				value := int(source.Pix[s+2-k])*a + (int(c.Pixels[d+k])*old*(255-a)+127)/255
				c.Pixels[d+k] = byte(min(255, (value+out/2)/out))
			}
			if c.transparent {
				c.Pixels[d+3] = byte(out)
			}
		}
	}
}

// WithOpacity paints a group of primitives at a shared opacity. draw must only
// paint inside bounds, in logical coordinates. At full opacity it draws directly.
// During a fade only the affected raster pixels are saved and blended.
func (c *Canvas) WithOpacity(bounds image.Rectangle, opacity uint8, draw func()) {
	if opacity == 0 {
		return
	}
	if opacity == 255 {
		draw()
		return
	}
	x, y, w, h := c.rasterBox(bounds.Min.X, bounds.Min.Y, bounds.Dx(), bounds.Dy())
	target := c
	if c.raster != nil {
		target = c.raster
	}
	box := image.Rect(x, y, x+w, y+h).Intersect(image.Rect(0, 0, target.Width, target.Height))
	if box.Empty() {
		return
	}
	stride := box.Dx() * 4
	saved := make([]byte, stride*box.Dy())
	row := func(y int) []byte {
		at := ((y+box.Min.Y)*target.Width + box.Min.X) * 4
		return target.Pixels[at : at+stride]
	}
	for y := range box.Dy() {
		copy(saved[y*stride:], row(y))
	}
	draw()
	a := int(opacity)
	for y := range box.Dy() {
		dst := row(y)
		src := saved[y*stride : (y+1)*stride]
		for i := 0; i < len(dst); i += 4 {
			before, after := 255-a, a
			if target.transparent {
				// Weight straight-alpha colors by their coverage before interpolating.
				before *= int(src[i+3])
				after *= int(dst[i+3])
				dst[i+3] = byte((before + after + 127) / 255)
			}
			total := before + after
			if total == 0 {
				continue
			}
			for k := range 3 {
				dst[i+k] = byte((int(src[i+k])*before + int(dst[i+k])*after + total/2) / total)
			}
		}
	}
}
