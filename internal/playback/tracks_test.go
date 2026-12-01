package playback

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mistervision/internal/jellyfin"
	"mistervision/internal/media"
)

func TestTrackPreparationChoosesSourceAndBurnIn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("Fields"), "MediaSources") {
			t.Error("missing source metadata query")
		}
		streams := []media.MediaStream{
			{Type: "Audio", Index: 4},
			{Type: "Subtitle", Index: 12, Codec: "ass"},
			{Type: "Subtitle", Index: 13, Codec: "SSA", IsExternal: true},
			{Type: "Subtitle", Index: 14, Codec: "subrip"},
			{Type: "Subtitle", Index: 18, Codec: "pgssub"},
		}
		source := media.MediaSource{ID: "file-source"}
		if r.URL.Path == "/Items/movie" {
			source.MediaStreams = streams
		}
		json.NewEncoder(w).Encode(media.Item{ID: strings.TrimPrefix(r.URL.Path, "/Items/"), Type: "Movie", RunTimeTicks: 1000000000, MediaStreams: streams, MediaSources: []media.MediaSource{source}})
	}))
	defer server.Close()
	client := jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{})
	for _, tc := range []struct {
		index          int
		burnText       bool
		start          int64
		burn           string
		copyTimestamps bool
	}{
		{index: 12, burn: "12"},
		{index: 12, start: 50000000, burn: "12", copyTimestamps: true},
		{index: 13, start: 50000000, burn: "13", copyTimestamps: true},
		{index: 14, start: 50000000, burn: "-1"},
		{index: 14, burnText: true, start: 50000000, burn: "14"},
		{index: 18, start: 50000000, burn: "18"},
		{index: -1, start: 50000000, burn: "-1"},
	} {
		for _, id := range []string{"movie", "top-level-streams"} {
			request := Request{
				Item: media.Item{ID: id, Type: "Movie"}, StartTicks: &tc.start,
				Tracks: &TrackOptions{Selection: media.TrackSelection{AudioIndex: 4, SubtitleIndex: tc.index}},
			}
			choices := prepareTrackChoices(client, Config{}, request)
			choices.clientSubtitles = !tc.burnText
			session, err := preparePlayback(context.Background(), client, Config{}, request, choices)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(session.stream.URL)
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Query().Get("copyTimestamps"); (got == "true") != tc.copyTimestamps {
				t.Fatalf("track %d: copyTimestamps = %q", tc.index, got)
			}
			if got := u.Query().Get("subtitleMethod"); (tc.burn != "-1") != (got == "Encode") {
				t.Fatalf("item %s track %d burn %s: subtitleMethod %q", id, tc.index, tc.burn, got)
			}
			if u.Query().Get("subtitleStreamIndex") != tc.burn || u.Query().Get("audioStreamIndex") != "4" || u.Query().Get("mediaSourceId") != "file-source" || session.start != tc.start {
				t.Fatal("wrong source, track, or offset")
			}
		}
	}
	request := Request{Item: media.Item{ID: "movie"}, Tracks: &TrackOptions{Selection: media.TrackSelection{AudioIndex: 99, SubtitleIndex: -1}}}
	_, err := preparePlayback(context.Background(), client, Config{}, request, prepareTrackChoices(client, Config{}, request))
	if err == nil {
		t.Fatal("missing track silently fell back")
	}
}

func TestSubtitleLoaderCancellationAndFailure(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/12/") {
			close(started)
			<-r.Context().Done()
			close(canceled)
			return
		}
		http.Error(w, "private server diagnostic", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{})
	loader := subtitleLoader{results: make(chan SubtitleResult, 1)}
	defer loader.stop()
	loader.start(context.Background(), client, "movie", "source", 12, 1)
	<-started
	loader.start(context.Background(), client, "movie", "source", -1, 2)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("extraction was not canceled")
	}
	for {
		result := <-loader.results
		if result.serial != loader.serial {
			continue
		}
		if result.Index != -1 || result.Text != nil || result.Err != nil {
			t.Fatal(result)
		}
		break
	}
	loader.start(context.Background(), client, "movie", "source", 20, 3)
	result := <-loader.results
	if result.Err == nil || strings.Contains(result.Err.Error(), "private") {
		t.Fatal("failed extraction leaked diagnostic or appeared successful")
	}
}

func TestPictureZoomPersistsAcrossSourceAspectRatios(t *testing.T) {
	for _, aspect := range []string{"16:9", "235:100", "4:3", "1:1"} {
		t.Run(aspect, func(t *testing.T) {
			item := media.Item{ID: "movie", Type: "Movie",
				MediaStreams: []media.MediaStream{{Type: "Video", AspectRatio: "16:9"}},
				MediaSources: []media.MediaSource{{ID: "source", MediaStreams: []media.MediaStream{
					{Type: "Video", Width: 720, Height: 480, AspectRatio: aspect},
				}}},
			}
			for _, options := range []trackPreparation{
				{saved: &videoPreference{SourceID: "source", Picture: PictureZoom43}},
				{explicit: &TrackOptions{Picture: PictureZoom43, Selection: media.TrackSelection{AudioIndex: -1, SubtitleIndex: -1}}},
			} {
				tracks, err := videoTracks(item, options)
				if err != nil {
					t.Fatal(err)
				}
				if tracks.Picture != PictureZoom43 {
					t.Fatalf("wrong effective saved choice: %+v", tracks)
				}
			}
		})
	}
}
