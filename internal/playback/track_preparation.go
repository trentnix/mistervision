package playback

import "mistervision/internal/media"

// trackPreparation holds choices and decoder capabilities until refreshed
// source metadata can validate them. It is private to a single Run call.
type trackPreparation struct {
	explicit        *TrackOptions
	saved           *videoPreference
	preferences     *Preferences
	preferenceKey   string
	initial         *InitialTracks
	clientSubtitles bool
	livePicture     bool
	sourceID        string
}

func selectVideoSource(client accountIdentity, item media.Item, size media.VideoSize, sourceID string) string {
	selector, ok := client.(media.VideoSourceSelector)
	if !ok {
		return ""
	}
	if sourceID != "" {
		return sourceID
	}
	return selector.PreferredVideoSource(item, size)
}

func prepareTrackChoices(c accountIdentity, config Config, request Request) trackPreparation {
	t := trackPreparation{explicit: request.Tracks, initial: request.InitialTracks}
	if config.Preferences != nil && request.Item.Type != "Audio" && !media.IsLive(request.Item) {
		t.preferences = config.Preferences
		t.preferenceKey = preferenceKey(c, request.Item.ID)
		t.saved = t.preferences.load(t.preferenceKey)
	}
	return t
}

// picture resolves the initial decoder fit before metadata validation. It does
// not replace explicit track choices or expose saved state through Request.
func (t trackPreparation) picture() PictureMode {
	if t.explicit != nil {
		return t.explicit.Picture
	}
	if t.saved != nil {
		return t.saved.Picture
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

// ResolvePreviewOptions validates saved choices and prepares available versions
// from the same metadata. Call it on a worker because preferences may use disk.
func ResolvePreviewOptions(client accountIdentity, config Config, item media.Item) (VideoTracks, []PreviewVersion, error) {
	if item.Type == "Audio" || media.IsLive(item) || !Supported(item) {
		return VideoTracks{}, nil, ErrTrackUnavailable
	}
	choices := prepareTrackChoices(client, config, Request{Item: item})
	choices.sourceID = selectVideoSource(client, item, config.RecordedVideoSize, "")
	tracks, err := videoTracks(item, choices)
	if err != nil {
		return tracks, nil, err
	}
	if _, ok := client.(media.VideoSourceSelector); !ok || len(item.MediaSources) < 2 {
		return tracks, nil, nil
	}
	return tracks, previewVersions(item, choices, tracks), nil
}

// PreviewVersion pairs a selectable provider source with its own track list.
type PreviewVersion struct {
	Source media.MediaSource
	Tracks VideoTracks
}

func previewVersions(item media.Item, choices trackPreparation, selected VideoTracks) []PreviewVersion {
	var versions []PreviewVersion
	seen := make(map[string]bool, len(item.MediaSources))
	for _, source := range item.MediaSources {
		if source.ID == "" || seen[source.ID] {
			continue
		}
		seen[source.ID] = true
		tracks := selected
		if source.ID != selected.SourceID {
			choices.sourceID = source.ID
			var err error
			tracks, err = videoTracks(item, choices)
			if err != nil {
				continue
			}
		}
		versions = append(versions, PreviewVersion{Source: source, Tracks: tracks})
	}
	if len(versions) < 2 {
		return nil
	}
	return versions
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
