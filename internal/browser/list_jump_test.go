package browser

import (
	"context"
	"strconv"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

func listJumpSession(t *testing.T, kind, collection string) *browserSession {
	t.Helper()
	s := testSession(t)
	s.controller.running = false
	loc := media.Location{Kind: kind, Collection: collection, ParentID: "library"}
	items := make([]media.Item, 48)
	for row := range items {
		items[row].Name = [...]string{"Alpha", "Beta", "Delta", "Delta"}[row/12]
	}
	s.model.Stack = append(s.model.Stack, View{Location: loc, Page: media.Page{Items: items}})
	s.listJump.index = &listJumpIndex{
		location: loc, cancel: func() {}, ready: true, data: indexListItems(t, items),
	}
	return s
}

func indexListItems(t *testing.T, items []media.Item) media.ListIndex {
	t.Helper()
	index, err := media.CollectListIndex(t.Context(), func(int) ([]string, bool, error) {
		return media.ListNames(items), false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestListJumpPagesThenFreezesAndCommits(t *testing.T) {
	for _, tc := range []struct{ kind, collection string }{
		{"items", "music"}, {"library-albums", "music"}, {"items", "movies"}, {"items", "tvshows"},
		{"episodes", "tvshows"}, {"album-tracks", "music"}, {"items", "photos"}, {"playlist", ""},
	} {
		t.Run(tc.kind+"/"+tc.collection, func(t *testing.T) {
			s := listJumpSession(t, tc.kind, tc.collection)
			start := time.Now()
			send := func(key control.Action, release bool, elapsed time.Duration) {
				t.Helper()
				s.handleInput(control.Event{Action: key, Released: release}, start.Add(elapsed))
			}
			right := control.Next
			send(right, false, 0)
			send(right, true, time.Millisecond)
			if v := s.model.Current(); v.Selected != 6 || s.listJump.visible {
				t.Fatalf("tap selected %d, picker visible %t", v.Selected, s.listJump.visible)
			}

			send(right, false, 100*time.Millisecond)
			send(right.Repeat(), false, 600*time.Millisecond)
			if v := s.model.Current(); v.Selected != 18 || s.listJump.visible {
				t.Fatalf("ordinary hold selected %d, picker visible %t", v.Selected, s.listJump.visible)
			}
			activate := 100*time.Millisecond + listJumpDelay
			send(right.Repeat(), false, activate)
			if v := s.model.Current(); v.Selected != 18 || s.listJump.letter() != "B" {
				t.Fatalf("picker opened on %q at row %d", s.listJump.letter(), v.Selected)
			}
			send(right.Repeat(), false, activate+listJumpStep-time.Millisecond)
			if s.listJump.letter() != "B" {
				t.Fatal("picker advanced before its repeat interval")
			}
			send(right.Repeat(), false, activate+listJumpStep)
			send(right.Repeat(), false, activate+2*listJumpStep)
			send(right, true, activate+2*listJumpStep+time.Millisecond)
			if v := s.model.Current(); v.Selected != 24 || s.listJump.visible {
				t.Fatalf("release selected %d, picker visible %t", v.Selected, s.listJump.visible)
			}

			leftStart := activate + time.Second
			send(control.Previous, false, leftStart)
			send(control.Previous.Repeat(), false, leftStart+listJumpDelay)
			if s.listJump.letter() != "B" {
				t.Fatalf("left hold opened on %q", s.listJump.letter())
			}
			send(control.Previous.Repeat(), false, leftStart+listJumpDelay+listJumpStep)
			send(control.Previous, true, leftStart+listJumpDelay+2*listJumpStep)
			if v := s.model.Current(); v.Selected != 0 || s.listJump.visible {
				t.Fatalf("left release selected %d, picker visible %t", v.Selected, s.listJump.visible)
			}
		})
	}
}

func TestListJumpLoadsDestinationPage(t *testing.T) {
	s := listJumpSession(t, "items", "movies")
	v := s.model.Current()
	total := 146
	v.Page.TotalRecordCount = &total
	s.client = listJumpServer{}
	ctx, cancel := context.WithTimeout(s.ctx, time.Second)
	defer cancel()
	s.ctx = ctx
	s.jumpToListRow(117)
	if v.Target != 117 || v.PendingStart != 64 || !v.Loading {
		t.Fatalf("jump did not retain the target: %+v", v)
	}
	select {
	case result := <-s.events:
		if !result.apply(s) || v.Start+v.Selected != 117 {
			t.Fatalf("page did not restore the target: %+v", v)
		}
	case <-ctx.Done():
		t.Fatal("target page did not load")
	}
}

type listJumpServer struct{ media.Server }

func (listJumpServer) List(_ context.Context, _ media.Location, _, limit int) (media.Page, error) {
	total := 146
	return media.Page{Items: make([]media.Item, limit), TotalRecordCount: &total}, nil
}

func TestListJumpIgnoresCarouselAndTerminalPresses(t *testing.T) {
	s := listJumpSession(t, "items", "movies")
	start := time.Now()
	for i := range 3 {
		s.handleInput(control.Event{Action: control.Next}, start.Add(time.Duration(i)*listJumpDelay))
	}
	if s.listJump.visible || s.model.Current().Selected != 18 {
		t.Fatal("individual terminal presses must remain page actions")
	}
	s.model.Stack = s.model.Stack[:1]
	s.model.Current().Page.Items = make([]media.Item, 48)
	s.handleInput(control.Event{Action: control.Next}, start)
	s.handleInput(control.Event{Action: control.Next.Repeat()}, start.Add(listJumpDelay))
	s.handleInput(control.Event{Action: control.Next, Released: true}, start.Add(2*listJumpDelay))
	if s.listJump.visible || s.model.Current().Selected != 2 {
		t.Fatal("carousel must retain ordinary navigation")
	}
}

type indexedListServer struct {
	media.Server
	requested chan media.Location
	index     media.ListIndex
	err       error
}

func (s indexedListServer) IndexList(_ context.Context, loc media.Location) (media.ListIndex, error) {
	if s.requested != nil {
		s.requested <- loc
	}
	return s.index, s.err
}

func TestListJumpIndexesOnlyAfterDirectionalRepeat(t *testing.T) {
	s := listJumpSession(t, "items", "tvshows")
	s.ctx = t.Context()
	s.listJump.index = nil
	requests := make(chan media.Location, 1)
	s.client = indexedListServer{requested: requests}
	now := time.Now()
	s.handleInput(control.Event{Action: control.Next}, now)
	if s.listJump.index != nil {
		t.Fatal("paging started a library index")
	}
	s.handleInput(control.Event{Action: control.Next.Repeat()}, now.Add(500*time.Millisecond))
	select {
	case loc := <-requests:
		if loc != s.model.Current().Location {
			t.Fatalf("indexed wrong list: %+v", loc)
		}
	case <-time.After(time.Second):
		t.Fatal("holding did not start indexing")
	}
}

func TestListJumpReindexesContinueAfterSameCountRefresh(t *testing.T) {
	s := listJumpSession(t, "continue", "")
	s.ctx = t.Context()
	v := s.model.Current()
	for row := range v.Page.Items {
		v.Page.Items[row].ID = strconv.Itoa(row)
	}
	old := s.listJump.index
	s.listJump.key = control.Next
	s.listJump.visible = true
	s.listJump.choose(0, time.Now())
	s.home.items = append([]media.Item(nil), v.Page.Items...)
	s.home.items[0], s.home.items[12] = s.home.items[12], s.home.items[0]
	s.syncHomeViews()

	if s.listJump.index != nil || s.listJump.visible {
		t.Fatal("a same-count refresh left the old index or picker open")
	}
	if (listJumpResult{index: old, data: old.data}).apply(s) {
		t.Fatal("a late index result changed the refreshed view")
	}
	s.handleInput(control.Event{Action: control.Next, Released: true}, time.Now())
	if v.Item().ID != "0" {
		t.Fatal("release moved away from the refreshed selection")
	}

	s.prepareListJump()
	applyListIndexResult(t, s)
	if s.listJump.index == nil || !s.listJump.index.ready {
		t.Fatal("the refreshed list did not build a new index")
	}
	index := s.listJump.index.data
	alpha := index.Initials[index.Choice(12)]
	if alpha.Letter != "A" || alpha.Row != 1 {
		t.Fatalf("refreshed index resolved Alpha to %+v", alpha)
	}
}

func TestListJumpOpensOnSelectedInitialInPlaylistOrder(t *testing.T) {
	s := listJumpSession(t, "playlist", "")
	v := s.model.Current()
	v.Page.Items[0].Name = "Alpha"
	v.Page.Items[6].Name = "Beta"
	v.Page.Items[12].Name = "Another Alpha"
	s.listJump.index.data = indexListItems(t, v.Page.Items)
	v.Selected, v.Target = 6, 6
	now := time.Now()
	s.handleInput(control.Event{Action: control.Next}, now) // Page to Another Alpha.
	s.handleInput(control.Event{Action: control.Next.Repeat()}, now.Add(listJumpDelay))
	if got := s.listJump.letter(); got != "A" || v.Selected != 12 {
		t.Fatalf("picker opened on %q at row %d", got, v.Selected)
	}
	s.handleInput(control.Event{Action: control.Next, Released: true}, now.Add(listJumpDelay+time.Millisecond))
	if v.Selected != 0 {
		t.Fatalf("release selected row %d, want the first A", v.Selected)
	}
}

func TestListJumpRetriesOnNewHoldAfterIndexFailure(t *testing.T) {
	s := listJumpSession(t, "items", "movies")
	s.ctx = t.Context()
	index := s.listJump.index.data
	s.listJump.index = nil
	s.client = indexedListServer{err: media.ErrUnavailable}
	now := time.Now()
	next := control.Event{Action: control.Next}
	repeat := control.Event{Action: control.Next.Repeat()}
	release := control.Event{Action: control.Next, Released: true}
	s.handleInput(next, now)
	s.handleInput(repeat, now.Add(listJumpDelay))
	if s.listJump.letter() != "…" || !applyListIndexResult(t, s) {
		t.Fatal("failing index did not clear the visible picker")
	}
	s.handleInput(repeat, now.Add(listJumpDelay+listJumpStep))
	if v := s.model.Current(); v.Selected != 12 || s.listJump.index != nil {
		t.Fatalf("same hold should page after failure, got row %d and index %p", v.Selected, s.listJump.index)
	}
	s.handleInput(release, now.Add(2*listJumpDelay))
	s.client = indexedListServer{index: index}
	s.handleInput(next, now.Add(3*listJumpDelay))
	s.handleInput(repeat, now.Add(4*listJumpDelay))
	applyListIndexResult(t, s)
	if got := s.listJump.letter(); got != "B" {
		t.Fatalf("fresh hold after failure opened on %q", got)
	}
}

func applyListIndexResult(t *testing.T, s *browserSession) bool {
	t.Helper()
	select {
	case result := <-s.events:
		if _, ok := result.(listJumpResult); !ok {
			t.Fatalf("got %T, want the list index result", result)
		}
		return result.apply(s)
	case <-time.After(time.Second):
		t.Fatal("list indexing did not finish")
		return false
	}
}

func TestListJumpDiscardsIndexWhenCurrentListChanges(t *testing.T) {
	for _, change := range []string{"leave list", "row count changes"} {
		t.Run(change, func(t *testing.T) {
			s := listJumpSession(t, "items", "movies")
			if !s.listJump.index.matches(s.model.Current()) {
				t.Fatal("index did not match the original list")
			}
			s.listJump.visible = true
			s.listJump.choose(0, time.Now())
			switch change {
			case "leave list":
				s.model.ReturnToParent()
			case "row count changes":
				total := 47
				s.model.Current().Page.TotalRecordCount = &total
			}
			if !s.reconcileListJump() || s.listJump.index != nil || s.listJump.visible {
				t.Fatal("changed list left its old index or picker active")
			}
		})
	}
}

func TestListJumpUsesRenderedSeriesNameInContinueWatching(t *testing.T) {
	s := listJumpSession(t, "continue", "")
	s.ctx = t.Context()
	s.listJump.index = nil
	v := s.model.Current()
	v.Page.Items[3] = media.Item{
		Name: "The Night of No Tomorrow", Type: "Episode",
		SeriesName: "Dungeons and Dragons", ContinueAction: "resume",
	}
	s.prepareListJump()
	applyListIndexResult(t, s)
	index := s.listJump.index.data
	if initial := index.Initials[index.Choice(3)]; initial.Letter != "D" || initial.Row != 3 {
		t.Fatalf("Continue Watching episode indexed under %+v, want D at row 3", initial)
	}
}

func TestListJumpKeepsPickerThroughUnchangedContinueRefresh(t *testing.T) {
	s := listJumpSession(t, "continue", "")
	v := s.model.Current()
	s.home.items = append([]media.Item(nil), v.Page.Items...)
	s.home.items[0].UserData.PlaybackPositionTicks = 10000000
	s.listJump.visible = true
	index := s.listJump.index
	s.listJump.choose(0, time.Now())

	s.syncHomeViews()
	if s.listJump.index != index || s.listJump.letter() != "A" {
		t.Fatal("refreshing only the playback position dismissed the picker")
	}
	if v.Page.Items[0].UserData.PlaybackPositionTicks != 10000000 {
		t.Fatal("refresh did not update Continue Watching")
	}
}

func TestListJumpInvalidatesChangedServerRowsWithSameTotal(t *testing.T) {
	s := listJumpSession(t, "items", "movies")
	v := s.model.Current()
	count := len(v.Page.Items)
	v.Page.TotalRecordCount = &count
	changed := append([]media.Item(nil), v.Page.Items...)
	changed[0].Name = "Bravo"
	req := s.model.Load(0)
	s.handlePage(pageResult{request: *req, page: media.Page{Items: changed, TotalRecordCount: &count}})
	if v.Page.Items[0].Name != "Bravo" || s.listJump.index != nil {
		t.Fatal("replacing a row without changing the total must invalidate its letter index")
	}
}

func TestListJumpKeepsIndexWhenAWindowAddsAdjacentRows(t *testing.T) {
	s := listJumpSession(t, "items", "movies")
	before := *s.model.Current()
	first := PageSize
	before.Start = first
	extra := make([]media.Item, first)
	after := before
	after.Start = 0
	after.Page.Items = append(extra, before.Page.Items...)
	index := s.listJump.index

	s.listJump.checkPage(&before, &after)
	if s.listJump.index != index {
		t.Fatal("adjacent rows invalidated an index whose retained rows stayed the same")
	}
}
