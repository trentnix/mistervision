package browser

import (
	"slices"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

const libraryViewLoadingDelay = 200 * time.Millisecond

type libraryViewSwitch struct {
	generation int
	message    string
	showAt     time.Time
}

// libraryBrowse retains one page window per view for the current library visit.
type libraryBrowse struct {
	kinds              []string
	pages              map[string]View
	pending            libraryViewSwitch
	genreID, genreName string
}

// enterLibrary starts a new visit with the views advertised by the server.
// Music also remembers whether artists or albums were last selected.
func (m *Model) enterLibrary(item media.Item) View {
	m.library = libraryBrowse{}
	kind := "items"
	switch item.CollectionType {
	case "music":
		m.library.kinds = []string{"items", "library-albums"}
		if m.albumView {
			kind = "library-albums"
		}
	case "livetv", "playlists":
		kind = item.CollectionType
	case "boxsets":
		kind = "collections"
	}
	if len(item.LibraryViews) > 0 {
		if len(m.library.kinds) == 0 {
			m.library.kinds = []string{kind}
		}
		m.library.kinds = append(m.library.kinds, item.LibraryViews...)
	}
	return View{Title: item.Name, Location: media.Location{Kind: kind, ParentID: item.ID, Collection: item.CollectionType}}
}

func (m *Model) nextLibraryView() string {
	if len(m.Stack) != 2 || len(m.library.kinds) < 2 {
		return ""
	}
	index := slices.Index(m.library.kinds, m.Current().Location.Kind)
	if index < 0 {
		return ""
	}
	return m.library.kinds[(index+1)%len(m.library.kinds)]
}

func (m *Model) switchingLibraryView() bool {
	return m.library.pending.generation != 0 && m.library.pending.generation == m.Generation
}

// cycleLibraryView restores a visited view immediately and refreshes its
// retained window. A first visit keeps the previous rows visible while loading.
func (m *Model) cycleLibraryView(kind string, now time.Time) *Request {
	v := m.Current()
	loc := v.Location
	loc.Kind, loc.GenreID = kind, ""
	if loc.Collection == "music" && (kind == "items" || kind == "library-albums") {
		loc.GenreID = m.library.genreID
	}
	if v.Error == "" {
		if m.library.pages == nil {
			m.library.pages = make(map[string]View)
		}
		saved := *v
		saved.Loading, saved.fetching, saved.prefetchFailed = false, false, false
		m.library.pages[v.Location.Kind] = saved
	}
	if saved, ok := m.library.pages[kind]; ok && saved.Location == loc {
		*v = saved
		return m.refreshWindow(false)
	}
	m.Generation++
	v.fetching = false
	message := "Loading..."
	if label := libraryViewLabel(kind, loc.Collection); label != "" {
		message = "Loading " + label + "..."
	}
	m.library.pending = libraryViewSwitch{generation: m.Generation, message: message, showAt: now.Add(libraryViewLoadingDelay)}
	v.Loading = true
	return &Request{Generation: m.Generation, Location: loc}
}

func libraryViewLabel(kind, collection string) string {
	switch kind {
	case "items":
		switch collection {
		case "movies":
			return "Titles"
		case "tvshows":
			return "Shows"
		case "music":
			return "Artists"
		}
	case "library-albums":
		return "Albums"
	case media.LibrarySeasons:
		return "Seasons"
	case media.LibraryEpisodes:
		return "Episodes"
	case media.LibraryTracks:
		return "Tracks"
	case media.FolderListing:
		return "Folders"
	}
	return ""
}

func (s *browserSession) libraryViewBinding() control.Action {
	for _, action := range [...]control.Action{control.BrowseLibrary, control.MusicBrowse} {
		if s.controls.Name(action) != "" {
			return action
		}
	}
	if s.inMusicLibrary() && s.controls.Name(control.Options) != "" {
		return control.Options
	}
	return ""
}

func (s *browserSession) handleLibraryViewKey(key control.Action, now time.Time) bool {
	kind := s.model.nextLibraryView()
	if kind == "" || key == "" || s.model.Notice != "" {
		return false
	}
	if key != s.libraryViewBinding() {
		// Keep the original keyboard shortcut for switching music views.
		if key != control.Options || !s.atMusicLibraryRoot() ||
			s.controls.Name(control.MusicBrowse) != "" || s.musicGenreShortcut() == control.Options {
			return false
		}
	}
	if s.model.Current().Loading {
		return false
	}
	req := s.model.cycleLibraryView(kind, now)
	s.load(req)
	if req.refresh {
		s.rememberMusicView()
		s.loadSelection()
	}
	return true
}
