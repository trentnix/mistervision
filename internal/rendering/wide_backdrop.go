package rendering

import (
	"image"
	"math"

	"mistervision/internal/ui"
)

// wideBackdrop paints a full-frame background behind a separately positioned UI viewport.
type wideBackdrop struct {
	width, height         int
	baseWidth             int
	origin, logicalOffset image.Point
	carouselWing          int // Extra logical width on either side of the 4:3 viewport.
	canvas                *ui.Canvas
	cache                 sceneCache
	full                  *ui.Canvas
	music                 *ui.Canvas
}

// SetDisplayAspect enables full-width UI backgrounds on wide displays.
// Call before Render. Foreground layout stays in its centered 4:3 viewport.
func (r *RasterRenderer) SetDisplayAspect(aspect float64) {
	r.wide = nil
	r.cache = sceneCache{}
	if aspect <= 4.0/3 || r.rasterWidth <= 0 || r.rasterHeight <= 0 || math.IsNaN(aspect) || math.IsInf(aspect, 0) {
		return
	}
	r.wide = &wideBackdrop{width: int(math.Round(float64(r.rasterWidth) * aspect / (4.0 / 3))), height: r.rasterHeight}
}

func (b *wideBackdrop) draw(foreground *ui.Canvas, s Scene, anim Animation, w, h, rw int, viewport image.Rectangle, offset image.Point) {
	b.origin = viewport.Min.Add(image.Pt((b.width-rw)/2, 0))
	b.logicalOffset = offset
	b.carouselWing = (b.width - rw) * w / (2 * rw)
	rh := b.height
	// Extend the same pixel density in both directions, then crop vertically.
	height := max(b.height, int(math.Round(float64(rh)*float64(b.width)/float64(rw))))
	if b.canvas == nil || b.canvas.Width != w || b.canvas.Height != h || b.baseWidth != rw {
		b.canvas = ui.NewRaster(w, h, b.width, height)
		b.baseWidth = rw
		b.cache = sceneCache{}
		b.full = ui.NewRaster(w, h, b.width, b.height)
	}
	if s.About.Visible || s.Setup.Kind != SetupHidden {
		b.full.Rect(0, 0, b.full.Width, b.full.Height, 0x0b0d13)
	} else if s.PostPlay == nil && s.Content.Detail != nil && s.Content.Detail.Type == "Photo" {
		clear(b.full.Pixels)
		b.full.Image(s.Artwork.Photo, 0, 0, w, h)
	} else if s.Video {
		b.cache.videoBackdrop(b.full, s.Artwork.Backdrop)
	} else if s.Audio {
		clear(b.full.Pixels) // Music paints its background after calculating artwork bounds.
		return
	} else if s.PostPlay != nil || s.Content.Detail != nil || !s.Root || s.ListMode {
		b.drawBrowsing(s, float64(b.width)/float64(rw)*(4.0/3))
	} else if s.Background != nil {
		b.cache.customBackgroundAspect(b.full, s.Background, float64(b.width)/float64(rw)*(4.0/3))
	} else {
		clear(b.canvas.Pixels)
		if len(s.Artwork.Covers) > 0 {
			music := s.Content.Item() != nil && s.Content.Item().CollectionType == "music"
			b.cache.mosaic(b.canvas, s.Artwork.Covers, music, anim.Seconds)
		}
		_, bh := b.canvas.RasterSize()
		top := (bh - b.height) / 2
		copy(b.full.Pixels, b.canvas.Pixels[top*b.width*4:(top+b.height)*b.width*4])
	}
	b.copyForeground(foreground)
}

// copyForeground seeds the foreground viewport with its part of the full background.
func (b *wideBackdrop) copyForeground(foreground *ui.Canvas) {
	_, rh := foreground.RasterSize()
	b.copyForegroundRows(foreground, 0, rh)
}

// copyForegroundRows copies a raster row range without redrawing its text or artwork.
func (b *wideBackdrop) copyForegroundRows(foreground *ui.Canvas, first, end int) {
	rw, rh := foreground.RasterSize()
	left, top := b.origin.X, b.origin.Y
	for y := max(0, first); y < min(rh, end); y++ {
		copy(foreground.Pixels[y*rw*4:(y+1)*rw*4], b.full.Pixels[((top+y)*b.width+left)*4:((top+y)*b.width+left+rw)*4])
	}
}

// drawBrowsing caches the full-screen artwork independently of foreground posters.
func (b *wideBackdrop) drawBrowsing(s Scene, aspect float64) {
	detail := s.PostPlay != nil || s.Content.Detail != nil
	custom := s.Background
	if detail {
		custom = nil
	}
	art := s.Artwork
	art.Primary = nil
	b.cache.backdrop(b.full, art, detail, custom, image.Rectangle{}, func(layer *ui.Canvas) {
		if custom != nil {
			b.cache.customBackgroundAspect(layer, custom, aspect)
			return
		}
		if b.width == b.baseWidth {
			drawCRTBackdrop(layer, art.Backdrop, layer.Height*3/4, detail)
			return
		}
		if art.Backdrop == nil {
			return
		}
		drawBackgroundAspect(layer, art.Backdrop, aspect)
		full := layer.Height * 3 / 4
		for y := 0; y < layer.Height; y++ {
			brightness := max(0, 255-y*255/max(1, full-1))
			if !detail {
				brightness = brightness * 110 / 255
			}
			layer.Shade(0, y, layer.Width, 1, 255-brightness)
		}
	})
}

func (b *wideBackdrop) compose(foreground *ui.Canvas) []byte {
	rw, rh := foreground.RasterSize()
	placeRows(b.full.Pixels, b.width, foreground.Pixels, rw, rh, b.origin)
	return b.full.Pixels
}

// placeRows copies a tightly packed foreground into its rectangle in the complete frame.
func placeRows(dst []byte, stride int, src []byte, w, h int, point image.Point) {
	for y := 0; y < h; y++ {
		i := ((point.Y+y)*stride + point.X) * 4
		copy(dst[i:i+w*4], src[y*w*4:(y+1)*w*4])
	}
}
