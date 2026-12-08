package plex

import (
	"image"
	"image/jpeg"
	"net/http"
	"testing"
)

func TestSeekPreviewRequestsOneFrameFromPlayingPart(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/parts/872/indexes/sd/62300" {
			t.Errorf("thumbnail path %s", r.URL.Path)
		}
		if err := jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 240, 135)), nil); err != nil {
			t.Error(err)
		}
	})
	preview, err := client.OpenSeekPreview(t.Context(), "42", "1:872")
	if err != nil || preview == nil {
		t.Fatalf("open preview: %v", err)
	}
	frame, err := preview.Thumbnail(t.Context(), 623000000)
	if err != nil || frame.Bounds().Size() != image.Pt(120, 67) {
		t.Fatalf("thumbnail: %v, %v", frame, err)
	}
}
