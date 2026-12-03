package rendering

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/ui"
)

// A long marquee and scrolling rows must both stay inside the same viewport.
func TestSafeMarginLongList(t *testing.T) {
	const w, h = 640, 240
	margins := ui.Insets{Left: 24, Right: 12, Top: 6, Bottom: 8}
	bounds := margins.Bounds(w, h)
	r := NewRenderer()
	r.SafeMargin = margins
	s := Scene{ListMode: true, Now: time.Unix(100, 0)}
	s.Content.Title = strings.Repeat("Wide library name ", 9)
	for range 14 {
		s.Content.Page.Items = append(s.Content.Page.Items, media.Item{Name: "Scrolling list item"})
	}
	s.Background = image.NewUniform(color.RGBA{R: 80, G: 120, B: 50, A: 255})
	for _, scroll := range []int{0, 2, 4} {
		s.Now = s.Now.Add(time.Second)
		s.Content.Scroll, s.Content.Selected = scroll, scroll+1
		frame := r.Render(w, h, s)
		if frame.UIWidth != w || frame.UIHeight != h || len(frame.UI) != w*h*4 {
			t.Fatal("changed output geometry")
		}
		bg := frame.UI[:4]
		if bytes.Equal(bg, []byte{0, 0, 0, 0}) {
			t.Fatal("missing full-frame background")
		}
		titleLeft := w
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				pixel := frame.UI[(y*w+x)*4:][:4]
				if !image.Pt(x, y).In(bounds) && !bytes.Equal(pixel, bg) {
					t.Fatalf("foreground outside safe area at %d,%d", x, y)
				}
				if y < 48 && pixel[2] > 150 && pixel[1] > 100 && pixel[0] < 100 {
					titleLeft = min(titleLeft, x)
				}
			}
		}
		if titleLeft < 48 || titleLeft > 55 {
			t.Errorf("scroll %d: leftmost title ink at %d", scroll, titleLeft)
		}
	}
}

func TestSafeMarginVideo(t *testing.T) {
	r := NewRenderer()
	r.SafeMargin = ui.Insets{Left: 48, Right: 24, Top: 16, Bottom: 12}
	for _, height := range []int{240, 288} {
		bounds := r.SafeMargin.Bounds(640, height)
		scene := Scene{Video: true, Content: Content{Detail: &media.Item{Type: "Movie"}}, Playback: PlaybackPresentation{ControlsVisible: true, Subtitle: "Example caption"}}
		frame := r.Render(640, height, scene)
		if !frame.Video || frame.FullScreen || len(frame.Overlay) != 640*height*4 {
			t.Fatal("video geometry changed")
		}
		opaque := 0
		for i := 3; i < len(frame.Overlay); i += 4 {
			if frame.Overlay[i] != 0 {
				opaque++
				if !image.Pt(i/4%640, i/4/640).In(bounds) {
					t.Fatal("controls outside safe area")
				}
			}
		}
		if opaque == 0 {
			t.Fatal("controls disappeared")
		}
		scene.Playback = PlaybackPresentation{}
		frame = r.Render(640, height, scene)
		for _, v := range frame.Overlay {
			if v != 0 {
				t.Fatal("hidden controls left pixels over video")
			}
		}
	}
}

func TestSafeMarginPreservesPhotograph(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			im.SetRGBA(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 5), A: 255})
		}
	}
	s := Scene{Content: Content{Detail: &media.Item{Type: "Photo"}}, Artwork: Artwork{Photo: im}}
	r := NewRenderer()
	want := bytes.Clone(r.Render(640, 240, s).UI)
	r.SafeMargin = ui.Insets{Left: 24, Right: 8, Top: 6, Bottom: 12}
	if got := r.Render(640, 240, s).UI; !bytes.Equal(want, got) {
		t.Fatal("moving photo controls changed photo pixels")
	}
}

// The full-width background must still reach both edges of a dense HDMI frame.
func TestSafeMarginWideBackground(t *testing.T) {
	r := NewRendererForRaster(480, 360)
	r.SetDisplayAspect(16.0 / 9)
	r.SafeMargin = ui.Insets{Left: 24, Top: 8}
	scene, art := benchmarkScene()
	scene.Background = art.Backdrop
	for _, list := range []bool{false, true} {
		scene.ListMode = list
		frame := r.Render(640, 288, scene)
		if !frame.FullScreen || frame.UIWidth != 640 || frame.UIHeight != 360 {
			t.Fatal("changed full-width raster")
		}
		for _, x := range []int{0, 639} {
			i := (180*640 + x) * 4
			if frame.UI[i] == 0 {
				t.Fatal("widescreen background lost its edge")
			}
		}
	}
}
