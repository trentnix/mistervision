package rendering

import (
	"fmt"
	"testing"

	"mistervision/internal/ui"
)

func TestMusicJumpLettersShareBaseline(t *testing.T) {
	for _, size := range []struct{ height, rasterWidth, rasterHeight int }{
		{240, 640, 240},
		{480, 640, 480},
		{288, 960, 720},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.rasterWidth, size.rasterHeight), func(t *testing.T) {
			var topO, bottomO int
			for _, letter := range []string{"O", "Q"} {
				c := ui.NewRaster(640, size.height, size.rasterWidth, size.rasterHeight)
				p := screenPainter{canvas: c, cache: &sceneCache{}, width: 640, height: size.height}
				p.musicJump(letter)
				top, bottom := size.rasterHeight, -1
				for y := range size.rasterHeight {
					for x := range size.rasterWidth {
						at := (y*size.rasterWidth + x) * 4
						if c.Pixels[at+2] > 144 && c.Pixels[at+1] > 112 && c.Pixels[at] < 80 {
							top, bottom = min(top, y), max(bottom, y)
						}
					}
				}
				if bottom < top {
					t.Fatalf("%s did not render", letter)
				}
				if letter == "O" {
					topO, bottomO = top, bottom
				} else if top != topO || bottom <= bottomO {
					t.Fatalf("Q spans %d–%d, O spans %d–%d. Expected matching tops and a descending Q tail", top, bottom, topO, bottomO)
				}
			}
		})
	}
}
