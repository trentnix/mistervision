package rendering

import (
	"image"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/musicviz"
)

// Scene is the input to a renderer, separate from the mutable navigation model.
// Scalar state is copied. Content items, artwork, and control labels are borrowed
// read-only during Render. Renderers may retain immutable artwork for caching,
// but must not retain or mutate Content slices or detail pointers after Render returns.
type Scene struct {
	// Title borrows the immutable root heading. Nil uses MiSTerVision.
	// An empty value hides the heading.
	Title *string

	// Background is borrowed immutable artwork for carousel and list screens.
	// Nil selects the normal per-library and per-item backgrounds.
	Background image.Image

	// OptionsAvailable exposes a contextual action without changing playback controls.
	OptionsAvailable            bool
	BackToAlbum, AlbumListening bool
	NowPlayingID                string
	NowPlayingRow               *int           // Absolute occurrence when the source provides a row mapping.
	ListShortcut                control.Action // Cycles views or plays an album.
	ListShortcutLabel           string         // Text for the action on the current list.
	LibraryViewRoot             bool           // Keep the view selector and Select slots steady.
	GenreShortcut               control.Action // Space to reserve for the Genres hint.
	GenresAvailable             bool           // The genre catalog has choices or the filter can be cleared.
	ClearGenreLabel             string         // Destination shown when clearing the active filter.
	ServersAvailable            bool           // Down can open the server chooser from the current error.
	ChannelFavoriteAction       string         // Add or remove the selected Live TV channel.
	ListJumpLetter              string         // An ellipsis means the letter index is still loading.
	Options                     *OptionsMenu
	// PostPlay replaces the completed preview with a next-episode choice.
	PostPlay *PostPlayPresentation
	// PreviewTrackAction opens Playback Options from a video preview.
	PreviewTrackAction   control.Action
	PreviewTracks        *TrackMenu
	PreviewTrackSummary  TrackSummary
	PreviewDurationTicks int64 // Duration of the selected file, when known.
	// PreviewChapterAction keeps the preview navigation on its own row while chapters load.
	PreviewChapterAction     control.Action
	PreviewChaptersAvailable bool
	PreviewChapters          *ChapterStrip
	// WatchedMessage gives inline saving, completion, or failure feedback on the preview.
	WatchedMessage string

	Message        MessagePresentation
	About          AboutPresentation
	Content        Content
	Root           bool
	ListMode       bool
	ExitConfirm    bool
	Notice         string
	Setup          SetupPresentation
	SelectionError string
	PhotoCount     string
	Artwork        Artwork
	// Guide borrows the current channel page schedule. Nil means unavailable.
	Guide          map[string][]media.Program
	LibraryCount   *int
	LibraryLoading bool // The selected home card is waiting for its initial feed.

	// Controls borrows immutable labels from the last active input device.
	Controls control.Labels

	// Music contains immutable preset data. MusicFrame is a copied audio snapshot.
	Music                *musicviz.Library
	MusicIndex           int
	MusicFrame           musicviz.Frame
	MusicLabel           bool
	HideMusicTrackInfo   bool // Hide the track text, timing, and progress bar during music playback.
	MusicMessage         string
	Shuffle              bool
	Audio                bool
	Video                bool
	PhotoControlsVisible bool

	// Playback supplies decoder controls and timing. Photo controls belong to navigation.
	Playback PlaybackPresentation
	Now      time.Time
}

func (s Scene) title() string {
	if s.Audio && s.Content.Detail != nil {
		return "Now playing"
	}
	if s.Root {
		if s.Title != nil {
			return *s.Title
		}
		return "MiSTerVision"
	}
	return s.Content.Title
}
