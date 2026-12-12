// Package browser coordinates media-server navigation and media controls. Run owns
// the event loop, Model tracks navigation, and PlaybackController tracks decoder
// transitions. The browser supplies read-only scenes to rendering.Renderer and
// presents its frames through videoout.Output.
package browser

import (
	"context"
	"errors"
	"slices"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

// PageSize is the requested number of items per library page.
const PageSize = media.BrowsePageSize

// View retains one navigation screen. Start is the absolute index of the first
// retained row. Selected and Scroll index that window. Target and PendingStart
// remain absolute so page arrivals cannot reset the visible selection.
type View struct {
	Title, GenreName              string
	Location                      media.Location
	Page                          media.Page
	Start, Selected, PendingStart int
	Scroll, Target                int
	Loading                       bool
	Error                         string
	Detail                        *media.Item
	fetching, prefetchFailed      bool
	revalidating                  bool // The retained window has yet to be checked on this visit.
	serverUnavailable             bool
	direction                     int
	channelLineup                 []media.Item // Complete lineup for this visit, if supplied by the server.
}

// Request identifies a listing operation. Generation lets Apply reject results
// from a superseded request. Start is an absolute, zero-based item index.
type Request struct {
	Generation int
	Location   media.Location
	Start      int
	pages      int  // Number of pages to replace together. Zero requests one page.
	refresh    bool // Preserve the highlighted item when revalidating a view.
}

// Model owns navigation, the music queue screen, and photo control visibility.
// PlaybackController owns decoder state separately. Only the browser loop mutates Model.
type Model struct {
	Stack      []View
	Generation int
	Rows       int
	// HomeRows is the root list capacity. Zero uses Rows.
	HomeRows                    int
	ListMode, ExitConfirm, Quit bool
	Notice                      string
	musicQueue                  bool
	albumView                   bool
	library                     libraryBrowse
	photoControlsUntil          time.Time
}

// New creates a model at the library carousel with a six-row list viewport.
// Startup sets Rows to the renderer's capacity for the selected display.
func New() *Model {
	return &Model{Rows: 6, Stack: []View{{Title: "Libraries", Location: media.Location{Kind: "views"}}}}
}

// Current borrows the active view. Models created by New always have one.
// The pointer must not be retained across navigation that changes Stack.
func (m *Model) Current() *View { return &m.Stack[len(m.Stack)-1] }

// Load requests a page needed for navigation or explicit retry. Existing rows
// remain visible. Prefetch uses the same request path without setting Loading.
func (m *Model) Load(start int) *Request {
	m.Generation++
	v := m.Current()
	v.Loading = true
	v.fetching = true
	v.prefetchFailed = false
	v.Error, v.serverUnavailable = "", false
	v.PendingStart = start
	return &Request{Generation: m.Generation, Location: v.Location, Start: start}
}

// Apply accepts only the active listing request. A foreground result selects
// the waiting target. A background result preserves the user's current item.
func (m *Model) Apply(req Request, page media.Page, err error) bool {
	if req.Generation != m.Generation {
		return false
	}
	v := m.Current()
	if m.switchingLibraryView() {
		// The response replaces the outgoing view and its selection together.
		*v = View{Title: v.Title, Location: req.Location, Loading: true}
		if req.Location.GenreID != "" {
			v.GenreName = m.library.genreName
		}
		m.library.pending = libraryViewSwitch{}
	}
	v.PendingStart = req.Start
	waiting := v.Loading
	v.Loading, v.fetching = false, false
	if err == nil && len(page.Items) == 0 && req.Start == v.Start+len(v.Page.Items) && v.Page.TotalRecordCount == nil {
		// A full final page without a total needs one empty response to find
		// the end. Keep the rows and stop requesting that nonexistent page.
		total := req.Start
		v.Page.TotalRecordCount = &total
		v.Target = v.Start + v.Selected
		v.centerSelection(m.rowsFor(v))
		v.Error, v.serverUnavailable = "", false
		return true
	}
	if err != nil || (len(page.Items) == 0 && req.Start > 0) {
		v.prefetchFailed = true
		if waiting {
			if err != nil {
				v.Error = requestFailure(messageListFailed, err)
				v.serverUnavailable = errors.Is(err, media.ErrUnavailable) ||
					errors.Is(err, context.DeadlineExceeded) || errors.Is(err, media.ErrServerFailure)
			} else {
				v.Error, v.serverUnavailable = messageListChanged, false
			}
		}
		return true
	}
	selected := v.Start + v.Selected
	target := selected
	if waiting {
		target = v.Target
	}
	if req.refresh && target == selected {
		if item := v.Item(); item != nil && item.ID != "" {
			if index := slices.IndexFunc(page.Items, func(row media.Item) bool { return row.ID == item.ID }); index >= 0 {
				target = req.Start + index
			}
		}
	}
	v.retainPage(req.Start, page, target, m.rowsFor(v))
	if req.refresh {
		v.PendingStart = v.Target / PageSize * PageSize
	}
	v.Error, v.serverUnavailable = "", false
	v.prefetchFailed = false
	return true
}

// skipSingleSeason replaces a complete, one-season listing with its episodes.
// Replacing the view makes Back return to the show list, including after errors.
func (m *Model) skipSingleSeason() *Request {
	v := m.Current()
	if v.Location.Kind != "seasons" || v.Loading || v.Error != "" || v.Start != 0 || len(v.Page.Items) != 1 || v.More() {
		return nil
	}
	season := v.Page.Items[0]
	if season.Type != "Season" || season.ID == "" {
		return nil
	}
	location := v.Location
	location.Kind, location.ParentID = "episodes", season.ID
	if season.SeriesID != "" {
		location.SeriesID = season.SeriesID
	}
	*v = View{Title: v.Title + " / " + season.Name, Location: location}
	return m.Load(0)
}

// More reports whether another page may follow the retained items. Without a
// server total, a full page remains a possible continuation until an empty reply.
func (v *View) More() bool {
	if v.Page.TotalRecordCount != nil {
		return v.Start+len(v.Page.Items) < *v.Page.TotalRecordCount
	}
	return len(v.Page.Items) > 0 && len(v.Page.Items)%PageSize == 0
}

// Item borrows the detail item or selected list item, or returns nil when empty.
// The pointer must not be retained across page replacement or navigation.
func (v *View) Item() *media.Item {
	if v.Detail != nil {
		return v.Detail
	}
	if v.Selected < 0 || v.Selected >= len(v.Page.Items) {
		return nil
	}
	return &v.Page.Items[v.Selected]
}

// Key applies a normalized browsing action and returns any required page request.
// The browser handles media controls and filters repeats before calling Key.
func (m *Model) Key(key control.Action) *Request {
	v := m.Current()
	if m.Notice != "" {
		if key == control.Back || key == control.Open {
			m.Notice = ""
		}
		return nil
	}
	if m.ExitConfirm {
		if key == control.Open {
			m.Quit = true
		}
		if key == control.Back {
			m.ExitConfirm = false
		}
		return nil
	}
	if key == control.Select && len(m.Stack) == 1 {
		m.ListMode = !m.ListMode
		v.centerSelection(m.rowsFor(v))
		return nil
	}
	if key == control.Back {
		if m.ReturnToParent() {
			return nil
		}
		m.Generation++
		if v.Loading {
			v.Error = messageLoadingCanceled
		}
		if len(m.Stack) == 1 && v == m.Current() && !v.Loading {
			m.ExitConfirm = true
		}
		m.Current().Loading = false
		return nil
	}
	if m.switchingLibraryView() {
		return nil
	}
	if key == control.Retry {
		if v.Detail != nil || v.Location.Kind == "music-genres" {
			return nil
		}
		if v.revalidating && v.Target == v.Start+v.Selected {
			return m.refreshWindow(true)
		}
		return m.Load(v.PendingStart)
	}
	if v.Detail != nil && v.Detail.Type == "Photo" && key == control.Open {
		m.photoControlsUntil = time.Time{}
		return nil
	}
	if v.Detail != nil && key == control.Open {
		m.Notice = messageUnsupportedPlayback
	}
	if (v.Loading && len(v.Page.Items) == 0) || v.Detail != nil {
		return nil
	}
	if key == control.Up || key == control.Down || key == control.Next || key == control.Previous {
		step := 1
		if key == control.Up || key == control.Previous {
			step = -1
		}
		if len(m.Stack) == 1 && !m.ListMode {
			if key == control.Up || key == control.Down {
				return nil
			}
		} else if key == control.Next || key == control.Previous {
			step *= max(1, m.rowsFor(v))
		}
		v.direction = step
		target := max(0, v.Start+v.Selected+step)
		if v.Page.TotalRecordCount != nil {
			target = min(target, max(0, *v.Page.TotalRecordCount-1))
		} else if !v.More() {
			target = min(target, v.Start+len(v.Page.Items)-1)
		}
		return m.selectRow(target)
	}
	switch key {
	case control.Open:
		if v.Loading {
			return nil
		}
		item := v.Item()
		if item == nil {
			return nil
		}
		next := View{Title: item.Name, Location: media.Location{Kind: "items", ParentID: item.ID, Collection: v.Location.Collection, SeriesID: v.Location.SeriesID}}
		switch {
		case item.ID == continueID:
			next.Title = "Continue Watching"
			next.Location = media.Location{Kind: "continue"}
		case v.Location.Kind == "views":
			m.enterLibrary(*item)
			next.Location.Collection = item.CollectionType
			switch item.CollectionType {
			case "music":
				if m.albumView {
					next.Location.Kind = "library-albums"
				}
			case "livetv", "playlists":
				next.Location.Kind = item.CollectionType
			case "boxsets":
				next.Location.Kind = "collections"
			}
		case item.Type == "Playlist":
			next.Location = media.Location{Kind: "playlist", ParentID: item.ID}
		case item.Type == "BoxSet":
			next.Location = media.Location{Kind: "collection", ParentID: item.ID}
		case item.Type == "Series":
			next.Location.Kind = "seasons"
			next.Location.SeriesID = item.ID
		case item.Type == "Season":
			next.Title = v.Title + " / " + item.Name
			next.Location.Kind = "episodes"
			if item.SeriesID != "" {
				next.Location.SeriesID = item.SeriesID
			}
		case item.Type == "MusicGenre" && v.Location.Kind == "music-genres":
			return m.setMusicGenre(*item)
		case item.Type == "MusicArtist":
			next.Location.Kind = "albums"
			if v.Location.GenreID != "" {
				next.Location = media.Location{
					Kind: "library-albums", ParentID: v.Location.ParentID, Collection: "music",
					GenreID: v.Location.GenreID, AlbumArtistID: item.ID,
				}
			}
		case item.Type == "MusicAlbum":
			next.Location.Kind = "album-tracks"
			next.Title = v.Title + " / " + item.Name
		case item.IsFolder || item.Type == "Folder" || item.Type == "PhotoAlbum":
			if v.Location.Kind == media.FolderListing {
				next.Location.Kind = media.FolderListing
			}
		default:
			copy := *item
			next.Detail = &copy
		}
		return m.push(next)
	}
	return nil
}

// push retains the current selection and opens a new view. A supplied page
// is already loaded, while an empty view requests its first page.
func (m *Model) push(next View) *Request {
	v := m.Current()
	if len(m.Stack) >= 32 {
		v.Error = messageFolderDepth
		return nil
	}
	m.photoControlsUntil = time.Time{}
	m.Generation++
	v.fetching = false
	m.Stack = append(m.Stack, next)
	if next.Detail == nil && next.Page.TotalRecordCount == nil {
		return m.Load(0)
	}
	return nil
}

// selectRow selects an absolute row or requests its page while retaining the list.
func (m *Model) selectRow(target int) *Request {
	v := m.Current()
	v.Target = target
	start := target / PageSize * PageSize
	if target < v.Start || target >= v.Start+len(v.Page.Items) {
		if v.fetching && v.PendingStart == start {
			v.Loading = true
			return nil
		}
		return m.Load(start)
	}
	v.Selected = max(0, target-v.Start)
	v.Loading = false
	v.Error, v.serverUnavailable = "", false
	v.centerSelection(m.rowsFor(v))
	if v.revalidating && v.fetching && v.PendingStart != v.Start {
		// The user returned to the cached window before an outside page arrived.
		return m.refreshWindow(false)
	}
	return nil
}

// rowsFor keeps scrolling and page retention aligned with the rendered list.
func (m *Model) rowsFor(v *View) int {
	if v.Location.Kind == "views" && m.HomeRows > 0 {
		return m.HomeRows
	}
	return m.Rows
}
