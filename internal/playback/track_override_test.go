package playback

import (
	"errors"
	"testing"

	"mistervision/internal/media"
)

func TestInitialTrackOverrideKeepsOtherSavedChoices(t *testing.T) {
	saved := preferenceTracks()
	saved.Streams = append(saved.Streams, media.MediaStream{Type: "Audio", Index: 5, Codec: "ac3", Language: "eng"})
	preference := videoPreference{Version: 1, SourceID: saved.SourceID, Picture: saved.Picture, Audio: saved.Streams[0], Subtitle: saved.Streams[1]}
	item := media.Item{ID: "item", MediaSources: []media.MediaSource{{ID: saved.SourceID, MediaStreams: saved.Streams}}}
	off, english := -1, 5
	for _, tc := range []struct {
		name                    string
		override                TrackOverride
		wantAudio, wantSubtitle int
	}{
		{name: "none", wantAudio: 4, wantSubtitle: 12},
		{name: "subtitles-off", override: TrackOverride{Subtitle: &off}, wantAudio: 4, wantSubtitle: -1},
		{name: "audio", override: TrackOverride{Audio: &english}, wantAudio: 5, wantSubtitle: 12},
		{name: "server-default-audio", override: TrackOverride{Audio: &off}, wantAudio: -1, wantSubtitle: 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := videoTracks(item, trackPreparation{saved: &preference, override: tc.override, clientSubtitles: true})
			if err != nil || got.Picture != PictureZoom43 || got.Selection.AudioIndex != tc.wantAudio || got.Selection.SubtitleIndex != tc.wantSubtitle {
				t.Fatalf("got %+v, %v", got.TrackOptions, err)
			}
		})
	}
}

func TestInitialTrackOverrideIsValidatedAndIgnoredByReplacements(t *testing.T) {
	item := media.Item{ID: "item", MediaStreams: preferenceTracks().Streams}
	missing := 9
	if _, err := videoTracks(item, trackPreparation{override: TrackOverride{Subtitle: &missing}}); !errors.Is(err, ErrTrackUnavailable) {
		t.Fatalf("missing override track: %v", err)
	}
	explicit := &TrackOptions{Selection: media.TrackSelection{AudioIndex: 4, SubtitleIndex: 12}}
	got, err := videoTracks(item, trackPreparation{explicit: explicit, override: TrackOverride{Subtitle: &missing}})
	if err != nil || got.Selection != explicit.Selection {
		t.Fatalf("replacement used preview override: %+v, %v", got.Selection, err)
	}
}

func TestPrepareTrackChoicesCarriesInitialOverride(t *testing.T) {
	index := 12
	request := Request{Item: media.Item{ID: "movie", Type: "Movie"}, Initial: TrackOverride{Subtitle: &index}}
	if got := prepareTrackChoices(nil, Config{}, request); got.override.Subtitle != &index {
		t.Fatal("initial override was not carried into preparation")
	}
}
