package playback

import (
	"errors"
	"testing"

	"mistervision/internal/media"
)

func TestInitialVideoTrackChoiceValidatesSourceAndStream(t *testing.T) {
	audio := media.MediaStream{Index: 1, Type: "Audio", Language: "jpn"}
	subtitle := media.MediaStream{Index: 2, Type: "Subtitle", Language: "eng", Codec: "ass", RequiresBurnIn: true}
	oldSubtitle := subtitle
	oldSubtitle.RequiresBurnIn = false
	item := media.Item{ID: "movie", MediaSources: []media.MediaSource{{ID: "source", MediaStreams: []media.MediaStream{audio, subtitle}}}}
	saved := &videoPreference{Version: 1, SourceID: "source", Audio: audio, Picture: PictureZoom43}
	choice := &InitialTracks{SourceID: "source", Subtitle: &oldSubtitle}
	tracks, err := videoTracks(item, trackPreparation{saved: saved, initial: choice})
	if err != nil || tracks.Selection != (media.TrackSelection{AudioIndex: 1, SubtitleIndex: 2}) || tracks.Picture != PictureZoom43 {
		t.Fatalf("override lost a saved choice: %+v, %v", tracks, err)
	}
	off := media.MediaStream{Type: "Subtitle", Index: -1}
	choice.Subtitle = &off
	tracks, err = videoTracks(item, trackPreparation{saved: saved, initial: choice})
	if err != nil || tracks.Selection.SubtitleIndex != -1 {
		t.Fatalf("could not choose Off: %+v, %v", tracks, err)
	}
	choice.Subtitle = &oldSubtitle
	item.MediaSources[0].MediaStreams[1].Language = "fra"
	if _, err := videoTracks(item, trackPreparation{saved: saved, initial: choice}); !errors.Is(err, ErrTrackUnavailable) {
		t.Fatalf("a different subtitle with the same index was accepted: %v", err)
	}
	item.MediaSources[0].MediaStreams[1] = subtitle
	item.MediaSources[0].ID = "another-source"
	if _, err := videoTracks(item, trackPreparation{saved: saved, initial: choice}); !errors.Is(err, ErrTrackUnavailable) {
		t.Fatalf("a different source was accepted: %v", err)
	}
	if got, err := videoTracks(item, trackPreparation{explicit: &tracks.TrackOptions, initial: choice}); err != nil || got.Selection != tracks.Selection {
		t.Fatalf("replacement reapplied the initial choice: %+v, %v", got, err)
	}
}
