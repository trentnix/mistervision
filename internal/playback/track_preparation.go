package playback

import (
	"context"

	"mistervision/internal/media"
)

// trackPreparation holds choices and decoder capabilities until refreshed
// source metadata can validate them. It is private to a single Run call.
type trackPreparation struct {
	explicit        *TrackOptions
	saved           *videoPreference
	initial         *InitialTracks
	clientSubtitles bool
	livePicture     bool
}

func prepareTrackChoices(c accountIdentity, config Config, request Request) trackPreparation {
	t := trackPreparation{explicit: request.Tracks, initial: request.InitialTracks}
	if config.Preferences != nil && t.explicit == nil && request.Item.Type != "Audio" && !media.IsLive(request.Item) {
		t.saved = config.Preferences.load(preferenceKey(c, request.Item.ID))
	}
	return t
}

// picture resolves the initial decoder fit before metadata validation. It does
// not replace explicit track choices or expose saved state through Request.
func (t trackPreparation) picture() PictureMode {
	if t.saved != nil {
		return t.saved.Picture
	}
	if t.explicit != nil {
		return t.explicit.Picture
	}
	return PictureOriginal
}

// InitialTracks carries changes from a single preview. Nil choices keep the
// saved track. An index of -1 selects server-default audio or turns subtitles
// off. The source and full stream identity must still match at startup.
type InitialTracks struct {
	SourceID        string
	Audio, Subtitle *media.MediaStream
}

// LoadPreviewTracks loads playback metadata and the saved choices for the
// active account. It does not start a stream or change a preference.
func LoadPreviewTracks(ctx context.Context, client media.Playback, prefs *Preferences, id string) (VideoTracks, error) {
	item, err := client.PlaybackDetails(ctx, id)
	if err != nil {
		return VideoTracks{}, err
	}
	if item.ID != id || item.Type == "Audio" || media.IsLive(item) || !Supported(item) {
		return VideoTracks{}, ErrTrackUnavailable
	}
	choices := prepareTrackChoices(client, Config{Preferences: prefs}, Request{Item: item})
	return videoTracks(item, choices)
}

func (t *VideoTracks) applyInitial(initial *InitialTracks) error {
	if initial == nil {
		return nil
	}
	if initial.SourceID != t.SourceID {
		return ErrTrackUnavailable
	}
	selection := t.Selection
	for _, choice := range []struct {
		kind   string
		stream *media.MediaStream
		index  *int
	}{
		{"Audio", initial.Audio, &selection.AudioIndex},
		{"Subtitle", initial.Subtitle, &selection.SubtitleIndex},
	} {
		if choice.stream == nil {
			continue
		}
		expected := *choice.stream
		if expected.Index != -1 {
			actual, ok := t.Stream(choice.kind, expected.Index)
			// Encoding policy can change without changing stream identity.
			expected.RequiresBurnIn = actual.RequiresBurnIn
			if !ok || actual != expected {
				return ErrTrackUnavailable
			}
		}
		*choice.index = expected.Index
	}
	t.Selection = selection
	return nil
}
