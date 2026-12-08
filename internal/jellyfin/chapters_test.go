package jellyfin

import (
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChapterMetadataAndThumbnail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), `Token="private"`) {
			t.Error("chapter request did not use the current session")
		}
		switch r.URL.EscapedPath() {
		case "/Items/item%2Fid":
			if q := r.URL.Query(); q.Get("Fields") != "Chapters" || q.Get("userId") != "viewer" {
				t.Errorf("incorrect Jellyfin chapter request: %s", r.URL)
			}
			fmt.Fprint(w, `{"Id":"item/id","Chapters":[{"Name":"An invalid chapter","StartPositionTicks":-1},{"Name":"Opening","StartPositionTicks":0,"ImageTag":"generated"},{"Name":"Next scene","StartPositionTicks":600000000}]}`)
		case "/Items/item%2Fid/Images/Chapter/1":
			if q := r.URL.Query(); q.Get("maxWidth") != "256" || q.Get("maxHeight") != "192" {
				t.Errorf("incorrect Jellyfin chapter image request: %s", r.URL)
			}
			if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 48, 24))); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected Jellyfin request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	client := NewClient(Config{Server: srv.URL}, Session{UserID: "viewer", Token: "private"})
	chapters, err := client.Chapters(t.Context(), "item/id")
	if err != nil || len(chapters) != 2 || chapters[0].Name != "Opening" || chapters[0].Thumbnail != "1" || chapters[1].Thumbnail != "" || chapters[1].StartTicks != 600000000 {
		t.Fatalf("invalid chapters: %+v, %v", chapters, err)
	}
	img, err := client.ChapterThumbnail(t.Context(), "item/id", chapters[0].Thumbnail)
	if err != nil || img.Bounds().Size() != image.Pt(48, 24) {
		t.Fatalf("invalid image: %v, %v", img, err)
	}
}
