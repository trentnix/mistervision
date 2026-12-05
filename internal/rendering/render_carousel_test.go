package rendering

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"mistervision/internal/media"
	"mistervision/internal/ui"
)

func TestCarouselNameLimit(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Anime Movies", "Anime Movies"},
		{"  Science\n Fiction\t & Fantasy  ", "Science Fiction & Fantasy"},
		{"TV\x00 Shows", "TV Shows"},
		{strings.Repeat("界", 64), strings.Repeat("界", 64)},
		{strings.Repeat("界", 10000), strings.Repeat("界", 63) + "…"},
		{"\n\t", ""},
	} {
		got := carouselName(tc.input)
		if got != tc.want {
			t.Fatalf("bounded name = %q, want %q", got, tc.want)
		}
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) > 64 {
			t.Fatal("invalid or unbounded label")
		}
	}
}

func TestCarouselLabelsWrapAndBoundLongNames(t *testing.T) {
	for _, height := range []int{240, 288} {
		p := screenPainter{canvas: ui.New(640, height), cache: &sceneCache{}, width: 640, height: height}
		short := p.centeredHeadingText("Movies", carouselNameWidth, 34, 2, titleColor)
		wrapped := p.centeredHeadingText("Science Fiction & Fantasy", carouselNameWidth, 34, 2, titleColor)
		long := p.centeredHeadingText(carouselName(strings.Repeat("An extremely long library name ", 100)), carouselNameWidth, 34, 2, titleColor)
		if wrapped.Bounds().Dy() <= short.Bounds().Dy() {
			t.Fatal("long title did not wrap")
		}
		if long.Bounds().Dy() > wrapped.Bounds().Dy()+1 {
			t.Fatal("long title exceeded two lines")
		}
		for _, im := range []*ui.RasterImage{short, wrapped, long} {
			if im.Bounds().Dx() > carouselNameWidth {
				t.Fatal("title exceeded slot width")
			}
		}
	}
}

// Wide glyphs must wrap by measured width rather than a character-count estimate.
func TestCarouselWideGlyphPressure(t *testing.T) {
	for _, size := range []struct{ height, rasterW, rasterH int }{{240, 640, 240}, {288, 640, 288}, {240, 960, 720}} {
		p := screenPainter{canvas: ui.NewRaster(640, size.height, size.rasterW, size.rasterH), cache: &sceneCache{}, width: 640, height: size.height}
		label := func(name string) *ui.RasterImage {
			return p.centeredHeadingText(carouselName(name), carouselNameWidth, 34, 2, titleColor)
		}
		wide, narrow := label(strings.Repeat("W", 16)), label(strings.Repeat("i", 16))
		if wide.Bounds().Dy() <= narrow.Bounds().Dy() {
			t.Fatal("wide letters did not wrap independently of character count")
		}
		for _, name := range []string{
			strings.Repeat("W", 12), strings.Repeat("W", 16), strings.Repeat("WM", 10000),
			"Worldwide War Movies and Military Documentaries",
			"世界の映画とテレビ番組と音楽のコレクション",
		} {
			im := label(name)
			if im.Bounds().Dx() > carouselNameWidth || im.Bounds().Dy() > size.height/3 {
				t.Fatalf("%q exceeds carousel title area: %v", carouselName(name), im.Bounds())
			}
			if im.Source.Bounds().Dx() > carouselNameWidth*size.rasterW/640 {
				t.Fatalf("%q exceeds high-density title width: %v", carouselName(name), im.Source.Bounds())
			}
		}
	}
}

func TestCarouselSingleLineTitlesShareBaseline(t *testing.T) {
	for _, size := range []struct {
		height, rasterWidth, rasterHeight int
		wide                              bool
	}{
		{240, 640, 240, false}, {288, 640, 288, false}, {480, 640, 480, false}, {240, 960, 720, true},
	} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			r := NewRendererForRaster(size.rasterWidth, size.rasterHeight)
			if size.wide {
				r.SetDisplayAspect(16.0 / 9)
			}
			s := Scene{Root: true, Content: Content{Page: media.Page{Items: []media.Item{
				{CollectionType: "music"},
				{Name: "Science Fiction & Fantasy"},
			}}}}
			var first, last int
			for i, title := range []string{"Music", "Music (Movies)", "Music Playing"} {
				s.Content.Page.Items[0].Name = title
				f := r.Render(640, size.height, s)
				p := screenPainter{canvas: r.canvas, cache: &r.cache, width: 640, height: size.height}
				label := p.centeredHeadingText(title, carouselNameWidth, 34, 2, titleColor)
				if single := p.centeredHeadingText(title, carouselNameWidth, 34, 1, titleColor); label.Bounds() != single.Bounds() {
					t.Fatalf("%q wraps on the carousel", title)
				}
				x := (f.UIWidth-size.rasterWidth)/2 + (320-label.Bounds().Dx()/2)*size.rasterWidth/640
				top, bottom := f.UIHeight, -1
				// Compare the shared capital M. The following letters and
				// parentheses can extend below its baseline.
				for y := f.UIHeight / 4; y < f.UIHeight*3/4; y++ {
					for xx := x; xx < x+28*size.rasterWidth/640; xx++ {
						pixel := (y*f.UIWidth + xx) * 4
						if f.UI[pixel+2] > 144 && f.UI[pixel+1] > 112 && f.UI[pixel] < 80 {
							top, bottom = min(top, y), max(bottom, y)
						}
					}
				}
				if bottom < top {
					t.Fatalf("missing title %q", title)
				}
				if i == 0 {
					first, last = top, bottom
				} else if top != first || bottom != last {
					t.Errorf("%q moved from rows %d–%d to %d–%d", title, first, last, top, bottom)
				}
			}
		})
	}
}
