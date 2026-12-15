package playback

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"mistervision/internal/jellyfin"
	"mistervision/internal/media"
	"mistervision/internal/plex"
	"mistervision/internal/serverstate"
)

func TestPlexPreviewAndPlaybackUseTheSameVersion(t *testing.T) {
	var wantMedia, wantPart, wantAudio atomic.Value
	wantMedia.Store("1")
	wantPart.Store("/library/parts/82")
	wantAudio.Store("12")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/42":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"42","type":"movie","duration":100000,"Media":[
				{"width":3840,"height":2160,"duration":100000,"Part":[{"id":"81","Stream":[{"streamType":1,"id":1},{"streamType":2,"id":11}]}]},
				{"width":640,"height":360,"Part":[{"id":"82","duration":50000,"Stream":[{"streamType":1,"id":2},{"streamType":2,"id":12}]}]}
			]}]}}`)
		case "/library/parts/81", "/library/parts/82":
			if r.Method != http.MethodPut || r.URL.Path != wantPart.Load() || r.URL.Query().Get("audioStreamID") != wantAudio.Load() {
				t.Errorf("wrong part or audio stream: %s %s %s", r.Method, r.URL.Path, r.URL.Query().Get("audioStreamID"))
			}
		case "/video/:/transcode/universal/decision":
			if q := r.URL.Query(); q.Get("mediaIndex") != wantMedia.Load() || q.Get("videoResolution") != "640x480" {
				t.Errorf("wrong transcode source or size: %s %s", q.Get("mediaIndex"), q.Get("videoResolution"))
			}
			fmt.Fprint(w, `{"MediaContainer":{"generalDecisionCode":1000}}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.NewClient(plex.Config{Server: server.URL}, serverstate.Session{})
	item, err := client.PlaybackDetails(t.Context(), "42")
	if err != nil {
		t.Fatal(err)
	}
	config := Config{RecordedVideoSize: media.VideoSize{Width: 640, Height: 480}}
	defaultTracks, versions, err := ResolvePreviewOptions(client, config, item)
	if err != nil || defaultTracks.SourceID != "1:82" {
		t.Fatalf("wrong default source: %q, %v", defaultTracks.SourceID, err)
	}
	if len(versions) != 2 || versions[0].Tracks.SourceID != "0:81" || versions[1].Tracks.SourceID != defaultTracks.SourceID {
		t.Fatalf("version choices: %+v", versions)
	}
	for _, tc := range []struct {
		source    string
		tracks    VideoTracks
		audio     int
		duration  int64
		seekStart int64
	}{{"", defaultTracks, 12, 500000000, 490000000}, {versions[0].Source.ID, versions[0].Tracks, 11, 1000000000, 750000000}} {
		if tc.source != "" {
			wantMedia.Store("0")
			wantPart.Store("/library/parts/81")
			wantAudio.Store("11")
		}
		track, ok := tc.tracks.Stream("Audio", tc.audio)
		if !ok {
			t.Fatal("preview shows tracks from the wrong version")
		}
		request := Request{Item: item, VideoSourceID: tc.source, InitialTracks: &InitialTracks{SourceID: tc.tracks.SourceID, Audio: &track}}
		session, err := preparePlayback(t.Context(), client, config, request, prepareTrackChoices(client, config, request))
		if err != nil || session.tracks.SourceID != tc.tracks.SourceID || session.item.RunTimeTicks != tc.duration || tc.tracks.RunTimeTicks != tc.duration {
			t.Fatalf("wrong playback source: %+v, %v", session, err)
		}
		offset := int64(750000000)
		seek := Request{Item: item, StartTicks: &offset, VideoSourceID: session.tracks.SourceID, Tracks: &session.tracks.TrackOptions}
		replacement, err := preparePlayback(t.Context(), client, config, seek, prepareTrackChoices(client, config, seek))
		if err != nil || replacement.tracks.SourceID != tc.tracks.SourceID || replacement.start != tc.seekStart {
			t.Fatalf("seek changed source or position: %+v, %v", replacement, err)
		}
	}
	request := Request{Item: item, VideoSourceID: "3:99"}
	if _, err := preparePlayback(t.Context(), client, config, request, prepareTrackChoices(client, config, request)); !errors.Is(err, ErrVideoSourceUnavailable) {
		t.Fatalf("missing source: %v", err)
	}
}

func TestPlexVersionsKeepTheirOwnSavedTracks(t *testing.T) {
	const itemID = "42"
	client := plex.NewClient(plex.Config{Server: "http://plex.test"}, serverstate.Session{})
	key := preferenceKey(client, itemID)
	first := preferenceTracks()
	first.SourceID = "0:81"
	second := preferenceTracks()
	second.SourceID = "1:82"
	second.TrackOptions = TrackOptions{Picture: PictureOriginal, Selection: media.TrackSelection{AudioIndex: -1, SubtitleIndex: 12}}
	second.Streams[1].Language = "fra"
	item := media.Item{ID: itemID, Type: "Movie", MediaSources: []media.MediaSource{
		{ID: first.SourceID, MediaStreams: first.Streams},
		{ID: second.SourceID, MediaStreams: second.Streams},
	}}
	dir := t.TempDir()
	prefs := NewPreferences(dir, nil)
	prefs.save(key, first)
	if err := prefs.Close(); err != nil {
		t.Fatal(err)
	}

	prefs = NewPreferences(dir, nil)
	request := Request{Item: item, VideoSourceID: second.SourceID, Tracks: &second.TrackOptions}
	choices := prepareTrackChoices(client, Config{Preferences: prefs}, request)
	if choices.picture() != second.Picture {
		t.Error("saved picture mode overrode explicit playback controls")
	}
	prefs.save(key, second)
	if err := prefs.Close(); err != nil {
		t.Fatal(err)
	}

	prefs = NewPreferences(dir, nil)
	defer prefs.Close()
	defaultTracks, versions, err := ResolvePreviewOptions(client, Config{Preferences: prefs}, item)
	if err != nil || len(versions) != 2 {
		t.Fatalf("could not resolve both versions: %d, %v", len(versions), err)
	}
	if defaultTracks.Selection != first.Selection || defaultTracks.Picture != second.Picture {
		t.Fatalf("original file lost its tracks or shared picture mode: %+v", defaultTracks.TrackOptions)
	}
	if got := versions[1].Tracks.TrackOptions; got != second.TrackOptions {
		t.Fatalf("second file lost its saved choices: %+v", got)
	}
}

func TestJellyfinSelectedVersionUsesItsOwnResumeAndTracks(t *testing.T) {
	const group = "10000000000000000000000000000000"
	const alternate = "20000000000000000000000000000000"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, position := group, 300000000
		if r.URL.Path == "/Items/"+alternate {
			id, position = alternate, 20000000
		} else if r.URL.Path != "/Items/"+group {
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"Id":%q,"Type":"Movie","RunTimeTicks":1000000000,"UserData":{"PlaybackPositionTicks":%d},"MediaSources":[
			{"Id":%q,"Name":"Director's Cut","MediaStreams":[{"Type":"Audio","Index":7}]},
			{"Id":%q,"Name":"Theatrical","MediaStreams":[{"Type":"Audio","Index":4}]}
		]}`, id, position, alternate, group)
	}))
	defer server.Close()
	client := jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{})
	config := Config{RecordedVideoSize: media.VideoSize{Width: 320, Height: 240}}
	item, err := client.PlaybackDetails(t.Context(), group)
	if err != nil {
		t.Fatal(err)
	}
	tracks, versions, err := ResolvePreviewOptions(client, config, item)
	if err != nil || tracks.SourceID != group {
		t.Fatalf("preview changed the default cut: %+v, %v", tracks, err)
	}
	if len(versions) != 2 || versions[0].Source.ItemID != alternate || versions[0].Source.Name != "Director's Cut" {
		t.Fatalf("version metadata: %+v", versions)
	}
	item.ID = versions[0].Source.ItemID
	request := Request{Item: item, VideoSourceID: versions[0].Source.ID}
	session, err := preparePlayback(t.Context(), client, config, request, prepareTrackChoices(client, config, request))
	if err != nil || session.start != 20000000 || session.state.ItemID != alternate || session.tracks.SourceID != alternate {
		t.Fatalf("wrong version or resume: %+v, %v", session, err)
	}
	if _, ok := session.tracks.Stream("Audio", 7); !ok {
		t.Fatal("playback used the original cut's tracks")
	}
}
