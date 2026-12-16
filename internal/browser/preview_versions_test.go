package browser

import (
	"context"
	"image"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

func TestPreviewVersionsDistinguishEqualResolutionsByBitrate(t *testing.T) {
	var versions []playback.PreviewVersion
	for _, source := range []media.MediaSource{
		{ID: "one", BitRate: 8294000, MediaStreams: []media.MediaStream{{Type: "Video", Codec: "h264", Width: 1920, Height: 1080, BitRate: 8100000}}},
		{ID: "two", MediaStreams: []media.MediaStream{{Type: "Video", Codec: "h264", Width: 1920, Height: 1080, BitRate: 8302000}}},
		{ID: "three", Name: "Named cut", BitRate: 875000},
		{ID: "four", Name: "Named cut", BitRate: 875000},
		{ID: "five", MediaStreams: []media.MediaStream{{Type: "Video", Codec: "h264", Width: 1920, Height: 1080, BitRate: 8516000}}},
	} {
		versions = append(versions, playback.PreviewVersion{Source: source})
	}
	p := previewTrackPicker{visible: true}
	p.setTracks(playback.VideoTracks{SourceID: "two"}, versions...)
	menu := p.presentation()
	want := []rendering.TrackRow{
		{Label: "1. 1920×1080 H264", Detail: "8.3 Mbps"},
		{Index: 1, Label: "2. 1920×1080 H264", Detail: "8.3 Mbps", Active: true},
		{Index: 2, Label: "3. Named cut", Detail: "875 kbps"},
		{Index: 3, Label: "4. Named cut", Detail: "875 kbps"},
		{Index: 4, Label: "1920×1080 H264", Detail: "8.5 Mbps"},
	}
	if len(menu.Rows) != len(want) {
		t.Fatalf("version rows = %+v", menu.Rows)
	}
	for i, row := range menu.Rows {
		if row != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, row, want[i])
		}
	}
}

func TestPreviewVersionChangesTracksAndPinsPlayback(t *testing.T) {
	s := testSession(t)
	f := newControllerFixture(t)
	s.controller, f.c.running = f.c, false
	item := media.Item{ID: "movie", Type: "Movie", MediaSources: []media.MediaSource{
		{ID: "0:80", VideoSize: media.VideoSize{Width: 640, Height: 360}},
		{ID: "1:81", VideoSize: media.VideoSize{Width: 1920, Height: 1080}, RunTimeTicks: 600000000},
	}}
	s.model.Stack = append(s.model.Stack, View{Detail: &item})
	p := s.previewTracks()
	tracks := playback.VideoTrackMetadata(item)
	other := playback.VideoTrackMetadata(media.Item{MediaSources: item.MediaSources[1:]})
	other.Streams = []media.MediaStream{{Type: "Subtitle", Index: 7, Language: "jpn"}}
	p.setTracks(tracks, playback.PreviewVersion{Source: item.MediaSources[0], Tracks: tracks},
		playback.PreviewVersion{Source: item.MediaSources[1], Tracks: other})
	p.visible = true
	if menu := p.presentation(); len(menu.Tabs) != 1 || menu.Tabs[0] != "Version" || !menu.Rows[0].Active {
		t.Fatalf("wrong initial version menu: %+v", menu)
	}
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Open)
	if menu := p.presentation(); len(menu.Tabs) != 2 || menu.Tabs[menu.Tab] != "Version" || !menu.Rows[1].Active {
		t.Fatalf("wrong menu after switching files: %+v", menu)
	}
	s.dispatchKey(control.Previous)
	if menu := p.presentation(); menu.Tabs[menu.Tab] != "Subtitles" || menu.Rows[1].Index != 7 {
		t.Fatalf("alternate version didn't replace the available tracks: %+v", menu)
	}
	s.dispatchKey(control.Back)
	s.startPreviewPlayback(nil)
	if r := f.calls[1].request; r.Item.ID != item.ID || r.VideoSourceID != other.SourceID || r.Item.RunTimeTicks != other.RunTimeTicks {
		t.Fatalf("preview lost the selected version: %+v", r)
	}
	f.c.tracks = other
	f.c.launchPendingSeek(300000000)
	if r := f.calls[2].request; r.VideoSourceID != other.SourceID || r.Tracks == nil {
		t.Fatalf("seek lost the selected version: %+v", r)
	}
}

type versionCatalog struct {
	previewCatalog
	err error
}

func (versionCatalog) ContinueWatching(context.Context) (media.Page, error) {
	return media.Page{}, nil
}

func (c versionCatalog) PlaybackDetails(_ context.Context, id string) (media.Item, error) {
	if id == "primary" {
		return media.Item{ID: id, Type: "Movie", ImageTags: map[string]string{"Primary": "cover"}}, nil
	}
	return c.item, c.err
}

func (c versionCatalog) ImageKind(_ context.Context, item media.Item, kind string) (image.Image, error) {
	if item.ID == "primary" && kind == "Primary" {
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
	}
	return nil, nil
}

func TestJellyfinVersionSelectionKeepsTheWorkingPreviewUntilReady(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		cancel   bool
		lateSave bool
	}{
		{name: "selected cut"},
		{name: "save during selection", lateSave: true},
		{name: "save during missing cut", lateSave: true, err: media.ErrNotFound},
		{name: "save during canceled selection", lateSave: true, cancel: true},
		{name: "missing cut", err: media.ErrNotFound},
		{name: "canceled selection", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSession(t)
			s.ctx = t.Context()
			item := media.Item{ID: "primary", Type: "Movie", ImageTags: map[string]string{"Primary": "cover"}}
			s.controller.running = false
			if tc.lateSave {
				s.controller.Start(playback.Request{Item: item}, false, time.Now())
				s.controller.stopByUser()
				s.controller.Handle(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id}, time.Now())
			}
			item.UserData.PlaybackPositionTicks = 250000000
			alternate := media.Item{ID: "alternate", Type: "Movie", RunTimeTicks: 1000000000}
			alternate.UserData.PlaybackPositionTicks = 650000000
			client := versionCatalog{previewCatalog: previewCatalog{item: alternate}, err: tc.err}
			s.client = client
			s.selection.loader = newSelectionLoader(client, 640, 240, selectionCaches{})
			s.selection.key = "detail:" + item.ID
			s.model.Stack = append(s.model.Stack, View{Detail: &item})
			p := s.previewTracks()
			primary, other := playback.VideoTrackMetadata(item), playback.VideoTrackMetadata(alternate)
			p.setTracks(primary, playback.PreviewVersion{Source: media.MediaSource{ID: "primary", ItemID: "primary", Name: "Theatrical"}, Tracks: primary},
				playback.PreviewVersion{Source: media.MediaSource{ID: "alternate", ItemID: "alternate", Name: "Director's Cut"}, Tracks: other})
			p.visible = true
			s.dispatchKey(control.Down)
			if !s.dispatchKey(control.Open) || p.presentation().Message != messageLoadingPreviewVersion {
				t.Fatal("could not load the alternate cut")
			}
			t.Cleanup(func() { s.selection.cancel() })
			if s.model.Current().Detail != &item {
				t.Fatal("the pending version replaced the working preview")
			}
			var result workerResult
			select {
			case result = <-s.events:
			case <-time.After(time.Second):
				t.Fatal("version details did not return")
			}
			// Cleanup can arrive while the alternate's metadata is waiting in the event queue.
			if tc.lateSave {
				s.handlePlayback(PlaybackEvent{Kind: PlaybackCleanupDone, ID: s.controller.active.id})
			}
			if tc.cancel {
				s.dispatchKey(control.Back)
				if result.apply(s) || p.visible || s.model.Current().Detail != &item {
					t.Fatal("a late version result replaced the preview after Back")
				}
				deadline := time.After(time.Second)
				for s.selection.current.artwork.Primary == nil {
					select {
					case event := <-s.events:
						event.apply(s)
					case <-deadline:
						t.Fatal("Back did not resume loading artwork for the working preview")
					}
				}
				return
			}
			if !result.apply(s) {
				t.Fatal("version details were ignored")
			}
			if p.pendingVersion != "" || p.refreshOnClose != (tc.lateSave && tc.err != nil) {
				t.Fatal("version result left pending work for the wrong preview")
			}
			if tc.err != nil {
				if s.model.Current().Detail != &item || p.presentation().Message != requestFailure(messagePreviewVersionFailed, tc.err) ||
					!p.presentation().Rows[0].Active {
					t.Fatal("failed version lookup did not leave the original selected")
				}
				return
			}
			if detail := s.model.Current().Detail; detail.ID != alternate.ID || detail.UserData.PlaybackPositionTicks != alternate.UserData.PlaybackPositionTicks {
				t.Fatalf("alternate preview inherited the original timeline: %+v", detail)
			}
			if menu := p.presentation(); len(menu.Rows) != 2 || !menu.Rows[1].Active {
				t.Fatalf("the picker lost the original version: %+v", menu)
			}
		})
	}
}
