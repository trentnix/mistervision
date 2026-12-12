package browser

import (
	"bytes"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

func TestSceneCopiesScalarState(t *testing.T) {
	m, art := New(), rendering.Artwork{}
	m.Notice = "original"
	playback := rendering.PlaybackPresentation{PositionTicks: 100}
	scene := sceneFromModel(m, playback, rendering.SetupPresentation{Kind: rendering.SetupConnecting}, selectionData{artwork: art}, "", time.Unix(100, 0))
	m.Notice = "changed"
	playback.PositionTicks = 200
	m.Current().Selected = 1
	if scene.Notice != "original" || scene.Playback.PositionTicks != 100 || scene.Content.Selected != 0 {
		t.Fatal("scene scalars changed with model")
	}
}

func TestScenePreservesBorrowedItemsAndActions(t *testing.T) {
	m := New()
	m.Current().Location = media.Location{Kind: "items", ParentID: "library", Collection: "music"}
	m.Current().Page.Items = []media.Item{{Name: "Artist", Type: "MusicArtist"}}
	now := time.Unix(100, 0)
	snapshot := func() rendering.Scene {
		return sceneFromModel(m, rendering.PlaybackPresentation{}, rendering.SetupPresentation{}, selectionData{}, "", now)
	}
	scene := snapshot()
	if scene.Content.CanResume || scene.Content.Item() != &m.Current().Page.Items[0] {
		t.Fatal("artist list exposed resume or copied its items")
	}
	artistIdentity := scene.Content.Identity
	m.Current().Location.ParentID = "another library"
	if snapshot().Content.Identity == artistIdentity {
		t.Fatal("different lists share scroll animation")
	}
	for _, kind := range []string{"Movie", "Episode", "TvChannel", "Audio", "Photo"} {
		item := &media.Item{Type: kind}
		item.UserData.PlaybackPositionTicks = 900000000
		m.Current().Detail = item
		scene = snapshot()
		if scene.Content.Detail != item || scene.Content.CanResume != (kind == "Movie" || kind == "Episode") {
			t.Fatalf("incorrect detail actions for %s", kind)
		}
		item.UserData.Played = true
		if snapshot().Content.CanResume {
			t.Fatal("watched item advertised restart")
		}
	}
	m.Current().Detail = nil
	m.Current().Location.Kind = "continue"
	if !snapshot().Content.Continue {
		t.Fatal("Continue list lost its labels")
	}
	if allocations := testing.AllocsPerRun(100, func() { scene = snapshot() }); allocations != 0 {
		t.Fatalf("scene projection allocated %v times per frame", allocations)
	}
}

func TestLibraryViewSwitchDelaysLoadingFeedback(t *testing.T) {
	for _, tc := range []struct {
		kind, message string
	}{
		{"library-albums", "Loading Albums..."},
		{media.LibraryTracks, "Loading Tracks..."},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			m := New()
			m.Stack = append(m.Stack, View{
				Title:    "Music / Artists",
				Location: media.Location{Kind: "items", Collection: "music", ParentID: "music"},
				Page:     media.Page{Items: []media.Item{{Name: "Artist", Type: "MusicArtist"}}},
			})
			const width, height = 640, 240
			renderer := rendering.NewRenderer()
			start := time.Unix(100, 0)
			snapshot := func(elapsed time.Duration) rendering.Scene {
				scene := sceneFromModel(m, rendering.PlaybackPresentation{}, rendering.SetupPresentation{}, selectionData{}, "", start.Add(elapsed))
				scene.LibraryViewRoot = true
				return scene
			}
			steady := bytes.Clone(renderer.Render(width, height, snapshot(0)).UI)
			request := m.cycleLibraryView(tc.kind, start)
			waiting := snapshot(199 * time.Millisecond)
			if waiting.Content.Loading || waiting.Content.Fetching || waiting.Content.LoadingMessage != "" {
				t.Fatal("view switch reported loading before 200 ms")
			}
			if got := renderer.Render(width, height, waiting).UI; !bytes.Equal(got, steady) {
				t.Fatal("a short view switch changed the visible frame")
			}

			slow := snapshot(200 * time.Millisecond)
			if slow.Content.LoadingMessage != tc.message || slow.Content.Item() == nil || slow.Content.Item().Name != "Artist" {
				t.Fatalf("slow view switch did not name its destination and retain its rows: %+v", slow.Content)
			}
			got := renderer.Render(width, height, slow).UI
			const listEnd = width * 4 * (height - 45)
			if bytes.Equal(got, steady) {
				t.Fatal("the delayed loading label was not rendered")
			}
			if !bytes.Equal(got[:listEnd], steady[:listEnd]) {
				t.Fatal("loading feedback moved or covered the visible list")
			}
			m.Apply(*request, media.Page{Items: []media.Item{{Name: "New item"}}}, nil)
			if after := snapshot(time.Second).Content; after.LoadingMessage != "" || after.Item().Name != "New item" {
				t.Fatalf("loading survived the completed switch: %+v", after)
			}
		})
	}
}

func TestLibraryViewSwitchDelaysLoadingOnAnEmptyList(t *testing.T) {
	m := New()
	m.Stack = append(m.Stack, View{
		Location: media.Location{Kind: "items", Collection: "music", ParentID: "music"},
	})
	start := time.Unix(100, 0)
	request := m.cycleLibraryView(media.LibraryTracks, start)
	at := func(elapsed time.Duration) rendering.Content {
		return sceneFromModel(m, rendering.PlaybackPresentation{}, rendering.SetupPresentation{}, selectionData{}, "", start.Add(elapsed)).Content
	}
	if before := at(199 * time.Millisecond); before.Loading || before.LoadingMessage != "" {
		t.Fatal("an empty list showed loading too soon")
	}
	if after := at(200 * time.Millisecond); after.LoadingMessage != "Loading Tracks..." {
		t.Fatal("an empty list lost delayed loading feedback")
	}
	const width, height = 640, 240
	const startOfEmptyLabel = width * (height/2 - 6) * 4
	const endOfEmptyLabel = width * (height/2 + 12) * 4
	renderer := rendering.NewRenderer()
	emptyLabel := func(elapsed time.Duration) []byte {
		scene := sceneFromModel(m, rendering.PlaybackPresentation{}, rendering.SetupPresentation{}, selectionData{}, "", start.Add(elapsed))
		return renderer.Render(width, height, scene).UI[startOfEmptyLabel:endOfEmptyLabel]
	}
	empty := bytes.Clone(emptyLabel(199 * time.Millisecond))
	if bytes.Equal(empty, make([]byte, len(empty))) {
		t.Fatal("the outgoing empty list did not render its status")
	}
	if waiting := emptyLabel(200 * time.Millisecond); !bytes.Equal(waiting, make([]byte, len(waiting))) {
		t.Fatal("the slow switch shows an empty-list status while loading")
	}
	m.Key(control.Back)
	if canceled := at(time.Second); canceled.LoadingMessage != "" || m.Apply(*request, media.Page{}, nil) {
		t.Fatal("a canceled view switch left loading feedback or accepted a stale response")
	}
}
