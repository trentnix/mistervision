package caption

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
)

// Label returns owned, antialiased text using the caption fonts without their
// video outline. Layout uses physical pixels, then scaleY accounts for the
// display's pixel aspect ratio. Text is left aligned and truncated to limit
// lines. Callers must cache repeated labels and serialize use of the renderer.
func (r *Renderer) Label(text string, width, size, limit int, scaleY float32, ink color.RGBA) *image.RGBA {
	return r.LabelDensity(text, width, size, limit, scaleY, ink, 1, 1)
}

// LabelDensity rasterizes the same logical label at a higher pixel density.
// Shaping and wrapping remain identical to Label. The caller owns the image.
func (r *Renderer) LabelDensity(text string, width, size, limit int, scaleY float32, ink color.RGBA, sx, sy float32) *image.RGBA {
	return r.labelDensity(text, width, size, limit, scaleY, ink, sx, sy, false)
}

// CenteredLabelDensity centers each wrapped line within the label's measured width.
// Layout, truncation, pixel density, and ownership match LabelDensity.
func (r *Renderer) CenteredLabelDensity(text string, width, size, limit int, scaleY float32, ink color.RGBA, sx, sy float32) *image.RGBA {
	return r.labelDensity(text, width, size, limit, scaleY, ink, sx, sy, true)
}

func (r *Renderer) labelDensity(text string, width, size, limit int, scaleY float32, ink color.RGBA, sx, sy float32, centered bool) *image.RGBA {
	if sx <= 0 || sy <= 0 || width <= 6 || size <= 0 || limit <= 0 || scaleY <= 0 {
		return nil
	}
	runes := []rune(text)
	if len(runes) > 2048 {
		text = string(runes[:2048])
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	r.fonts.init()
	lines := r.layoutLines(text, width-6, size, min(limit, 3))
	used := 0
	for _, line := range lines {
		advance := 0
		for _, run := range line {
			advance += int(run.Advance)
		}
		used = max(used, (advance+63)/64)
	}
	// Reserve the base face's descender space even on lines with only
	// capitals. Glyph bounds still add room for taller fallback characters.
	face := r.fonts.face("NotoSans-Regular.ttf")
	extents, _ := face.FontHExtents()
	descent := -extents.Descender * float32(size) / float32(face.Upem())
	mask := rasterMaskDensity(lines, min(width, used+6), size, descent, scaleY, centered, sx, sy)
	if mask == nil {
		return nil
	}
	out := image.NewRGBA(mask.Bounds())
	draw.DrawMask(out, out.Bounds(), image.NewUniform(ink), image.Point{}, mask, image.Point{}, draw.Src)
	return out
}
