package browser

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

func TestReauthenticationRejectsOldListings(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{{"page", nil}, {"authorization error", media.ErrUnauthorized}} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSession(t)
			ctx, cancel := context.WithCancel(context.Background())
			s.ctx = ctx
			t.Cleanup(func() { cancel(); s.connection.close() })
			s.client = switchServer{id: "old"}
			s.config.Connector = switchConnector{server: switchServer{id: "new"}}
			s.connection.config = s.config
			old := pageResult{connectionGeneration: s.connection.generation, request: *s.model.Load(0), err: tc.err}
			s.authenticate()
			if s.handlePage(old) {
				t.Fatal("old listing changed setup while reauthenticating")
			}
			var auth authResult
			select {
			case result := <-s.events:
				var ok bool
				auth, ok = result.(authResult)
				if !ok || auth.err != nil {
					t.Fatalf("authentication failed: %T", result)
				}
			case <-time.After(time.Second):
				t.Fatal("authentication did not finish")
			}
			s.handleAuth(auth)
			if old.request.Generation != s.model.Generation {
				t.Fatal("fixture did not reproduce reused navigation generation")
			}
			if s.handlePage(old) || s.setup.Kind != rendering.SetupHidden {
				t.Fatal("old listing replaced authenticated screen")
			}
			s.home.loaded = true // Keep the empty current listing free of the Continue placeholder.
			for {
				select {
				case result := <-s.events:
					if page, ok := result.(pageResult); ok {
						if page.connectionGeneration != s.connection.generation || !s.handlePage(page) {
							t.Fatal("current connection's listing was rejected")
						}
						return
					}
				case <-time.After(time.Second):
					t.Fatal("current listing did not finish")
				}
			}
		})
	}
}

type testLiveLineupServer struct {
	media.Server
	next  []media.Item
	calls int
}

func (c *testLiveLineupServer) LiveChannels(context.Context) ([]media.Item, error) {
	c.calls++
	return slices.Clone(c.next), nil
}

func (c *testLiveLineupServer) List(context.Context, media.Location, int, int) (media.Page, error) {
	return media.Page{}, errors.New("expected local paging of the live lineup")
}

func TestLiveLineupKeepsItsOrderUntilReopened(t *testing.T) {
	lineup := make([]media.Item, 4*PageSize)
	for i := range lineup {
		name := "Alpha"
		if i == 2*PageSize {
			name = "Bravo"
		}
		lineup[i] = media.Item{ID: fmt.Sprint(i), Name: name, Type: "TvChannel"}
	}
	c := &testLiveLineupServer{next: lineup}
	s := testSession(t)
	s.ctx = t.Context()
	s.client = c
	open := func() *Request {
		return s.model.push(View{Location: media.Location{Kind: "livetv"}})
	}
	load := func(req *Request, want []media.Item, selected int) {
		t.Helper()
		if req == nil {
			t.Fatal("expected a page request")
		}
		// This test exercises list state without fetching selected-channel artwork.
		s.selection.key = want[selected].ID
		s.load(req)
		result := receiveOptionsResult(t, s).(pageResult)
		if result.err != nil || !s.handlePage(result) {
			t.Fatalf("page %d failed: %v", req.Start, result.err)
		}
		v := s.model.Current()
		if v.Item() == nil || v.Item().ID != want[selected].ID || v.Page.TotalRecordCount == nil || *v.Page.TotalRecordCount != len(want) {
			t.Fatalf("page %d lost its selection or total", req.Start)
		}
		if len(v.Page.Items) > 3*PageSize {
			t.Fatalf("guide window grew to %d channels", len(v.Page.Items))
		}
		for i, item := range v.Page.Items {
			if item.ID != want[v.Start+i].ID {
				t.Fatalf("channel at row %d is %s, want %s", v.Start+i, item.ID, want[v.Start+i].ID)
			}
		}
	}
	load(open(), lineup, 0)
	for _, row := range []int{PageSize, 2 * PageSize, 3 * PageSize} {
		load(s.model.selectRow(row), lineup, row)
	}
	if s.model.Current().Start == 0 {
		t.Fatal("fixture did not evict the first channel page")
	}
	// Rearrange the server's favorites while later pages are still visible.
	c.next = slices.Clone(lineup)
	favorite := c.next[2*PageSize]
	copy(c.next[1:], c.next[:2*PageSize])
	c.next[0] = favorite
	for _, row := range []int{PageSize, 0} {
		load(s.model.selectRow(row), lineup, row)
	}
	s.prepareListJump()
	s.handleResult(receiveOptionsResult(t, s))
	if s.listJump.index == nil || !s.listJump.index.ready {
		t.Fatal("letter index was not accepted")
	}
	if index := s.listJump.index.data; index.Rows() != len(lineup) || len(index.Initials) != 2 || index.Initials[1].Row != 2*PageSize {
		t.Fatalf("letter index does not use the open lineup: %+v", index.Initials)
	}
	if c.calls != 1 {
		t.Fatalf("lineup fetched %d times while paging and indexing", c.calls)
	}
	s.model.Key(control.Back)
	load(open(), c.next, 0)
	if c.calls != 2 {
		t.Fatalf("lineup was not refreshed on reopen, calls = %d", c.calls)
	}
}
