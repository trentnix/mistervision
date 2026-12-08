package rendering

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"mistervision/internal/caption"
	"mistervision/internal/ui"
)

func TestSeekThumbnailKeepsImageOpaque(t *testing.T) {
	now := time.Now()
	frame := image.NewRGBA(image.Rect(0, 0, 160, 90))
	draw.Draw(frame, frame.Bounds(), image.NewUniform(color.RGBA{R: 231, G: 32, B: 15, A: 255}), image.Point{}, draw.Src)
	for _, h := range []int{240, 360, 480} {
		c := ui.NewOverlay(640, h)
		view := PlaybackPresentation{ShowDestination: true, HasDestination: true, DestinationTicks: 900000000, SeekThumbnail: frame}
		raster := renderVideoOverlayOn(c, view, now, nil, &caption.Renderer{}, 0)
		check := func() {
			for i := 0; i < len(raster); i += 4 {
				if raster[i] == 15 && raster[i+1] == 32 && raster[i+2] == 231 {
					if raster[i+3] != 255 {
						t.Fatalf("thumbnail alpha = %d at %d", raster[i+3], h)
					}
					return
				}
			}
			t.Fatalf("thumbnail missing at %d", h)
		}
		check()
		clear(c.Pixels)
		withThumbnail := bytes.Clone(renderVideoOverlayOn(c, view, now, nil, &caption.Renderer{}, 0))
		view.SeekThumbnail = nil
		clear(c.Pixels)
		withoutThumbnail := renderVideoOverlayOn(c, view, now, nil, &caption.Renderer{}, 0)
		textStart := h / 2 * 640 * 4
		if !bytes.Equal(withThumbnail[textStart:], withoutThumbnail[textStart:]) {
			t.Fatalf("thumbnail shifted the status or destination at height %d", h)
		}
		clear(c.Pixels)
		view.SeekThumbnail = frame
		view.WaitLabel = "Loading..."
		renderVideoOverlayOn(c, view, now, nil, &caption.Renderer{}, 0)
		check()
		clear(c.Pixels)
		view.ControlsVisible = true
		renderVideoOverlayOn(c, view, now, nil, &caption.Renderer{}, 0)
		check()
	}
}

func TestSeekCardShowsFullStatusAndTime(t *testing.T) {
	for _, size := range []image.Point{{640, 240}, {640, 288}, {640, 480}, {512, 208}} {
		for _, label := range []string{"Seeking...", "Loading..."} {
			w, h := size.X, size.Y
			top := h/2 - 13
			c := ui.NewOverlay(w, h)
			face := (&sceneCache{}).typeface(w, h).(*browsingTypeface)
			face.bodyHeight, face.bold = 9, true
			c.Typeface = face
			const ticks = 108430000000
			drawSeekCard(c, PlaybackPresentation{WaitLabel: label, DestinationTicks: ticks}, time.Unix(100, 0), top)
			row := c.Pixels[(top+20)*w*4 : (top+21)*w*4]
			left, right := 0, w
			for left < w && row[left*4+3] == 0 {
				left++
			}
			for right > left && row[(right-1)*4+3] == 0 {
				right--
			}
			if right-left < 28 {
				t.Fatalf("%s at %v: missing seek card", label, size)
			}

			want := ui.NewOverlay(w, h)
			want.Typeface = face
			drawRoundedOverlay(want, left, top, right-left, 34)
			want.Text(left+14, top+11, label, dimColor, w)
			clock := *face
			clock.bodyHeight = 13
			want.Typeface = &clock
			position := runtime(ticks)
			want.Text(right-14-want.MeasureText(position, 1), top+8, position, 0xffffff, w)
			start, end := (top+4)*w*4, (top+24)*w*4
			if !bytes.Equal(c.Pixels[start:end], want.Pixels[start:end]) {
				t.Errorf("%s at %v: the status or destination was clipped", label, size)
			}
		}
	}
}
