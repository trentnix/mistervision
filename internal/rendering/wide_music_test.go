package rendering

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/musicviz"
	"mistervision/internal/ui"
	"mistervision/internal/videoout"
)

func TestWideMusicEffectsAndGeometry(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	cover := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			cover.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	for _, size := range []struct {
		w, h, full int
		aspect     float64
	}{{480, 360, 640, 16.0 / 9}, {720, 540, 960, 16.0 / 9}, {960, 720, 1280, 16.0 / 9}, {480, 360, 576, 16.0 / 10}} {
		t.Run(fmt.Sprintf("%dx%d", size.full, size.h), func(t *testing.T) {
			r := NewRendererForRaster(size.w, size.h)
			r.SetDisplayAspect(size.aspect)
			s := Scene{Audio: true, Music: library, Artwork: Artwork{Primary: cover}, Content: Content{Detail: &media.Item{Type: "Audio", Name: "Track", Artists: []string{"Artist"}, Album: "Album"}}}
			for index, preset := range library.Config.Backgrounds {
				s.MusicIndex = index
				s.Now = time.Unix(100, 0)
				s.MusicFrame = musicviz.Frame{Now: s.Now, Artwork: cover, Levels: [2]float64{.5, .8}}
				f := r.Render(640, 288, s)
				if !f.FullScreen || f.UIWidth != size.full || f.UIHeight != size.h {
					t.Fatalf("%s: wrong frame geometry", preset.Name)
				}
				for range 3 {
					s.Now = s.Now.Add(50 * time.Millisecond)
					s.MusicFrame.Now = s.Now
					f = r.Render(640, 288, s)
				}
				if preset.Type == "nebula" {
					for _, x := range []int{0, size.full - 1} {
						at := (size.h/3*size.full + x) * 4
						if bytes.Equal(f.UI[at:at+3], []byte{0, 0, 0}) {
							t.Fatal("animation left a pillarbox")
						}
					}
				}
				if preset.Type == "spinning" {
					normal := NewRendererForRaster(size.w, size.h).Render(640, 288, s)
					want := redArtworkBounds(normal.UI, size.w, size.h).Add(image.Pt((size.full-size.w)/2, 0))
					got := redArtworkBounds(f.UI, size.full, size.h)
					// One logical effect pixel can span several output pixels after
					// the proportional widescreen crop. Bound rounding at that density.
					tolerance := int(math.Ceil(float64(size.h) / 288 * float64(size.full) / float64(size.w)))
					for _, delta := range []int{got.Min.X - want.Min.X, got.Min.Y - want.Min.Y, got.Max.X - want.Max.X, got.Max.Y - want.Max.Y} {
						if delta < -tolerance || delta > tolerance {
							t.Fatalf("rotating artwork moved or stretched: got %v, want %v", got, want)
						}
					}
				}
				if preset.Type == "none" && f.UI[(size.h/3*size.full)*4] != 0 {
					t.Fatal("previous effect survived switching to Off")
				}
			}
			// The effect is calculated at logical size, regardless of HDMI raster size.
			if r.wide.music.Width != 640 || r.wide.music.Height != 288 {
				t.Fatal("effect work grew with output resolution")
			}
			s.MusicIndex = 0
			r.SetDisplayAspect(4.0 / 3)
			f := r.Render(640, 288, s)
			if f.FullScreen || f.UIWidth != size.w || f.UIHeight != size.h {
				t.Fatal("4:3 geometry changed")
			}
		})
	}
}

func redArtworkBounds(pixels []byte, w, h int) image.Rectangle {
	bounds := image.Rectangle{}
	for y := range h {
		for x := range w {
			at := (y*w + x) * 4
			if pixels[at+2] > 200 && pixels[at+1] < 10 && pixels[at] < 10 {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds
}

func TestWideMusicOffPreservesForeground(t *testing.T) {
	library := &musicviz.Library{Config: musicviz.Config{Backgrounds: []musicviz.Preset{{Name: "Off", Type: "none"}}}}
	s := Scene{Audio: true, Music: library, Now: time.Unix(100, 0), Content: Content{Detail: &media.Item{Type: "Audio", Name: "Track", Artists: []string{"Artist"}}}}
	normal := NewRendererForRaster(480, 360).Render(640, 288, s)
	r := NewRendererForRaster(480, 360)
	r.SetDisplayAspect(16.0 / 9)
	wide := r.Render(640, 288, s)
	for y := range 360 {
		if !bytes.Equal(normal.UI[y*480*4:(y+1)*480*4], wide.UI[(y*640+80)*4:(y*640+560)*4]) {
			t.Fatalf("music foreground changed at row %d", y)
		}
	}
}

func TestMusicArtworkBackground(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	backdrop := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for y := 0; y < 9; y++ {
		for x := 0; x < 16; x++ {
			backdrop.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	for _, aspect := range []float64{4.0 / 3, 16.0 / 9} {
		r := NewRendererForRaster(480, 360)
		r.SetDisplayAspect(aspect)
		s := Scene{Audio: true, Music: library, MusicIndex: musicviz.ArtworkBackground, MusicLabel: true, Artwork: Artwork{Backdrop: backdrop}, Content: Content{Detail: &media.Item{Type: "Audio", Name: "Track"}}}
		f := r.Render(640, 288, s)
		for _, x := range []int{0, f.UIWidth - 1} {
			at := (120*f.UIWidth + x) * 4
			if f.UI[at+2] == 0 {
				t.Fatal("missing music artwork at edge")
			}
		}
		quiet := bytes.Clone(f.UI)
		s.MusicFrame.Levels = [2]float64{1, 1}
		for i := range s.MusicFrame.Bands {
			s.MusicFrame.Bands[i] = 1
		}
		if !bytes.Equal(quiet, r.Render(640, 288, s).UI) {
			t.Fatalf("music levels changed the artist background at aspect %g", aspect)
		}
		s.MusicIndex = library.Index("None")
		f = r.Render(640, 288, s)
		framed := redArtworkBounds(f.UI, f.UIWidth, f.UIHeight)
		if framed.Empty() || framed.Min.X == 0 || framed.Max.X == f.UIWidth {
			t.Fatalf("None did not frame the fallback backdrop: %v", framed)
		}
		cover := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for i := 3; i < len(cover.Pix); i += 4 {
			cover.Pix[i] = 255
		}
		s.Artwork.Primary = cover
		f = r.Render(640, 288, s)
		if !redArtworkBounds(f.UI, f.UIWidth, f.UIHeight).Empty() {
			t.Fatal("None drew the backdrop over the available cover")
		}
		s.Artwork.Backdrop = nil
		f = r.Render(640, 288, s)
		if f.UI[(120*f.UIWidth)*4+2] != 0 {
			t.Fatal("stale music artwork")
		}
	}
}

func TestMusicHeaderOnlyAppearsWithBackgroundFeedback(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	backdrop := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for i := range backdrop.Pix {
		backdrop.Pix[i] = 255
	}
	for _, aspect := range []float64{4.0 / 3, 16.0 / 9} {
		r := NewRendererForRaster(480, 360)
		r.SetDisplayAspect(aspect)
		s := Scene{Audio: true, Music: library, MusicIndex: musicviz.ArtworkBackground,
			Artwork: Artwork{Backdrop: backdrop}, Content: Content{Detail: &media.Item{Type: "Audio", Name: "Song"}}}
		frame := r.Render(640, 288, s)
		baseline := bytes.Clone(frame.UI)
		// The top is plain artwork: no header, clock, or dark stripe.
		for y := 0; y < 20; y++ {
			for x := 0; x < frame.UIWidth; x++ {
				at := (y*frame.UIWidth + x) * 4
				if !bytes.Equal(frame.UI[at:at+3], frame.UI[:3]) {
					t.Fatal("persistent music header")
				}
			}
		}
		s.MusicLabel = true
		label := r.Render(640, 288, s)
		if bytes.Equal(label.UI, baseline) {
			t.Fatal("background feedback not visible")
		}
		s.MusicLabel = false
		after := r.Render(640, 288, s)
		if !bytes.Equal(after.UI, baseline) {
			t.Fatal("background strip did not disappear")
		}
	}
}

func TestMusicBackdropLabel(t *testing.T) {
	for _, tc := range []struct {
		artists     []string
		album, want string
	}{
		{[]string{"Boards of Canada"}, "Music Has the Right to Children", "Boards of Canada"},
		{[]string{"First", "Second"}, "Album", "First, Second"},
		{nil, "Album", "Album"}, {nil, "", "Background"},
	} {
		if got := musicBackdropLabel(tc.artists, tc.album); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestMusicInfoFitsBothCRTLayouts(t *testing.T) {
	for _, height := range []int{240, 288} {
		p := screenPainter{canvas: ui.New(640, height), cache: &sceneCache{}, width: 640, height: height}
		p.scene.Content.Detail = &media.Item{Name: "Roygbiv", Artists: []string{"Boards of Canada"}, Album: "Music Has the Right to Children", RunTimeTicks: 1800000000}
		lines := p.musicInfo()
		if len(lines) != 3 {
			t.Fatalf("expected separate title, artist, album; got %d", len(lines))
		}
		total := 0
		for _, line := range lines {
			total += line.Bounds().Dy() + musicInfoGap
		}
		if total > height*2/5 {
			t.Fatalf("metadata crowds artwork: %d of %d", total, height)
		}
		want := []string{"Boards of Canada", `"Roygbiv"`, "Music Has the Right to Children"}
		for i, text := range want {
			label := p.headingText(text, 592, 16, 1, 0xffffff)
			if !bytes.Equal(lines[i].Pix, label.Pix) {
				t.Fatalf("metadata order or style differs for %q", text)
			}
		}
		p.scene.Content.Detail.Artists = nil
		p.scene.Content.Detail.Album = ""
		if got := p.musicInfo(); got[0] != nil || got[1] == nil || got[2] != nil {
			t.Fatal("only the title should have a label when artist and album are missing")
		}
	}
}

func TestMusicTitleBaselineAndDecoderDuration(t *testing.T) {
	for _, geometry := range []struct {
		w, h, logical int
		aspect        float64
	}{{640, 240, 240, 4. / 3}, {640, 480, 240, 4. / 3}, {960, 720, 288, 16. / 9}} {
		t.Run(fmt.Sprintf("%dx%d", geometry.w, geometry.h), func(t *testing.T) {
			r := NewRendererForRaster(geometry.w, geometry.h)
			r.SetDisplayAspect(geometry.aspect)
			item := &media.Item{Type: "Audio", Name: "Closer"}
			s := Scene{Audio: true, Content: Content{Detail: item}, Playback: PlaybackPresentation{Active: true, Audio: true, PositionTicks: 300000000}}
			// The opening quote has the same glyph and horizontal location in
			// each label. Its occupied rows must also remain the same.
			quoteRows := func(f videoout.Frame) []int {
				var rows []int
				left := (f.UIWidth-geometry.w)/2 + 27*geometry.w/640
				right := left + max(2, 3*geometry.w/640)
				for y := range f.UIHeight {
					for x := left; x < right; x++ {
						at := (y*f.UIWidth + x) * 4
						if f.UI[at] > 150 && f.UI[at+1] > 150 && f.UI[at+2] > 150 {
							rows = append(rows, y)
							break
						}
					}
				}
				return rows
			}
			before := r.Render(640, geometry.logical, s)
			values := quoteRows(before)
			if len(values) == 0 {
				t.Fatal("title quote not visible")
			}
			baseline := bytes.Clone(before.UI)
			s.Playback.DurationTicks = 600000000
			item.Name = "The Warning"
			after := r.Render(640, geometry.logical, s)
			if got := quoteRows(after); !slices.Equal(got, values) {
				t.Fatalf("title quote moved: %v to %v", values, got)
			}
			// Only an effective duration can color the bottom progress bar.
			x := (after.UIWidth-geometry.w)/2 + geometry.w/4
			filled := false
			for y := after.UIHeight * 4 / 5; y < after.UIHeight; y++ {
				at := (y*after.UIWidth + x) * 4
				if bytes.Equal(baseline[at:at+3], []byte{0x30, 0x30, 0x30}) && !bytes.Equal(after.UI[at:at+3], baseline[at:at+3]) {
					filled = true
				}
			}
			if !filled {
				t.Fatal("decoder duration did not fill the progress bar")
			}
		})
	}
}

// Verify the composed frames because widescreen crops the visual separately from the caption.
func TestMusicEQClearsCaptionAndUsesAvailableHeight(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		w, h, logical int
		aspect        float64
	}{{640, 240, 240, 4. / 3}, {640, 480, 240, 4. / 3}, {960, 720, 288, 16. / 9}} {
		for _, controls := range []bool{false, true} {
			r := NewRendererForRaster(tc.w, tc.h)
			r.SetDisplayAspect(tc.aspect)
			s := Scene{Audio: true, Music: library, MusicIndex: library.Index("EQ Bars"), Content: Content{Detail: &media.Item{Type: "Audio", Name: "Track", Artists: []string{"Artist"}, Album: "Album"}}, Playback: PlaybackPresentation{Active: true, Audio: true, ControlsVisible: controls}}
			s.MusicFrame.Bands[10] = .65
			f := r.Render(640, tc.logical, s)
			// The center band must keep its complete shape when the temporary
			// background label appears or expires. The label sits at the left.
			column := func(pixels []byte) []byte {
				var center []byte
				for y := range f.UIHeight {
					at := (y*f.UIWidth + f.UIWidth/2) * 4
					center = append(center, pixels[at:at+3]...)
				}
				return center
			}
			unlabeled := column(f.UI)
			s.MusicLabel = true
			labeled := r.Render(640, tc.logical, s)
			if !bytes.Equal(unlabeled, column(labeled.UI)) {
				t.Fatalf("%dx%d controls=%t: label changed EQ column", f.UIWidth, f.UIHeight, controls)
			}
			s.MusicLabel = false
			f = r.Render(640, tc.logical, s)
			bottom, peak, caption := -1, f.UIHeight, f.UIHeight
			for y := range f.UIHeight {
				for x := range f.UIWidth {
					i := (y*f.UIWidth + x) * 4
					rgb := uint32(f.UI[i+2])<<16 | uint32(f.UI[i+1])<<8 | uint32(f.UI[i])
					switch rgb {
					case 0x357246:
						bottom = max(bottom, y)
					case 0xf35540:
						peak = min(peak, y)
					case 0xffffff:
						caption = min(caption, y)
					}
				}
			}
			if bottom < f.UIHeight*2/5 || bottom >= caption || caption == f.UIHeight || bottom-peak < f.UIHeight/3 {
				t.Fatalf("%dx%d controls=%t: peak=%d baseline=%d caption=%d", f.UIWidth, f.UIHeight, controls, peak, bottom, caption)
			}
		}
	}
}

func TestMusicControlsOverlayPreservesVisualization(t *testing.T) {
	library := &musicviz.Library{Config: musicviz.Defaults()}
	cover := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := range cover.Pix {
		cover.Pix[i] = 255
	}
	for _, size := range []struct {
		w, h, logical int
		aspect        float64
	}{
		{640, 240, 240, 4.0 / 3}, {640, 480, 240, 4.0 / 3}, {960, 720, 288, 16.0 / 9},
	} {
		for _, preset := range []string{"EQ Bars", "None"} {
			t.Run(fmt.Sprintf("%dx%d/%s", size.w, size.h, preset), func(t *testing.T) {
				r := NewRendererForRaster(size.w, size.h)
				r.SetDisplayAspect(size.aspect)
				s := Scene{Audio: true, Music: library, MusicIndex: library.Index(preset),
					Controls: control.KeyboardLabels(), OptionsAvailable: true,
					Playback: PlaybackPresentation{PositionTicks: 900000000, DurationTicks: 1500000000},
					Content:  Content{Detail: &media.Item{Type: "Audio", Name: "Track", Album: "Album", Artists: []string{"Artist"}}},
					Artwork:  Artwork{Primary: cover}}
				s.MusicFrame.Bands[10] = 0.5
				frame := r.Render(640, size.logical, s)
				base := bytes.Clone(frame.UI)
				s.Playback.ControlsVisible = true
				overlay := r.Render(640, size.logical, s)
				// The upper two thirds include the artwork and the active EQ column.
				cut := frame.UIHeight * 2 / 3 * frame.UIWidth * 4
				if !bytes.Equal(base[:cut], overlay.UI[:cut]) {
					t.Fatal("controls moved or resized the visualization")
				}
				if bytes.Equal(base[cut:], overlay.UI[cut:]) {
					t.Fatal("controls did not appear")
				}
				s.Playback.ControlsVisible = false
				if !bytes.Equal(base, r.Render(640, size.logical, s).UI) {
					t.Fatal("dismissing controls did not restore the original frame")
				}
				s.HideMusicTrackInfo = true
				hidden := r.Render(640, size.logical, s).UI
				if bytes.Equal(base, hidden) {
					t.Fatal("track info stayed visible")
				}
				if !bytes.Equal(base[:cut], hidden[:cut]) {
					t.Fatal("hiding track info changed the visualization")
				}
				// The area below the cover or EQ should have no track text,
				// timer, or progress bar.
				for i := cut; i < len(hidden); i += 4 {
					if hidden[i] != 0 || hidden[i+1] != 0 || hidden[i+2] != 0 {
						t.Fatalf("track info still visible at row %d", i/(frame.UIWidth*4))
					}
				}
				s.HideMusicTrackInfo = false
				if !bytes.Equal(base, r.Render(640, size.logical, s).UI) {
					t.Fatal("showing track info did not restore the original frame")
				}
			})
		}
	}
}
