// Package media defines the shared library and playback model. Server adapters
// translate their API responses into these values before presenting them.
package media

import "time"

// MediaStream describes a video, audio, or subtitle stream returned by a media server.
type MediaStream struct {
	Type, AspectRatio                    string
	Index                                int
	Codec, Language, Title, DisplayTitle string
	IsDefault, IsForced, IsExternal      bool
	// RequiresBurnIn marks subtitles that need server rendering for correct presentation.
	// The zero value preserves codec-based selection for existing providers.
	RequiresBurnIn bool `json:"RequiresBurnIn,omitempty"`
	// Frame rates and bitrate describe server source metadata, not decoder output.
	RealFrameRate, AverageFrameRate float64
	BitRate                         int64
	Width, Height                   int
}

// MediaSource identifies the file whose stream indexes server exposes.
type MediaSource struct {
	ID           string `json:"Id"`
	Name         string
	MediaStreams []MediaStream
	// ItemID identifies a version with its own catalog and playback timeline.
	// Providers set it only when the version is independently addressable.
	ItemID string `json:"-"`
	// VideoSize is the encoded raster when the provider reports it.
	VideoSize VideoSize `json:"-"`
	// RunTimeTicks is the duration of this file, if reported separately.
	RunTimeTicks int64
	// BitRate is the reported total bitrate in bits per second.
	BitRate int64
}

// MusicArtRef identifies a related item that can supply the cover for a playing track.
type MusicArtRef struct {
	ID         string `json:"Id"`
	PrimaryTag string `json:"-"`
}

// Item contains metadata shared by library, detail, and playback endpoints.
// Available fields depend on the query. Durations and positions use shared
// ticks of 100 nanoseconds. Images are identified by tags and fetched separately.
type Item struct {
	// LibraryCount is a cached home-list total. Nil means unavailable.
	LibraryCount *int `json:"-"`
	// LibraryViews lists additional browsing locations supported by a library.
	LibraryViews []string `json:"-"`
	// Edition is the provider-supplied label for this specific catalog entry.
	Edition string `json:"-"`
	// CountType identifies a provider-specific count unit, such as MusicArtist.
	CountType                                      string `json:"-"`
	ID                                             string `json:"Id"`
	Name, Type, CollectionType, SeriesID, Overview string
	SeriesName                                     string
	Artists                                        []string
	Album, AlbumArtist                             string
	AlbumID                                        string `json:"AlbumId"`
	AlbumPrimaryImageTag                           string
	AlbumArtists, ArtistItems                      []MusicArtRef
	IndexNumber, ParentIndexNumber                 *int
	// ContinueAction is local presentation metadata, never sent to a server.
	ContinueAction                 string `json:"-"`
	IsFolder                       bool
	ProductionYear                 int
	RunTimeTicks                   int64
	ChildCount, RecursiveItemCount int
	CommunityRating                float64
	BackdropImageTags              []string
	ImageTags                      map[string]string
	ParentBackdropItemID           string `json:"ParentBackdropItemId"`
	ParentBackdropImageTags        []string
	Number, ChannelNumber          string
	CurrentProgram                 struct{ Name string }
	MediaStreams                   []MediaStream
	MediaSources                   []MediaSource
	UserData                       struct {
		LastPlayedDate        *time.Time
		Played                bool
		IsFavorite            bool `json:"IsFavorite,omitempty"`
		PlaybackPositionTicks int64
	}
}

// BrowseName identifies a row before presentation adds decorations such as year
// or channel number. Continue Watching identifies episodes by series first.
func (i Item) BrowseName() string {
	if i.ContinueAction != "" && i.Type == "Episode" && i.SeriesName != "" {
		return i.SeriesName + " - " + i.Name
	}
	return i.Name
}

// BrowsePageSize is the batch size used to browse paged catalogs.
const BrowsePageSize = 64

// Page is an item listing. A nil TotalRecordCount means the server omitted the
// total. A pointer to zero represents a known empty result.
type Page struct {
	Items            []Item
	TotalRecordCount *int
}

// FolderListing requests the immediate children in a library’s folder view.
const FolderListing = "folders"

const (
	// LibrarySeasons lists seasons across a television library.
	LibrarySeasons = "library-seasons"
	// LibraryEpisodes lists episodes across a television library.
	LibraryEpisodes = "library-episodes"
	// LibraryTracks lists tracks across a music library.
	LibraryTracks = "library-tracks"
)

// Location identifies a browsing query. ParentID scopes the library or folder.
// FolderListing uses server-provided IDs for its library and child folders.
// For music, "library-albums" lists a library's albums, "albums" lists an
// artist's releases, and "album-tracks"
// follows disc and track order. GenreID filters library artists and albums.
// AlbumArtistID narrows a "library-albums" query within the same library.
// SeriesID scopes seasons and episodes. Plural collection and playlist kinds
// list containers, while their singular forms list members in server order.
// The browser owns the synthetic "continue" location and never sends it to List.
type Location struct{ Kind, ParentID, Collection, SeriesID, GenreID, AlbumArtistID string }
