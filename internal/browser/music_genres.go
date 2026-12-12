package browser

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

// musicGenreLoad owns the current library's genre lookup and completed page.
type musicGenreLoad struct {
	library string
	cancel  context.CancelFunc
	page    media.Page
}

func (s *browserSession) resetMusicGenres() {
	if s.musicGenres != nil {
		s.musicGenres.cancel()
		s.musicGenres = nil
	}
}

func (s *browserSession) prepareMusicGenres() {
	if !s.inMusicLibrary() {
		s.resetMusicGenres()
		return
	}
	if !s.atMusicLibraryRoot() {
		return
	}
	client, ok := s.client.(media.MusicGenreCatalog)
	id := s.model.Current().Location.ParentID
	if !ok || id == "" || s.musicGenres != nil && s.musicGenres.library == id {
		return
	}
	s.resetMusicGenres()
	work, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	load := &musicGenreLoad{library: id, cancel: cancel}
	s.musicGenres = load
	go func() {
		defer cancel()
		page, err := client.MusicGenres(work, id)
		if err != nil {
			if work.Err() != context.Canceled {
				slog.Debug("could not load music genres", "error", err)
			}
			return
		}
		s.send(work, musicGenreResult{load, page})
	}()
}

type musicGenreResult struct {
	load *musicGenreLoad
	page media.Page
}

func (r musicGenreResult) apply(s *browserSession) bool {
	if s.musicGenres != r.load {
		return false
	}
	r.load.page = r.page
	return s.musicGenreBinding() != ""
}

// musicGenreShortcut resolves the binding before the server replies so the
// renderer can reserve room. Options stays free if it switches browse modes.
func (s *browserSession) musicGenreShortcut() control.Action {
	v := s.model.Current()
	if !s.model.canClearMusicGenre() &&
		(!s.atMusicLibraryRoot() || v.Location.GenreID == "" && (s.musicGenres == nil || s.musicGenres.library != v.Location.ParentID)) {
		return ""
	}
	if s.controls.Name(control.MusicGenres) != "" {
		return control.MusicGenres
	}
	if s.controls.Name(control.MusicBrowse) != "" && s.controls.Name(control.Options) != "" {
		return control.Options
	}
	return ""
}

func (s *browserSession) musicGenreBinding() control.Action {
	v := s.model.Current()
	if s.model.Notice != "" {
		return ""
	}
	if !s.model.canClearMusicGenre() && v.Location.GenreID == "" && (s.musicGenres == nil || len(s.musicGenres.page.Items) == 0) {
		return ""
	}
	return s.musicGenreShortcut()
}

func (s *browserSession) openMusicGenres() {
	v := s.model.Current()
	s.requests.cancel()
	s.listJump.clear()
	var page media.Page
	if s.musicGenres != nil && s.musicGenres.library == v.Location.ParentID {
		page = s.musicGenres.page
	}
	picker := musicGenrePicker(v, page)
	picker.centerSelection(s.model.rowsFor(&picker))
	s.model.push(picker)
	s.loadSelection()
}

// musicGenrePicker adds the clear choice and selects the active genre.
func musicGenrePicker(root *View, page media.Page) View {
	items := append([]media.Item{{Name: "All genres", Type: "MusicGenre", IsFolder: true}}, page.Items...)
	selected := max(0, slices.IndexFunc(items, func(item media.Item) bool { return item.ID == root.Location.GenreID }))
	total := len(items)
	return View{
		Title:    root.Title + " / Genres",
		Location: media.Location{Kind: "music-genres", ParentID: root.Location.ParentID, Collection: "music"},
		Page:     media.Page{Items: items, TotalRecordCount: &total},
		Selected: selected,
		Target:   selected,
	}
}

// canClearMusicGenre exposes the direct action in the picker and on an empty
// filtered list. Populated lists keep their usual browsing controls.
func (m *Model) canClearMusicGenre() bool {
	v := m.Current()
	if v.Location.Kind == "music-genres" {
		parent, ok := m.Parent()
		return ok && parent.Location.GenreID != ""
	}
	return len(m.Stack) == 2 && v.Location.Collection == "music" && v.Location.GenreID != "" &&
		v.Detail == nil && !v.Loading && len(v.Page.Items) == 0
}

func (m *Model) musicGenreClearLabel() string {
	if !m.canClearMusicGenre() {
		return ""
	}
	kind := m.Current().Location.Kind
	if kind == "music-genres" {
		parent, _ := m.Parent()
		kind = parent.Location.Kind
	}
	if kind == "library-albums" {
		return "Show all albums"
	}
	return "Show all artists"
}

// setMusicGenre applies a filter to the existing artist or album list and
// closes the picker if it is open. An empty genre ID clears the filter.
func (m *Model) setMusicGenre(genre media.Item) *Request {
	if m.Current().Location.Kind == "music-genres" {
		m.ReturnToParent()
	}
	root := m.Current()
	if root.Location.GenreID == genre.ID {
		return nil
	}
	loc := root.Location
	loc.GenreID = genre.ID
	delete(m.library.pages, "items")
	delete(m.library.pages, "library-albums")
	name := genre.Name
	if genre.ID == "" {
		name = ""
	}
	m.library.genreID, m.library.genreName = genre.ID, name
	*root = View{Title: root.Title, Location: loc, GenreName: name}
	return m.Load(0)
}
