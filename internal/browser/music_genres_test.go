package browser

import (
	"context"
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

type genreServer struct {
	musicListServer
	requests chan string
	page     media.Page
}

func (c genreServer) MusicGenres(_ context.Context, library string) (media.Page, error) {
	c.requests <- library
	return c.page, nil
}

func TestBrowseMusicGenresKeepsLibraryAndSelection(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.model.Stack = append(s.model.Stack, View{
		Title:    "Music",
		Location: media.Location{Kind: "items", ParentID: "music", Collection: "music"},
		Page:     media.Page{Items: []media.Item{{ID: "artist-a"}, {ID: "artist-b"}}},
		Selected: 1,
		Target:   1,
	})
	s.model.enterLibrary(media.Item{CollectionType: "music"})
	server := genreServer{requests: make(chan string, 1), page: media.MusicGenrePage([]media.Item{
		{ID: "a", Name: "Ambient", Type: "MusicGenre", IsFolder: true},
		{ID: "j", Name: "Jazz", Type: "MusicGenre", IsFolder: true},
	})}
	s.client = server
	s.prepareMusicGenres()
	t.Cleanup(s.resetMusicGenres)
	if s.musicGenreShortcut() != control.Options || s.musicGenreBinding() != "" {
		t.Fatal("Genres should reserve space before the provider returns choices")
	}
	result := receiveOptionsResult(t, s)
	if !result.apply(s) || <-server.requests != "music" || s.musicGenreBinding() != control.Options || s.model.nextLibraryView() != "library-albums" {
		t.Fatal("controller Genres replaced the artist/album toggle or lost the selected library")
	}
	s.controls = control.KeyboardLabels()
	if s.musicGenreBinding() != control.MusicGenres {
		t.Fatal("keyboard Genres conflicted with the artist/album shortcut")
	}
	s.controls = control.Labels{control.MusicGenres: "L3", control.Options: "X", control.MusicBrowse: "Y"}
	if s.musicGenreBinding() != control.MusicGenres {
		t.Fatal("default controller shortcut overrode an explicit binding")
	}
	s.client = nil // Navigation and artwork lookup are independent.
	s.controls = nil
	s.dispatchKey(control.Options.Repeat())
	if len(s.model.Stack) != 2 {
		t.Fatal("held Options reopened Genres")
	}
	if !s.dispatchKey(control.Options) || s.musicGenreBinding() != "" || !contentFromView(s.model.Current()).FullWidthList {
		t.Fatal("Options did not open the genre list")
	}
	s.model.Key(control.Back)
	if got := s.model.Current().Item(); got == nil || got.ID != "artist-b" {
		t.Fatal("cancel lost the artist selection")
	}
	s.dispatchKey(control.Options)
	s.model.Key(control.Down)
	s.model.Key(control.Down)
	req := s.model.Key(control.Open)
	want := media.Location{Kind: "items", ParentID: "music", Collection: "music", GenreID: "j"}
	if req == nil || req.Location != want || s.model.Current().GenreName != "Jazz" || len(s.model.Stack) != 2 {
		t.Fatalf("filter changed the artist browsing mode: %+v", req)
	}
	artists := media.Page{Items: []media.Item{{ID: "artist", Name: "Artist", Type: "MusicArtist"}}}
	s.model.Apply(*req, artists, nil)
	req = s.model.Key(control.Open)
	want.Kind, want.AlbumArtistID = "library-albums", "artist"
	if req == nil || req.Location != want {
		t.Fatalf("artist albums lost genre or library scope: %+v", req)
	}
	albums := media.Page{Items: []media.Item{{ID: "album", Name: "Album", Type: "MusicAlbum"}}}
	s.model.Apply(*req, albums, nil)
	tracks := s.model.Key(control.Open)
	if tracks == nil || tracks.Location.Kind != "album-tracks" || tracks.Location.ParentID != "album" || tracks.Location.GenreID != "" || tracks.Location.AlbumArtistID != "" {
		t.Fatalf("genre filter leaked into album tracks: %+v", tracks)
	}
	s.model.Key(control.Back)
	s.model.Key(control.Back)

	s.client = musicListServer{}
	s.dispatchKey(control.MusicBrowse)
	switchResult := receiveOptionsResult(t, s).(pageResult)
	if !s.model.Current().Loading || s.model.nextLibraryView() != "library-albums" || s.musicGenreBinding() != control.Options || s.model.Current().Item().ID != "artist" {
		t.Fatal("the current list changed before the album page arrived")
	}
	if s.handleMusicLibraryKey(control.Options) || len(s.model.Stack) != 2 {
		t.Fatal("opening Genres canceled the pending list")
	}
	want.AlbumArtistID = ""
	if switchResult.request.Location != want || s.model.Current().GenreName != "Jazz" {
		t.Fatalf("album toggle lost genre: %+v", switchResult.request)
	}
	s.client = nil
	if !s.model.Apply(switchResult.request, albums, nil) || s.model.nextLibraryView() != "items" {
		t.Fatal("the album page and browse shortcut did not switch together")
	}
	s.dispatchKey(control.Options)
	if choice := s.model.Current().Item(); choice == nil || choice.Name != "Jazz" {
		t.Fatal("picker did not select the active genre")
	}
	s.model.Key(control.Up)
	s.model.Key(control.Up)
	if choice := s.model.Current().Item(); choice == nil || choice.Name != "All genres" {
		t.Fatal("picker did not offer Clear as the first option")
	}
	req = s.model.Key(control.Open)
	want.GenreID = ""
	if req == nil || req.Location != want || s.model.Current().GenreName != "" || len(s.model.Stack) != 2 {
		t.Fatalf("clearing genre lost the album view: %+v", req)
	}
	s.model.Key(control.Back)
	s.prepareMusicGenres()
	if result.apply(s) || s.musicGenres != nil {
		t.Fatal("genre result survived leaving its music library")
	}
}

func TestClearMusicGenreShortcut(t *testing.T) {
	for _, tc := range []struct {
		name        string
		fromPicker  bool
		key         control.Action
		labels      control.Labels
		kind, label string
	}{
		{name: "controller picker", fromPicker: true, key: control.Options, kind: "library-albums", label: "Show all albums"},
		{name: "keyboard empty list", key: control.MusicGenres, labels: control.KeyboardLabels(), kind: "items", label: "Show all artists"},
		{name: "custom picker", fromPicker: true, key: control.MusicGenres, labels: control.Labels{control.MusicGenres: "L3"}, kind: "items", label: "Show all artists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSession(t)
			s.controls = tc.labels
			s.controller.running = false
			root := View{
				Title: "Music", GenreName: "Ambient",
				Location: media.Location{Kind: tc.kind, ParentID: "music", Collection: "music", GenreID: "ambient"},
			}
			s.model.Stack = append(s.model.Stack, root)
			if tc.fromPicker {
				s.model.Current().Page.Items = []media.Item{{ID: "album", Type: "MusicAlbum"}}
				if s.model.canClearMusicGenre() {
					t.Fatal("populated list offered an extra clear shortcut")
				}
				// The filter remains clearable without a loaded genre catalog.
				s.dispatchKey(tc.key)
				if choice := s.model.Current().Item(); choice == nil || choice.Name != "All genres" {
					t.Fatal("active genre could not open the picker without a genre catalog")
				}
			}
			if label := s.model.musicGenreClearLabel(); label != tc.label || s.musicGenreBinding() != tc.key {
				t.Fatalf("unexpected genre shortcut %q with label %q", s.musicGenreBinding(), label)
			}
			s.dispatchKey(tc.key.Repeat())
			s.dispatchKey(control.Select)
			if !s.model.canClearMusicGenre() {
				t.Fatal("a held or unrelated button cleared the filter")
			}

			s.client = musicListServer{}
			if !s.dispatchKey(tc.key) {
				t.Fatal("genre shortcut did not clear the filter")
			}
			req := receiveOptionsResult(t, s).(pageResult).request
			want := root.Location
			want.GenreID = ""
			if req.Location != want || len(s.model.Stack) != 2 ||
				s.model.Current().GenreName != "" || s.model.canClearMusicGenre() {
				t.Fatalf("clear shortcut did not restore the library list: %+v", req)
			}
		})
	}
}
