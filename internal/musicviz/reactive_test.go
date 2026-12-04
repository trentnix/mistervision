package musicviz

import (
	"bytes"
	"math"
	"mistervision/internal/ui"
	"testing"
)

func TestEqualizerFollowsSamples(t *testing.T) {
	render := func(f Frame) []byte {
		c := ui.New(640, 240)
		library := &Library{Config: Config{Backgrounds: []Preset{{Type: "eq-bars", Speed: 1}}}}
		var r Renderer
		r.Draw(c, library, 0, f)
		return c.Pixels
	}
	quiet := Frame{}
	loud := quiet
	loud.Bands = [21]float64{.6, .15, .3}
	loud.Levels = [2]float64{.4, .4}
	silentPixels := render(quiet)
	if bytes.Equal(render(loud), silentPixels) {
		t.Fatal("effect ignored decoded audio")
	}
	loud.Paused = true
	if !bytes.Equal(render(loud), silentPixels) {
		t.Fatal("paused frame kept audio energy")
	}

	bass, treble := quiet, quiet
	bass.Bands[0] = .5
	treble.Bands[len(treble.Bands)-1] = .5
	if bytes.Equal(render(bass), render(treble)) {
		t.Fatal("independent light banks collapsed")
	}
}

// Count separated bars on the baseline, then check that a quiet tone lights
// additional segments only in its own column.
func TestEqualizerSilenceAndQuietBand(t *testing.T) {
	for _, width := range []int{640, 854} {
		c := ui.New(width, 240)
		var frame Frame
		eq := equalizer{}
		eq.Draw(c, frame, 0)
		quiet := append([]byte(nil), c.Pixels...)
		lit := func(x, y int) bool {
			p := c.Pixels[(y*width+x)*4:]
			return p[0] != 0 || p[1] != 0 || p[2] != 0
		}
		y := c.Height*7/10 - 1
		runs := 0
		active := false
		for x := 0; x < width; x++ {
			on := lit(x, y)
			if on && !active {
				runs++
			}
			active = on
		}
		if runs != 21 {
			t.Fatalf("width %d: silence showed %d bars", width, runs)
		}
		if lit(width/2, y-1) {
			t.Fatal("silence should leave just a one-pixel reference line")
		}
		for _, tc := range []struct {
			db       float64
			segments int
		}{{-60, 1}, {-36, 4}, {-24, 10}, {-12, 19}, {-6, 24}, {0, 24}} {
			clear(c.Pixels)
			frame.Bands[10] = math.Pow(10, tc.db/20)
			eq.Draw(c, frame, 0)
			count := 0
			for row := 1; row <= y; row++ {
				if lit(width/2, row) && !lit(width/2, row-1) {
					count++
				}
				if row < y && lit(width/2+width/28, row) {
					t.Fatal("quiet neighboring band rose above baseline")
				}
			}
			if tc.segments > 1 {
				// At this height the segment pitch is six pixels. Keep three
				// empty rows between the one-pixel baseline and the lit stack.
				gap := 0
				for row := y - 1; row >= 0 && !lit(width/2, row); row-- {
					gap++
				}
				if gap != 3 {
					t.Fatalf("width %d, %g dBFS: baseline gap = %d pixels, want 3", width, tc.db, gap)
				}
			}
			if count != tc.segments {
				t.Fatalf("width %d, %g dBFS: got %d segments, want %d", width, tc.db, count, tc.segments)
			}
		}
		clear(c.Pixels)
		eq.Draw(c, Frame{}, 0)
		if !bytes.Equal(c.Pixels, quiet) {
			t.Fatal("quiet band did not return to baseline")
		}
	}
}
