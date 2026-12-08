package rendering

import (
	"image"

	"mistervision/internal/caption"
	"mistervision/internal/musicviz"
	"mistervision/internal/ui"
	"mistervision/internal/videoout"
)

// RasterRenderer draws shared UI and video overlays in memory. The zero value is
// ready to use. Calls must be serial, and source artwork must remain immutable.
// Returned pixels are borrowed until the next Render call.
type RasterRenderer struct {
	// SafeMargin insets the foreground in logical pixels. Set it before rendering.
	SafeMargin ui.Insets
	// SubtitleVerticalOffset moves client-drawn captions down by logical pixels.
	SubtitleVerticalOffset    int
	inset                     *wideBackdrop
	fullOverlay               *ui.Canvas
	rasterWidth, rasterHeight int
	wide                      *wideBackdrop
	music                     musicviz.Renderer
	captions                  caption.Renderer
	canvas                    *ui.Canvas
	cache                     sceneCache
	overlay                   *ui.Canvas
	animation                 animationState
}

// NewRenderer constructs the shared software renderer used by all destinations.
func NewRenderer() *RasterRenderer { return &RasterRenderer{} }

// Render draws one scene at positive logical dimensions. It reuses frame storage,
// advances animation from Scene.Now, and invalidates visual caches on size changes.
// The caller must present or copy both pixel slices before calling Render again.
func (r *RasterRenderer) Render(w, h int, s Scene) videoout.Frame {
	// Choose artwork before either output layout draws its background. The
	// scene is a copy, so ordinary previews keep their original backdrop.
	if s.PostPlay != nil && s.PostPlay.Next != nil && s.Artwork.Primary != nil {
		s.Artwork.Backdrop = s.Artwork.Primary
	}
	rw, rh := w, h
	if !s.Video && r.rasterWidth > 0 && r.rasterHeight > 0 {
		rw, rh = r.rasterWidth, r.rasterHeight
	}
	bounds := r.SafeMargin.Bounds(w, h)
	viewport := rasterBounds(bounds, w, h, rw, rh)
	r.prepare(bounds.Dx(), bounds.Dy(), viewport.Dx(), viewport.Dy())
	anim := r.animation.advance(s, s.listRows(bounds.Dx(), bounds.Dy()))
	wide := r.wide != nil && !s.Video && (s.About.Visible || s.Setup.Kind != SetupHidden || s.Content.Detail == nil || s.Content.Detail.Type != "Photo")
	var background *wideBackdrop
	if wide {
		background = r.wide
	} else if r.SafeMargin != (ui.Insets{}) {
		if r.inset == nil || r.inset.width != rw || r.inset.height != rh {
			r.inset = &wideBackdrop{width: rw, height: rh}
		}
		background = r.inset
	}
	if background != nil {
		background.draw(r.canvas, s, anim, w, h, rw, viewport, bounds.Min)
	}
	f := videoout.Frame{UIWidth: rw, UIHeight: rh, UI: renderSceneWithMusic(r.canvas, &r.cache, s, anim, &r.music, background), Video: s.Video}
	if s.Video {
		r.overlay.Typeface = r.canvas.Typeface
		clear(r.overlay.Pixels)
		f.Overlay = renderVideoOverlayOn(r.overlay, s.Playback, s.Now, s.Controls, &r.captions, r.SubtitleVerticalOffset)
		if s.ExitConfirm {
			p := screenPainter{canvas: r.overlay, cache: &r.cache, scene: s, width: bounds.Dx(), height: bounds.Dy()}
			p.exitConfirmation()
		} else {
			drawMessage(r.overlay, s.Message, s.Now)
		}
		if r.SafeMargin != (ui.Insets{}) {
			if r.fullOverlay == nil || r.fullOverlay.Width != w || r.fullOverlay.Height != h {
				r.fullOverlay = ui.NewOverlay(w, h)
			}
			clear(r.fullOverlay.Pixels)
			placeRows(r.fullOverlay.Pixels, w, f.Overlay, bounds.Dx(), bounds.Dy(), bounds.Min)
			f.Overlay = r.fullOverlay.Pixels
		}
	}
	if !s.ExitConfirm {
		drawMessage(r.canvas, s.Message, s.Now)
	}
	if background != nil {
		f.UI = background.compose(r.canvas)
		f.UIWidth, f.UIHeight = background.width, background.height
		f.FullScreen = wide
	}
	return f
}

var _ Renderer = (*RasterRenderer)(nil)

// prepare owns geometry invalidation for both frame buffers and artwork caches.
func (r *RasterRenderer) prepare(w, h, rw, rh int) {
	oldW, oldH := 0, 0
	if r.canvas != nil {
		oldW, oldH = r.canvas.RasterSize()
	}
	if r.canvas == nil || r.canvas.Width != w || r.canvas.Height != h || oldW != rw || oldH != rh {
		r.canvas = ui.NewRaster(w, h, rw, rh)
		r.overlay = ui.NewOverlay(w, h)
		r.cache = sceneCache{}
	} else {
		clear(r.canvas.Pixels)
	}
}

// NewRendererForRaster preserves logical layout while drawing browsing text and
// artwork at the destination's raster size. Video overlays remain logical.
func NewRendererForRaster(width, height int) *RasterRenderer {
	return &RasterRenderer{rasterWidth: width, rasterHeight: height}
}

// rasterBounds maps logical edges to raster pixels, retaining at least one pixel per axis.
func rasterBounds(b image.Rectangle, w, h, rw, rh int) image.Rectangle {
	scale := func(v, pixels, logical int) int { return (v*pixels + logical/2) / logical }
	x, y := min(rw-1, scale(b.Min.X, rw, w)), min(rh-1, scale(b.Min.Y, rh, h))
	return image.Rect(x, y, max(x+1, scale(b.Max.X, rw, w)), max(y+1, scale(b.Max.Y, rh, h)))
}
