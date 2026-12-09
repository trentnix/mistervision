package browser

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

type testChannelFavorites struct {
	media.Server
	lineup          []media.Item
	err, refreshErr error
	writes          []bool
}

func (c *testChannelFavorites) SetChannelFavorite(_ context.Context, id string, favorite bool) error {
	c.writes = append(c.writes, favorite)
	if c.err != nil {
		return c.err
	}
	index := slices.IndexFunc(c.lineup, func(item media.Item) bool { return item.ID == id })
	if index < 0 {
		return media.ErrNotFound
	}
	item := c.lineup[index]
	item.UserData.IsFavorite = favorite
	c.lineup = slices.Delete(c.lineup, index, index+1)
	if favorite {
		c.lineup = slices.Insert(c.lineup, 0, item)
	} else {
		c.lineup = append(c.lineup, item)
	}
	return nil
}

func (c *testChannelFavorites) RefreshLiveChannels(context.Context) ([]media.Item, error) {
	return slices.Clone(c.lineup), c.refreshErr
}

func TestFavoriteToggleKeepsChannelSelectedAcrossPages(t *testing.T) {
	items := make([]media.Item, PageSize+2)
	for i := range items {
		items[i] = media.Item{ID: fmt.Sprint(i), Type: "TvChannel"}
	}
	c := &testChannelFavorites{lineup: slices.Clone(items)}
	s := testSession(t)
	s.ctx, s.client = t.Context(), c
	s.controller.running = false
	view := View{Location: media.Location{Kind: "livetv"}, Start: PageSize, Selected: 1, Page: channelPage(items, PageSize)}
	s.model.Stack = append(s.model.Stack, view)
	id := view.Item().ID
	s.selection.key = id // The same channel remains selected through both saves.
	for _, tc := range []struct {
		action string
		start  int
		want   bool
	}{{addChannelFavorite, 0, true}, {removeChannelFavorite, PageSize, false}} {
		if s.channelFavoriteAction() != tc.action || !s.dispatchKey(control.Options) {
			t.Fatalf("could not invoke %q", tc.action)
		}
		if s.dispatchKey(control.Options.Repeat()) || s.dispatchKey(control.Options) {
			t.Fatal("favorite toggled again while saving")
		}
		if !s.handleResult(receiveOptionsResult(t, s)) {
			t.Fatal("favorite save did not redraw the list")
		}
		v := s.model.Current()
		if v.Item() == nil || v.Item().ID != id || v.Item().UserData.IsFavorite != tc.want || v.Start != tc.start {
			t.Fatalf("favorite update lost the selected channel: start=%d, item=%+v", v.Start, v.Item())
		}
	}
	if !slices.Equal(c.writes, []bool{true, false}) {
		t.Fatalf("favorite writes = %v", c.writes)
	}
}

func TestFavoriteToggleKeepsStarWhenSaveFails(t *testing.T) {
	c := &testChannelFavorites{err: errors.New("save failed")}
	s := testSession(t)
	s.ctx, s.client = t.Context(), c
	s.controller.running = false
	items := []media.Item{{ID: "channel", Type: "TvChannel"}}
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "livetv"}, Page: channelPage(items, 0)})
	if !s.dispatchKey(control.Options) || !s.handleResult(receiveOptionsResult(t, s)) {
		t.Fatal("failed save did not produce feedback")
	}
	if s.model.Current().Item().UserData.IsFavorite || s.channelFavoriteAction() != addChannelFavorite || s.message.Text == "" {
		t.Fatal("failed save changed the star or blocked retry")
	}
}

func TestFavoriteToggleLetsViewerTuneDuringSave(t *testing.T) {
	items := []media.Item{{ID: "first", Type: "TvChannel"}, {ID: "second", Type: "TvChannel"}}
	c := &testChannelFavorites{lineup: slices.Clone(items)}
	s := testSession(t)
	s.ctx, s.client = t.Context(), c
	s.controller.running = false
	view := View{Location: media.Location{Kind: "livetv"}, Selected: 1, Page: channelPage(items, 0)}
	s.model.Stack = append(s.model.Stack, view)
	if !s.dispatchKey(control.Options) {
		t.Fatal("could not start favorite save")
	}
	s.dispatchKey(control.Open)
	if !s.controller.running || s.controller.item.ID != "second" {
		t.Fatal("favorite save prevented tuning the selected channel")
	}
	generation := s.model.Generation
	s.handleResult(receiveOptionsResult(t, s))
	if !s.controller.running || s.controller.item.ID != "second" || s.model.Generation != generation {
		t.Fatal("favorite result interrupted playback")
	}
	s.model.ReturnToParent()
	v := s.model.Current()
	if v.Selected != 0 || v.Item().ID != "second" || !v.Item().UserData.IsFavorite {
		t.Fatal("returning to the channel list lost the new favorite or selection")
	}
}

func TestFavoriteToggleKeepsPagedChannelsWhenRefreshFails(t *testing.T) {
	items := []media.Item{{ID: "first", Type: "TvChannel"}, {ID: "second", Type: "TvChannel"}}
	c := &testChannelFavorites{lineup: slices.Clone(items), refreshErr: media.ErrUnavailable}
	s := testSession(t)
	s.ctx, s.client = t.Context(), c
	s.controller.running = false
	view := View{Location: media.Location{Kind: "livetv"}, Start: PageSize, Page: media.Page{Items: items}}
	s.model.Stack = append(s.model.Stack, view)
	if !s.dispatchKey(control.Options) || !s.handleResult(receiveOptionsResult(t, s)) {
		t.Fatal("favorite did not finish")
	}
	v := s.model.Current()
	if v.Start != PageSize || len(v.Page.Items) != 2 || v.Item().ID != "first" || !v.Item().UserData.IsFavorite {
		t.Fatal("failed refresh lost the paged view or favorite flag")
	}
	if items[0].UserData.IsFavorite || s.message.Text != messageLineupFailed {
		t.Fatal("fallback mutated a published page or omitted feedback")
	}
}
