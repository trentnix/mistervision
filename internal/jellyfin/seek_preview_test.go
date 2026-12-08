package jellyfin

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSeekPreviewChoosesSourceAndReusesSheet(t *testing.T) {
	var requests atomic.Int32
	var misses atomic.Int32
	sheet := image.NewRGBA(image.Rect(0, 0, 80, 24))
	draw.Draw(sheet, image.Rect(0, 0, 40, 24), image.NewUniform(color.RGBA{R: 220, A: 255}), image.Point{}, draw.Src)
	draw.Draw(sheet, image.Rect(40, 0, 80, 24), image.NewUniform(color.RGBA{G: 220, A: 255}), image.Point{}, draw.Src)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Items/video":
			if r.URL.Query().Get("Fields") != "Trickplay" || r.URL.Query().Get("userId") != "viewer" {
				t.Error("expected active viewer's trickplay metadata")
			}
			fmt.Fprint(w, `{"Id":"video","Trickplay":{"sourcea":{"40":{"Width":40,"Height":24,"TileWidth":2,"TileHeight":1,"ThumbnailCount":5,"Interval":1000}},"source-b":{"20":{"Width":20,"Height":12,"TileWidth":2,"TileHeight":1,"ThumbnailCount":3,"Interval":1000}}}}`)
		case "/Videos/video/Trickplay/40/1.jpg":
			misses.Add(1)
			w.WriteHeader(http.StatusNotFound)
		case "/Videos/video/Trickplay/40/0.jpg", "/Videos/video/Trickplay/40/2.jpg":
			if r.URL.Query().Get("mediaSourceId") != "source-a" {
				t.Error("expected active file's trickplay sheet")
			}
			requests.Add(1)
			if err := jpeg.Encode(w, sheet, nil); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := NewClient(Config{Server: server.URL}, Session{UserID: "viewer"})
	preview, err := client.OpenSeekPreview(t.Context(), "video", "source-a")
	if err != nil || preview == nil {
		t.Fatalf("open preview: %v", err)
	}
	for i, ticks := range []int64{0, 13000000, 21000000, 31000000, 99000000} {
		frame, err := preview.Thumbnail(t.Context(), ticks)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 || i == 3 {
			if frame != nil {
				t.Fatalf("missing sheet returned a frame for %d", ticks)
			}
			continue
		}
		if frame == nil {
			t.Fatalf("missing frame for %d", ticks)
		}
		pixel := frame.RGBAAt(20, 12)
		if (pixel.G > pixel.R) != (i == 1) {
			t.Errorf("frame %d: wrong color %v", i, pixel)
		}
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("requested %d sheets, want 2", n)
	}
	if n := misses.Load(); n != 1 {
		t.Errorf("requested missing sheet %d times, want 1", n)
	}
	preview, err = client.OpenSeekPreview(t.Context(), "video", "unknown")
	if err != nil || preview != nil {
		t.Errorf("a different file should have no preview: %v, %v", preview, err)
	}
}
