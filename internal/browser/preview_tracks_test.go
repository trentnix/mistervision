package browser

import (
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

func previewTrackSession(t *testing.T, streams ...media.MediaStream) (*browserSession, *controllerFixture) {
	t.Helper()
	s := testSession(t)
	f := newControllerFixture(t)
	s.controller = f.c
	s.controller.running = false
	s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{ID: "movie", Type: "Movie", MediaStreams: streams}})
	return s, f
}

var previewTestStreams = []media.MediaStream{
	{Type: "Video", Index: 0},
	{Type: "Audio", Index: 1, DisplayTitle: "Japanese"},
	{Type: "Audio", Index: 2, DisplayTitle: "English"},
	{Type: "Subtitle", Index: 3, DisplayTitle: "English"},
}

func TestPreviewTracksStartPlaybackWithChosenTracks(t *testing.T) {
	s, f := previewTrackSession(t, previewTestStreams...)
	if !s.dispatchKey(control.Down) || !s.previewTracks.visible {
		t.Fatal("Down did not open the preview track picker")
	}
	// Subtitles: Default, Off, English.
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Open)
	// Audio: Default, Japanese, English.
	s.dispatchKey(control.Next)
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Open)
	menu := s.previewTracksPresentation()
	if menu == nil || len(menu.Tabs) != 2 || menu.Tab != 1 || !menu.Rows[2].Active || menu.Rows[0].Active {
		t.Fatalf("bad picker presentation: %+v", menu)
	}
	s.dispatchKey(control.Back)
	if s.previewTracks.visible || s.previewTracksPresentation() != nil {
		t.Fatal("Back did not close the picker")
	}
	s.dispatchKey(control.Open)
	if len(f.calls) != 2 {
		t.Fatal("Open did not start playback")
	}
	if got := f.calls[1].initial; got.Subtitle == nil || *got.Subtitle != 3 || got.Audio == nil || *got.Audio != 2 {
		t.Fatalf("playback did not receive preview choices: %+v", got)
	}
	if s.previewTracks.choice.Audio != nil || s.previewTracks.choice.Subtitle != nil {
		t.Fatal("choice was not consumed by playback")
	}
}

func TestPreviewTracksRequireAlternatives(t *testing.T) {
	s, _ := previewTrackSession(t, media.MediaStream{Type: "Video"}, media.MediaStream{Type: "Audio", Index: 1})
	if s.previewTracksAvailable() {
		t.Fatal("picker offered without subtitle or alternate audio")
	}
	s.dispatchKey(control.Down)
	if s.previewTracks.visible {
		t.Fatal("picker opened without choices")
	}
	s, _ = previewTrackSession(t, previewTestStreams...)
	s.model.Current().Detail.Type = "Audio"
	if s.previewTracksAvailable() {
		t.Fatal("picker offered for music")
	}
}

func TestPreviewTracksIgnoreChoicesForOtherItems(t *testing.T) {
	var p previewTracks
	index := 3
	p.itemID, p.choice.Subtitle = "other", &index
	if got := p.take("movie"); got.Subtitle != nil || p.itemID != "" {
		t.Fatalf("stale choice applied: %+v", got)
	}
	p.itemID, p.choice.Subtitle = "movie", &index
	if got := p.take("movie"); got.Subtitle == nil || *got.Subtitle != 3 {
		t.Fatalf("choice was not returned: %+v", got)
	}
}

func TestPreviewTracksOfferedForHomeVideoFiles(t *testing.T) {
	s, _ := previewTrackSession(t, previewTestStreams...)
	s.model.Current().Detail.Type = "Video"
	if !s.dispatchKey(control.Up) || !s.previewTracks.visible {
		t.Fatal("picker unavailable for a plain video file")
	}
}
