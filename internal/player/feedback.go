package player

import "mistervision/internal/media"

// FeedbackKind identifies normalized decoder feedback. Unknown output is discarded
// by the decoder before it reaches playback.
type FeedbackKind uint8

const (
	FeedbackPosition     FeedbackKind = iota + 1 // Position is elapsed seconds in this source.
	FeedbackLevels                               // Levels contains normalized stereo amplitude.
	FeedbackBuffering                            // Buffering is the current cache-wait state.
	FeedbackVideoStarted                         // The decoder has presented its first video frame.
	FeedbackPicture                              // Picture acknowledges a requested picture-mode change.
	FeedbackVideoFormat                          // VideoFormat describes the stream the decoder opened.
	FeedbackAudioChanged                         // The decoder accepted the next audio source.
	FeedbackAudioNext                            // The decoder reached natural audio EOF and can accept another source.
	FeedbackCaption                              // Caption replaces the entire closed-caption screen, including clears.
)

// Feedback carries one observation. Kind identifies the populated field.
// Raw command output, arbitrary diagnostic text, and media URLs must not be included.
type Feedback struct {
	VideoFormat media.VideoFormat
	Kind        FeedbackKind
	Position    float64
	Duration    float64 // Source length in seconds on position feedback. Zero means unknown.
	Levels      AudioLevels
	Buffering   bool
	Picture     PictureResult
	Caption     string
}

// PictureResult acknowledges one live request. Err leaves the preceding mode active.
type PictureResult struct {
	Request int
	Mode    PictureMode
	Err     error
}
