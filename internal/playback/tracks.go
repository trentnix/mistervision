package playback

import (
	"context"
	"errors"

	"mistervision/internal/media"
	"mistervision/internal/subtitles"
)

// TrackOptions preserves streams, downloaded text, and picture mode across handoffs.
// Text is immutable. Without saved or explicit choices, playback uses default
// audio, no subtitles, and Original.
type TrackOptions struct {
	Selection media.TrackSelection
	Text      *subtitles.Track
	Picture   PictureMode
}

// VideoTracks describes the source and the current decoder's subtitle capability.
// Streams and Text are immutable after publication to the browser.
type VideoTracks struct {
	TrackOptions
	SourceID        string
	RunTimeTicks    int64 // Selected file duration, with item duration as a fallback.
	Streams         []media.MediaStream
	ClientSubtitles bool
	LiveAudio       bool // Server supports selecting another live audio track.
	LivePicture     bool // Decoder supports changing fit without replacing the stream.
}

// Stream looks up a server index without assuming indexes are contiguous.
func (t VideoTracks) Stream(kind string, index int) (media.MediaStream, bool) {
	for _, s := range t.Streams {
		if s.Type == kind && s.Index == index {
			return s, true
		}
	}
	return media.MediaStream{}, false
}

// VideoTrackMetadata selects the source and streams shared by preview and
// playback. It borrows the server's immutable item metadata.
func VideoTrackMetadata(item media.Item) VideoTracks {
	t, _ := videoTrackMetadata(item, "")
	return t
}

// videoTrackMetadata uses item-level streams as a fallback for the first
// source when it belongs to the same item or has no separate item ID.
func videoTrackMetadata(item media.Item, sourceID string) (VideoTracks, error) {
	t := VideoTracks{
		SourceID: item.ID, RunTimeTicks: item.RunTimeTicks, Streams: item.MediaStreams,
		TrackOptions: TrackOptions{Selection: media.TrackSelection{AudioIndex: -1, SubtitleIndex: -1}},
	}
	if len(item.MediaSources) > 0 {
		for i, source := range item.MediaSources {
			if sourceID != "" && source.ID != sourceID {
				continue
			}
			t.SourceID = source.ID
			if i != 0 || len(source.MediaStreams) > 0 || source.ItemID != "" && source.ItemID != item.ID {
				t.Streams = source.MediaStreams
			}
			if source.RunTimeTicks > 0 {
				t.RunTimeTicks = source.RunTimeTicks
			}
			return t, nil
		}
		return t, ErrVideoSourceUnavailable
	}
	if sourceID != "" && sourceID != item.ID {
		return t, ErrVideoSourceUnavailable
	}
	return t, nil
}

// HasChoices reports which tabs offer a meaningful pre-playback choice.
func (t VideoTracks) HasChoices() (subtitles, audio bool) {
	audioCount := 0
	for _, stream := range t.Streams {
		switch stream.Type {
		case "Subtitle":
			subtitles = true
		case "Audio":
			audioCount++
		}
	}
	return subtitles, audioCount > 1
}

func videoTracks(item media.Item, choices trackPreparation) (VideoTracks, error) {
	t, err := videoTrackMetadata(item, choices.sourceID)
	if err != nil {
		return t, err
	}
	t.ClientSubtitles = choices.clientSubtitles
	if len(t.Streams) > 256 {
		return t, errors.New("too many media streams")
	}
	if choices.explicit != nil {
		t.TrackOptions = *choices.explicit
	} else if choices.saved != nil {
		t.TrackOptions = choices.preferences.restoreSource(choices.preferenceKey, choices.saved, t)
	}
	if choices.explicit == nil {
		if err := t.applyInitial(choices.initial); err != nil {
			return t, err
		}
	}
	t.LivePicture = choices.livePicture
	if t.Picture != PictureOriginal && t.Picture != PictureZoom43 {
		return t, errors.New("unsupported picture mode")
	}
	if t.Selection.AudioIndex >= 0 {
		if _, ok := t.Stream("Audio", t.Selection.AudioIndex); !ok {
			return t, ErrTrackUnavailable
		}
	}
	if t.Selection.SubtitleIndex >= 0 {
		if _, ok := t.Stream("Subtitle", t.Selection.SubtitleIndex); !ok {
			return t, ErrTrackUnavailable
		}
	}
	return t, nil
}

// SubtitleResult replaces timed text only after a successful, current download.
// An error leaves the preceding subtitle and stream selection intact.
type SubtitleResult struct {
	Request int
	Index   int
	Text    *subtitles.Track
	Err     error
	serial  int
}

// subtitleLoader owns cancellable extraction requests for one running decoder.
// Only the playback loop mutates its generation and cancel function.
type subtitleLoader struct {
	cancel  context.CancelFunc
	serial  int
	results chan SubtitleResult
}

func (l *subtitleLoader) stop() {
	if l.cancel != nil {
		l.cancel()
	}
}

// subtitleSource exports a selected text track without exposing other playback operations.
type subtitleSource interface {
	Subtitle(context.Context, string, string, int) ([]byte, error)
}

func (l *subtitleLoader) start(ctx context.Context, c subtitleSource, item, source string, index int, request int) {
	l.stop()
	l.serial++
	work, cancel := context.WithCancel(ctx)
	l.cancel = cancel
	serial := l.serial
	go func() {
		result := SubtitleResult{Index: index, serial: serial, Request: request}
		if index >= 0 {
			data, err := c.Subtitle(work, item, source, index)
			if err == nil {
				result.Text, err = subtitles.Parse(data)
			}
			if err != nil {
				result.Err = errors.New("could not load subtitles")
			}
		}
		select {
		case l.results <- result:
		case <-work.Done():
		}
	}()
}
