package rendering

import (
	"image"

	"mistervision/internal/input/control"
)

// TransportIndicator identifies the most recent explicit pause or resume action.
type TransportIndicator uint8

const (
	TransportHidden TransportIndicator = iota
	TransportPause
	TransportPlay
)

// PlaybackPresentation is a value snapshot. It contains no decoder handles,
// mutable shared state or output-specific information. Tracks points to a new,
// immutable menu snapshot that later controller events cannot change.
type PlaybackPresentation struct {
	// QueueNavigation permits previous/next entries in the current playback queue.
	QueueNavigation bool
	TracksAvailable bool
	Tracks          *TrackMenu
	ChapterAction   control.Action
	Chapters        *ChapterStrip
	Subtitle        string
	SkipLabel       string // Contextual manual skip action. Empty hides the prompt.
	// Active remains true during a seek handoff. Audio identifies the media type,
	// independent of whether a music queue is waiting for its next track.
	Active bool
	Audio  bool

	Title            string
	PositionTicks    int64
	DurationTicks    int64
	Paused           bool
	Transport        TransportIndicator
	TransportOpacity uint8 // Opacity of the complete badge, from 0 to 255.
	ControlsVisible  bool
	Seekable         bool

	DestinationTicks int64 // Absolute position, valid only when HasDestination is true.
	HasDestination   bool
	ShowDestination  bool        // A repeated seek is queued or playback is starting at an offset.
	SeekThumbnail    *image.RGBA // Optional immutable image for DestinationTicks.
	WaitLabel        string
	Notice           string
}
