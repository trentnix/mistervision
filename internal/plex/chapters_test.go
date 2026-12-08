package plex

import (
	"fmt"
	"image"
	"image/png"
	"net/http"
	"testing"
)

func TestChapterMetadataAndThumbnail(t *testing.T) {
	const thumbnail = "/library/media/27/chapterImages/1"
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/42":
			if r.URL.Query().Get("includeChapters") != "1" {
				t.Error("chapter metadata was not requested")
			}
			fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":42,"Chapter":[{"tag":"Opening","startTimeOffset":1500,"thumb":%q},{"startTimeOffset":2000,"thumb":"https://example.org/image"},{"tag":"Missing position"}]}]}}`, thumbnail)
		case "/photo/:/transcode":
			if q := r.URL.Query(); q.Get("url") != thumbnail || q.Get("width") != "256" || q.Get("height") != "192" {
				t.Errorf("incorrect Plex image request: %s", r.URL)
			}
			if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 48, 24))); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected Plex request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	chapters, err := c.Chapters(t.Context(), "42")
	if err != nil || len(chapters) != 2 || chapters[0].StartTicks != 15000000 || chapters[0].Thumbnail != thumbnail || chapters[1].Thumbnail != "" {
		t.Fatalf("invalid chapters: %+v, %v", chapters, err)
	}
	img, err := c.ChapterThumbnail(t.Context(), "42", thumbnail)
	if err != nil || img.Bounds().Size() != image.Pt(48, 24) {
		t.Fatalf("invalid image: %v, %v", img, err)
	}
	if _, err := c.ChapterThumbnail(t.Context(), "42", "/library/media/27/chapterImages/../../other"); err == nil {
		t.Fatal("unsafe Plex path was accepted")
	}
}
