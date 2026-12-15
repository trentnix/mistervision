package browser

import (
	"context"
	"image"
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

func (c previewCatalog) ImageKind(context.Context, media.Item, string) (image.Image, error) {
	return nil, nil
}

func TestPreviewTracksStayWithOneLocalPreview(t *testing.T) {
	for _, tc := range []struct {
		name    string
		action  control.Action
		labels  control.Labels
		start   control.Action
		discard bool
	}{
		{name: "controller resume", action: control.Options, start: control.Open},
		{name: "keyboard restart", action: control.PreviewTracks, labels: control.KeyboardLabels(), start: control.Select},
		{name: "leave and reopen", action: control.Options, start: control.Open, discard: true},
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

			if got := s.previewTrackShortcut(); got != tc.action {
				t.Fatalf("preview shortcut = %q, want %q", got, tc.action)
			}
			tracks, _, err := playback.ResolvePreviewOptions(previewCatalog{item: item}, playback.Config{}, item)
			if err != nil {
				t.Fatalf("could not resolve track choices: %v", err)
			}
			s.previewTracks().setTracks(tracks)
			s.openPreviewTracks()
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
			if got := s.previewTracks().summary; got.Audio != "" || got.Subtitles != "English subtitles" {
				t.Fatalf("wrong pending summary: %+v", got)
			}
			s.selection.key = ""
			s.loadSelection() // Refreshing artwork or details is not navigation.
			if tc.discard {
				if !s.dispatchKey(control.Back) || !s.dispatchKey(control.Open) {
					t.Fatal("could not reopen the preview")
				}
				if got := s.previewTracks().summary; got.Audio != "" || got.Subtitles != "" {
					t.Fatalf("reopened preview retained its pending summary: %+v", got)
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

func TestPreviewSummaryLoadsWithTheItemBeforeOpeningTracks(t *testing.T) {
	s := testSession(t)
	s.ctx = t.Context()
	s.controller.running = false
	item := media.Item{ID: "movie", Type: "Movie", MediaStreams: []media.MediaStream{
		{Type: "Audio", Index: 1, Language: "eng"}, {Type: "Audio", Index: 2, Language: "jpn"},
	}}
	client := previewCatalog{item: item}
	s.client = client
	s.selection.loader = newSelectionLoader(client, 640, 240, selectionCaches{})
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	s.loadSelection()
	t.Cleanup(func() { s.selection.cancel() })
	select {
	case result := <-s.events:
		if !result.apply(s) {
			t.Fatal("preview details were ignored")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("preview details did not return")
	}
	p := s.previewTracks()
	if p.visible || p.summary.Audio != "" || p.summary.Subtitles != "" {
		t.Fatalf("unedited preview showed default choices: %+v", p.summary)
	}
	if !s.dispatchKey(control.Options) || !p.visible || s.controller.running {
		t.Fatal("X did not open the preview picker without starting playback")
	}
	menu := p.presentation()
	if len(menu.Tabs) != 1 || menu.Tabs[0] != "Audio" || menu.Rows[0].Label != "Server default" {
		t.Fatalf("incorrect audio-only picker: %+v", menu)
	}
}

func TestPreviewTrackResultDiscardsOldViewOfSameTitle(t *testing.T) {
	s := testSession(t)
	item := media.Item{ID: "movie", Type: "Movie", MediaStreams: []media.MediaStream{
		{Type: "Audio", Index: 1}, {Type: "Subtitle", Index: 2},
	}}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	p := s.previewTracks()
	tracks := playback.VideoTrackMetadata(item)
	tracks.Selection.AudioIndex = 1
	p.setTracks(tracks)
	if p.summary.Audio == "" {
		t.Fatal("preview did not load")
	}
	late := selectionResult{
		generation: s.selection.generation,
		update:     selectionUpdate{kind: selectionDetails, detail: &item},
		tracks:     &p.tracks,
	}
	s.model.ReturnToParent()
	s.model.push(View{Detail: &item})
	s.selection.generation++
	if late.apply(s) || s.previewTracks().summary.Audio != "" {
		t.Fatal("late metadata populated a newly opened preview")
	}
}

func TestPreviewSummaryReflectsEffectiveTrackChoices(t *testing.T) {
	const audioName = "Original theatrical stereo from the restored archival master"
	const subtitleName = "Full dialogue, lyrics, and descriptive sound cues (SDH)"
	saved := media.TrackSelection{AudioIndex: -1, SubtitleIndex: 8}
	p := previewTrackPicker{
		tracks: playback.VideoTracks{TrackOptions: playback.TrackOptions{Selection: saved}, Streams: []media.MediaStream{
			{Type: "Audio", Index: 4, Language: "jpn", Title: audioName},
			{Type: "Subtitle", Index: 8, Language: "eng", Title: subtitleName},
		}},
		choice: saved,
	}
	p.addTab(0, "Subtitles")
	p.addTab(1, "Audio")
	if p.tabs[0].rows[1].Label != subtitleName || p.tabs[1].rows[1].Label != audioName {
		t.Fatal("the picker should retain the long track names")
	}
	p.key(control.Next)
	p.key(control.Down)
	p.key(control.Open)
	if p.summary.Audio != "Japanese audio" || p.summary.Subtitles != "English SDH subtitles" {
		t.Fatalf("summary did not show the short audio and subtitle labels: %+v", p.summary)
	}
	p.key(control.Previous)
	p.key(control.Up)
	p.key(control.Open)
	if p.summary.Subtitles != "Subtitles off" {
		t.Fatalf("disabled subtitles: %+v", p.summary)
	}
	p.key(control.Down)
	p.key(control.Open)
	p.key(control.Next)
	p.key(control.Up)
	p.key(control.Open)
	if p.summary.Audio != "" || p.summary.Subtitles != "English SDH subtitles" {
		t.Fatalf("reverting both choices did not restore the original summary: %+v", p.summary)
	}
}

func TestPreviewOnlyConfirmsSubtitlesOffAfterAnActualChange(t *testing.T) {
	tracks := playback.VideoTrackMetadata(media.Item{MediaStreams: []media.MediaStream{
		{Type: "Subtitle", Index: 3, Language: "eng"},
	}})
	var p previewTrackPicker
	p.setTracks(tracks)
	p.key(control.Open)
	if p.summary.Subtitles != "" {
		t.Fatalf("already-off subtitles showed a confirmation: %+v", p.summary)
	}
	p.key(control.Down)
	p.key(control.Open)
	p.key(control.Up)
	p.key(control.Open)
	p.key(control.Back)
	if p.summary.Audio != "" || p.summary.Subtitles != "Subtitles off" {
		t.Fatalf("turning subtitles off did not show a confirmation: %+v", p.summary)
	}
	p.setTracks(tracks)
	if p.summary.Subtitles != "Subtitles off" {
		t.Fatal("refreshing the preview erased the off confirmation")
	}
	p.reset()
	p.setTracks(tracks)
	if p.summary.Subtitles != "" {
		t.Fatal("reopening the preview repeated the off confirmation")
	}
}

func TestPreviewTracksOpenWhileLoadingAndWithDefaultAudioOnly(t *testing.T) {
	s := testSession(t)
	s.ctx = t.Context()
	s.controller.running = false
	item := media.Item{ID: "movie", Type: "Movie", MediaStreams: []media.MediaStream{{Type: "Audio", Index: 1}}}
	client := previewCatalog{item: item}
	s.client = client
	s.selection.loader = newSelectionLoader(client, 640, 240, selectionCaches{})
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	t.Cleanup(func() { s.selection.cancel() })
	s.loadSelection()
	generation := s.selection.generation
	if !s.dispatchKey(control.Options) {
		t.Fatal("Playback Options did not open while metadata was loading")
	}
	if menu := s.preview.presentation(); menu == nil || menu.Message != messageLoadingPreviewTracks {
		t.Fatalf("unexpected picker while metadata was loading: %+v", menu)
	}
	if s.selection.generation != generation {
		t.Fatal("opening the picker restarted an active metadata request")
	}
	select {
	case result := <-s.events:
		if !result.apply(s) {
			t.Fatal("preview metadata was ignored")
		}
	case <-time.After(time.Second):
		t.Fatal("preview metadata did not return")
	}
	menu := s.preview.presentation()
	if menu == nil || menu.Message != messagePreviewNoTrackChoices || len(menu.Rows) != 0 {
		t.Fatalf("unexpected picker for default audio only: %+v", menu)
	}
	s.dispatchKey(control.Back)
	if s.preview.visible || s.model.Current().Detail == nil || s.controller.running {
		t.Fatal("Back did not return to the same preview")
	}
	if !s.dispatchKey(control.Options) || !s.preview.visible {
		t.Fatal("Playback Options could not reopen with no alternate tracks")
	}
}
