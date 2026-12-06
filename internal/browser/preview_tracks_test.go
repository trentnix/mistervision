package browser

import (
	"context"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
)

type previewCatalog struct {
	media.Server
	item media.Item
}

func (c previewCatalog) Identity() media.Identity {
	return media.Identity{Server: "test", User: "viewer"}
}
func (c previewCatalog) PlaybackDetails(context.Context, string) (media.Item, error) {
	return c.item, nil
}

func TestPreviewTracksStayWithOneLocalPreview(t *testing.T) {
	for _, tc := range []struct {
		name    string
		action  control.Action
		labels  control.Labels
		start   control.Action
		discard bool
	}{
		{name: "controller resume", action: control.MusicBrowse, start: control.Open},
		{name: "keyboard restart", action: control.PreviewTracks, labels: control.KeyboardLabels(), start: control.Select},
		{name: "leave and reopen", action: control.MusicBrowse, start: control.Open, discard: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSession(t)
			f := newControllerFixture(t)
			s.controller, f.c.running = f.c, false
			s.controls = tc.labels
			streams := []media.MediaStream{{Type: "Audio", Index: 1, Language: "jpn"}, {Type: "Subtitle", Index: 2, Language: "eng"}}
			item := media.Item{ID: "movie", Name: "Movie", Type: "Movie", MediaSources: []media.MediaSource{{ID: "source", MediaStreams: streams}}}
			item.UserData.PlaybackPositionTicks = 600000000
			s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "items", Collection: "movies"}, Page: media.Page{Items: []media.Item{item}}},
				View{Detail: &item})
			s.selection.key = "detail:" + item.ID

			if got, available := s.previewTrackShortcut(); got != tc.action || !available {
				t.Fatalf("preview shortcut = %q, want %q", got, tc.action)
			}
			// Apply the worker outcome without exercising library artwork I/O.
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s.ctx = ctx
			load := &previewTrackLoad{cancel: func() {}}
			s.preview = previewTrackPicker{model: s.model, generation: s.model.Generation, itemID: item.ID, visible: true, load: load}
			tracks, err := playback.LoadPreviewTracks(ctx, previewCatalog{item: item}, nil, item.ID)
			if err != nil || !(previewTrackResult{load: load, tracks: tracks}).apply(s) {
				t.Fatalf("could not load track choices: %v", err)
			}
			menu := s.preview.presentation()
			if menu == nil || len(menu.Tabs) != 1 || menu.Tabs[0] != "Subtitles" || !menu.Rows[0].Active {
				t.Fatalf("single meaningful tab should start on Off: %+v", menu)
			}
			for _, key := range []control.Action{control.Down, control.Open, control.Back} {
				s.dispatchKey(key)
			}
			if len(f.calls) != 1 {
				t.Fatal("applying a track started playback")
			}
			s.selection.key = ""
			s.loadSelection() // Refreshing artwork or details is not navigation.
			if tc.discard {
				if !s.dispatchKey(control.Back) || !s.dispatchKey(control.Open) {
					t.Fatal("could not reopen the preview")
				}
			}
			s.dispatchKey(tc.start)
			if len(f.calls) != 2 {
				t.Fatalf("local start made %d calls", len(f.calls))
			}
			r := f.calls[1].request
			if tc.discard {
				if r.InitialTracks != nil {
					t.Fatal("leaving the preview retained track changes")
				}
			} else if r.InitialTracks == nil || r.InitialTracks.SourceID != "source" ||
				r.InitialTracks.Subtitle == nil || *r.InitialTracks.Subtitle != streams[1] || r.InitialTracks.Audio != nil {
				t.Fatalf("wrong launch choices: %+v", r.InitialTracks)
			}
			if tc.start == control.Select && (r.StartTicks == nil || *r.StartTicks != 0) {
				t.Fatal("Restart no longer starts from zero")
			}
		})
	}
}

func TestOpeningPreviewTracksDoesNotStartPlayback(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	item := media.Item{ID: "movie", Type: "Movie", MediaStreams: []media.MediaStream{
		{Type: "Audio", Index: 1, Language: "eng"}, {Type: "Audio", Index: 2, Language: "jpn"},
	}}
	s.client = previewCatalog{item: item}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	if !s.dispatchKey(control.MusicBrowse) || !s.preview.visible || s.controller.running {
		t.Fatal("Y did not open the preview picker")
	}
	select {
	case result := <-s.events:
		if !result.apply(s) {
			t.Fatal("track lookup was ignored")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("track lookup did not return")
	}
	menu := s.preview.presentation()
	if len(menu.Tabs) != 1 || menu.Tabs[0] != "Audio" || menu.Rows[0].Label != "Server default" {
		t.Fatalf("incorrect audio-only picker: %+v", menu)
	}
}

func TestPreviewTrackResultDiscardsOldViewOfSameTitle(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	item := media.Item{ID: "movie", Type: "Movie", MediaStreams: []media.MediaStream{
		{Type: "Audio", Index: 1}, {Type: "Subtitle", Index: 2},
	}}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	canceled := false
	load := &previewTrackLoad{cancel: func() { canceled = true }}
	s.preview = previewTrackPicker{model: s.model, generation: s.model.Generation, itemID: item.ID, visible: true, load: load}
	s.model.ReturnToParent()
	s.model.push(View{Detail: &item})
	result := previewTrackResult{load: load, tracks: playback.VideoTrackMetadata(item)}
	if result.apply(s) || s.preview.visible || len(s.preview.tabs) != 0 {
		t.Fatal("a late lookup populated a newly opened preview")
	}
	if !canceled {
		t.Fatal("the old preview did not cancel its lookup")
	}
}
