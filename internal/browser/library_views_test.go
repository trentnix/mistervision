package browser

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

func TestLibraryViewCycles(t *testing.T) {
	for _, tc := range []struct {
		collection string
		available  []string
		want       []string
	}{
		{"movies", []string{media.FolderListing}, []string{"Folders", "Titles"}},
		{"tvshows", []string{media.LibraryEpisodes}, []string{"Episodes", "Shows"}},
		{"tvshows", []string{media.LibrarySeasons, media.LibraryEpisodes, media.FolderListing}, []string{"Seasons", "Episodes", "Folders", "Shows"}},
		{"music", []string{media.LibraryTracks, media.FolderListing}, []string{"Albums", "Tracks", "Folders", "Artists"}},
		{"movies", nil, nil},
	} {
		t.Run(fmt.Sprintf("%s/%v", tc.collection, tc.want), func(t *testing.T) {
			model := New()
			model.Current().Page.Items = []media.Item{{ID: "lib", Name: "Library", CollectionType: tc.collection, LibraryViews: tc.available}}
			root := model.Key(control.Open)
			page := media.Page{Items: make([]media.Item, 52)}
			model.Apply(*root, page, nil)
			model.selectRow(27)
			scroll := model.Current().Scroll

			for _, label := range tc.want {
				kind := model.nextLibraryView()
				if got := libraryViewLabel(kind, tc.collection); got != label {
					t.Fatalf("next view = %q, want %q", got, label)
				}
				request := model.cycleLibraryView(kind, time.Time{})
				if request.Location.ParentID != "lib" || request.Start != 0 {
					t.Fatalf("bad view request: %+v", request)
				}
				if request.refresh {
					if model.Current().Loading || model.Current().Selected != 27 || model.Current().Scroll != scroll {
						t.Fatal("cached view did not restore immediately")
					}
				} else if !model.switchingLibraryView() || model.Key(control.Open) != nil || len(model.Stack) != 2 {
					t.Fatal("opened a row while a new view was pending")
				}
				model.Apply(*request, page, nil)
			}
			if v := model.Current(); v.Location.Kind != root.Location.Kind || v.Selected != 27 || v.Scroll != scroll {
				t.Fatalf("cycle lost selection or scroll: %+v", v)
			}
			if len(tc.want) == 0 && model.nextLibraryView() != "" {
				t.Fatal("advertised unsupported views")
			}
			model.Key(control.Back)
			if len(model.Stack) != 1 || len(model.library.pages) != 0 {
				t.Fatal("Back did not return to the carousel and end the library visit")
			}
		})
	}
}

type folderTestServer struct {
	media.Server
	total int
}

func (s folderTestServer) List(_ context.Context, _ media.Location, start, _ int) (media.Page, error) {
	return windowPage(start, s.total), nil
}

func TestLibraryFolderShortcutAndBack(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.client = folderTestServer{}
	t.Cleanup(func() { s.requests.cancel() })
	s.model.Current().Page.Items = []media.Item{{
		ID: "movies", Name: "Movies", CollectionType: "movies", LibraryViews: []string{media.FolderListing},
	}}
	request := s.model.Key(control.Open)
	s.model.Apply(*request, media.Page{Items: []media.Item{{ID: "selected"}}}, nil)
	s.selection.key = "selected"

	for _, tc := range []struct {
		labels control.Labels
		action control.Action
	}{
		{nil, control.MusicBrowse},
		{control.KeyboardLabels(), control.BrowseLibrary},
		{control.Labels{control.BrowseLibrary: "LB", control.MusicBrowse: "Y"}, control.BrowseLibrary},
		{control.Labels{}, ""},
	} {
		s.controls = tc.labels
		if got := s.libraryViewBinding(); got != tc.action {
			t.Errorf("library view binding = %q, want %q", got, tc.action)
		}
	}

	s.controls = nil
	if s.dispatchKey(control.MusicBrowse.Repeat()) || s.model.switchingLibraryView() {
		t.Fatal("held Y opened the folder view")
	}
	if !s.dispatchKey(control.MusicBrowse) || len(s.model.Stack) != 2 {
		t.Fatal("Y did not request the folder view in place")
	}
	result := receiveOptionsResult(t, s).(pageResult)
	if loc := result.request.Location; loc.Kind != media.FolderListing || loc.ParentID != "movies" {
		t.Fatalf("folder root request: %+v", loc)
	}

	s.client = nil
	result.page.Items = []media.Item{{ID: "nested", Name: "Nested", Type: "Folder", IsFolder: true}}
	s.model.Apply(result.request, result.page, result.err)
	req := s.model.Key(control.Open)
	if req == nil || req.Location.Kind != media.FolderListing || req.Location.ParentID != "nested" || s.model.nextLibraryView() != "" {
		t.Fatalf("nested folder request: %+v", req)
	}
	s.model.Key(control.Back)
	if s.model.nextLibraryView() != "items" || s.model.Current().Item().ID != "nested" {
		t.Fatal("Back did not return to the folder root")
	}
	s.model.Key(control.Back)
	if len(s.model.Stack) != 1 {
		t.Fatal("Back from the folder root did not return to the carousel")
	}
}

func TestLibraryViewCycleRetainsMusicGenre(t *testing.T) {
	model := New()
	model.Current().Page.Items = []media.Item{{
		ID: "lib", Name: "Music", CollectionType: "music",
		LibraryViews: []string{media.LibraryTracks, media.FolderListing},
	}}
	req := model.Key(control.Open)
	model.Apply(*req, media.Page{}, nil)
	req = model.setMusicGenre(media.Item{ID: "ambient", Name: "Ambient"})
	model.Apply(*req, media.Page{Items: []media.Item{{ID: "artist"}}}, nil)
	for _, tc := range []struct{ kind, genre string }{
		{"library-albums", "ambient"},
		{media.LibraryTracks, ""},
		{media.FolderListing, ""},
		{"items", "ambient"},
	} {
		req = model.cycleLibraryView(model.nextLibraryView(), time.Time{})
		page := media.Page{}
		if tc.kind == "items" {
			page.Items = []media.Item{{ID: "artist"}}
		}
		model.Apply(*req, page, nil)
		view := model.Current()
		if view.Location.Kind != tc.kind || view.Location.GenreID != tc.genre ||
			(view.GenreName != "") != (tc.genre != "") {
			t.Fatalf("unexpected genre in %s view: %+v", tc.kind, view)
		}
	}
	if view := model.Current(); view.Item() == nil || view.Item().ID != "artist" {
		t.Fatal("cycling back did not restore the filtered artist list")
	}
}

func TestLibraryRefreshUpdatesSelectedPageInPlace(t *testing.T) {
	model := New()
	model.Current().Page.Items = []media.Item{{
		ID: "tv", CollectionType: "tvshows", LibraryViews: []string{media.LibraryEpisodes},
	}}
	model.Apply(*model.Key(control.Open), media.Page{}, nil)
	model.Apply(*model.cycleLibraryView(media.LibraryEpisodes, time.Time{}), windowPage(0, 140), nil)
	model.Apply(*model.Load(PageSize), windowPage(PageSize, 140), nil)
	model.selectRow(80)
	model.Apply(*model.cycleLibraryView("items", time.Time{}), media.Page{}, nil)
	request := model.cycleLibraryView(media.LibraryEpisodes, time.Time{})
	if request.Start != 0 || request.pages != 2 || !request.refresh || model.Current().Loading ||
		contentFromView(model.Current()).Fetching || model.Current().Item().ID != "80" {
		t.Fatalf("return did not refresh the selected page: %+v", request)
	}

	// A failed background refresh leaves the list navigable.
	model.Apply(*request, media.Page{}, errors.New("temporary error"))
	if model.Current().Item().ID != "80" || model.Current().Error != "" {
		t.Fatal("failed refresh replaced the visible page")
	}
	model.cycleLibraryView("items", time.Time{})
	request = model.cycleLibraryView(media.LibraryEpisodes, time.Time{})

	// The user can move before the result arrives. Follow their current item
	// when the server has also moved it to a different row in the page.
	model.Key(control.Down)
	fresh := movieLibraryWindow(t, *request)
	fresh.Items[81].UserData.Played = true
	fresh.Items[81], fresh.Items[82] = fresh.Items[82], fresh.Items[81]
	model.Apply(*request, fresh, nil)
	v := model.Current()
	if v.Item().ID != "81" || !v.Item().UserData.Played || v.Start+v.Selected != 82 {
		t.Fatalf("refresh lost selection or current metadata: %+v", v.Item())
	}
	retry := model.Key(control.Retry)
	if retry == nil || retry.Start != PageSize {
		t.Fatalf("unexpected retry request: %+v", retry)
	}
	model.Apply(*retry, media.Page{Items: fresh.Items[PageSize:], TotalRecordCount: fresh.TotalRecordCount}, nil)
	if v.Item().ID != "81" {
		t.Fatalf("retry moved the highlight to %q", v.Item().ID)
	}
	model.Key(control.Back)
	if model.Apply(*request, fresh, nil) {
		t.Fatal("late refresh changed the carousel")
	}
}

func TestLibraryRefreshRecoversWhenSelectedPageDisappears(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.client = folderTestServer{total: 60}
	t.Cleanup(func() { s.requests.cancel() })
	m := s.model
	m.Current().Page.Items = []media.Item{{ID: "lib", CollectionType: "movies", LibraryViews: []string{media.FolderListing}}}
	m.Apply(*m.Key(control.Open), media.Page{}, nil)
	m.Apply(*m.Load(PageSize), windowPage(PageSize, 130), nil)
	m.selectRow(80)
	m.Apply(*m.cycleLibraryView(media.FolderListing, time.Time{}), media.Page{}, nil)
	s.selection.key = "80"
	if !s.dispatchKey(control.MusicBrowse) {
		t.Fatal("could not return to Titles")
	}
	result := receiveOptionsResult(t, s).(pageResult)
	if result.request.Start != 0 || len(result.page.Items) != 60 {
		t.Fatalf("refresh did not recover to the last available page: %+v", result.request)
	}
	s.client = nil
	result.apply(s)
	if got := m.Current().Item(); got == nil || got.ID != "59" || m.Current().PendingStart != 0 {
		t.Fatalf("library shrink left a stale selection: %+v", got)
	}
}

func TestLibraryRefreshReloadsNeighborPagesWithUnchangedTotal(t *testing.T) {
	m, refresh := restoredMovieLibrary(PageSize)
	before := m.Current().Selected - m.Current().Scroll
	// Insert a row at the beginning of the second page and remove the last
	// item. The first page and total remain unchanged.
	fresh := movieLibraryWindow(t, *refresh)
	copy(fresh.Items[PageSize+1:], fresh.Items[PageSize:])
	fresh.Items[PageSize] = media.Item{ID: "new"}
	m.Apply(*refresh, fresh, nil)
	v := m.Current()
	if v.Item().ID != "64" || v.Selected-v.Scroll != before || v.Page.Items[PageSize].ID != "new" {
		t.Fatalf("refresh lost the centered selection or the fresh neighbor: %+v, screen row=%d", v.Item(), v.Selected-v.Scroll)
	}

	m.selectRow(2*PageSize - 1)
	next := m.Key(control.Down)
	if next == nil || next.Start != 2*PageSize {
		t.Fatalf("expected third page request: %+v", next)
	}
	third := windowPage(next.Start-1, 139)
	total := 140
	third.TotalRecordCount = &total
	m.Apply(*next, third, nil)
	if v.Start != 0 || len(v.Page.Items) != total ||
		v.Page.Items[127].ID != "126" || v.Page.Items[128].ID != "127" || v.Item().ID != "127" {
		t.Fatalf("paging used stale offsets: start=%d rows=%d selected=%+v", v.Start, len(v.Page.Items), v.Item())
	}
}

func TestLibraryRefreshAtPageBoundaryKeepsHighlightCentered(t *testing.T) {
	m, refresh := restoredMovieLibrary(PageSize)
	v := m.Current()
	before := v.Selected - v.Scroll
	if before != m.Rows/2 {
		t.Fatalf("expected the highlight to start centered, got row %d", before)
	}
	m.Apply(*refresh, movieLibraryWindow(t, *refresh), nil)
	if v.Item().ID != "64" || v.Selected-v.Scroll != before {
		t.Fatalf("unchanged refresh moved the highlight: item=%s row=%d", v.Item().ID, v.Selected-v.Scroll)
	}
}

func TestLibraryRetryOfRefreshKeepsSelectedItem(t *testing.T) {
	m, refresh := restoredMovieLibrary(82)
	retry := m.Key(control.Retry)
	if retry == nil || retry.Start != refresh.Start || !m.Current().Loading {
		t.Fatalf("expected foreground retry of the selected page: %+v", retry)
	}
	fresh := movieLibraryWindow(t, *retry)
	a, b := 81-retry.Start, 82-retry.Start
	fresh.Items[a], fresh.Items[b] = fresh.Items[b], fresh.Items[a]
	if m.Apply(*refresh, fresh, nil) {
		t.Fatal("accepted the superseded refresh")
	}
	m.Apply(*retry, fresh, nil)
	v := m.Current()
	if item := v.Item(); item == nil || item.ID != "82" || v.Target != 81 {
		t.Fatalf("retry moved the highlight: selected=%+v target=%d", item, v.Target)
	}
}

func TestLibraryRefreshFollowsSelectionAcrossCachedPages(t *testing.T) {
	m, refresh := restoredMovieLibrary(PageSize)
	if next := m.Key(control.Up); next != nil || m.Current().Item().ID != "63" || m.Current().Loading {
		t.Fatalf("moving within the cached window should immediately select item 63: %+v", next)
	}

	fresh := movieLibraryWindow(t, *refresh)
	fresh.Items[62], fresh.Items[63] = fresh.Items[63], fresh.Items[62]
	m.Apply(*refresh, fresh, nil)
	v := m.Current()
	if item := v.Item(); item == nil || item.ID != "63" || v.Target != 62 {
		t.Fatalf("refresh lost the highlighted item: %+v, target=%d", item, v.Target)
	}
}

func TestLibraryRefreshCannotMergeUnverifiedAdjacentPage(t *testing.T) {
	for _, total := range []int{140, 141} {
		t.Run(fmt.Sprintf("total=%d", total), func(t *testing.T) {
			m, refresh := restoredMovieLibrary(2*PageSize - 1)
			next := m.Key(control.Down)
			if next == nil || next.Start != 2*PageSize || !m.Current().Loading {
				t.Fatalf("crossing the cached window did not request the next page: %+v", next)
			}
			// A new item at the beginning shifted all subsequent offsets. A
			// removal at the end may leave the total unchanged.
			page := windowPage(PageSize-1, total-1)
			page.TotalRecordCount = &total
			if m.Apply(*refresh, page, nil) {
				t.Fatal("accepted a refresh after navigation requested a different page")
			}
			page = windowPage(next.Start-1, total-1)
			page.TotalRecordCount = &total
			m.Apply(*next, page, nil)
			v := m.Current()
			if v.Start != next.Start || v.Item().ID != "127" || v.Target != next.Start {
				t.Fatalf("new page joined unverified rows or lost the target: start=%d id=%q target=%d", v.Start, v.Item().ID, v.Target)
			}
		})
	}
}

func TestLibraryPrefetchResumesInterruptedRefresh(t *testing.T) {
	m, oldRefresh := restoredMovieLibrary(2*PageSize - 1)
	m.Key(control.Open)
	m.Key(control.Back)
	if m.Apply(*oldRefresh, windowPage(PageSize, 140), nil) {
		t.Fatal("accepted a refresh interrupted by opening a preview")
	}
	refresh := m.Prefetch()
	if refresh == nil || !refresh.refresh || refresh.Start != 0 || refresh.pages != 2 {
		t.Fatalf("expected to refresh the saved window before prefetching a neighbor: %+v", refresh)
	}
	m.Apply(*refresh, movieLibraryWindow(t, *refresh), nil)
	if item := m.Current().Item(); item == nil || item.ID != "127" {
		t.Fatalf("resumed refresh lost the highlighted item: %+v", item)
	}
	if next := m.Prefetch(); next == nil || next.refresh || next.Start != 2*PageSize {
		t.Fatalf("prefetch did not resume after verifying the window: %+v", next)
	}
}

func TestLibraryPagingRecoversWhenRefreshIsSuperseded(t *testing.T) {
	s := testSession(t)
	s.client = folderTestServer{total: 60}
	t.Cleanup(func() { s.requests.cancel() })
	m, refresh := restoredMovieLibrary(2*PageSize - 1)
	s.model = m
	next := m.Key(control.Down)
	if next == nil || next.Start != 2*PageSize || next.Generation == refresh.Generation {
		t.Fatalf("expected navigation to supersede the refresh: %+v", next)
	}
	s.load(next)
	result := receiveOptionsResult(t, s).(pageResult)
	m.Apply(result.request, result.page, result.err)
	v := m.Current()
	if item := v.Item(); item == nil || item.ID != "59" || v.Error != "" || v.PendingStart != 0 {
		t.Fatalf("paging did not recover from the shrink: item=%+v error=%q pending=%d", item, v.Error, v.PendingStart)
	}
	if retry := m.Key(control.Retry); retry == nil || retry.Start != 0 {
		t.Fatalf("Retry did not use the recovered offset: %+v", retry)
	}
}

func movieLibraryWindow(t *testing.T, req Request) media.Page {
	t.Helper()
	start, page, err := readListing(t.Context(), folderTestServer{total: 140}, req, true)
	if err != nil || start != req.Start || len(page.Items) != 2*PageSize {
		t.Fatalf("expected a fresh two-page window: start=%d rows=%d error=%v", start, len(page.Items), err)
	}
	return page
}

func restoredMovieLibrary(selected int) (*Model, *Request) {
	m := New()
	m.Current().Page.Items = []media.Item{{ID: "lib", CollectionType: "movies", LibraryViews: []string{media.FolderListing}}}
	m.Apply(*m.Key(control.Open), windowPage(0, 140), nil)
	m.Apply(*m.Load(PageSize), windowPage(PageSize, 140), nil)
	m.selectRow(selected)
	m.Apply(*m.cycleLibraryView(media.FolderListing, time.Time{}), media.Page{}, nil)
	return m, m.cycleLibraryView("items", time.Time{})
}
