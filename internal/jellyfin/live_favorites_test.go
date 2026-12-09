package jellyfin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"mistervision/internal/media"
)

func TestLiveChannelFavoriteUsesActiveUser(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("userId") != "viewer" {
			t.Error("favorite request used the wrong viewer")
		}
		switch r.Method {
		case http.MethodPost, http.MethodDelete:
			if r.URL.EscapedPath() != "/UserFavoriteItems/channel%2Fid" {
				t.Errorf("favorite request path: %s", r.URL.EscapedPath())
			}
		case http.MethodGet:
			q := r.URL.Query()
			if r.URL.Path != "/LiveTv/Channels" || q.Get("Limit") != strconv.Itoa(media.BrowsePageSize) || q.Get("EnableUserData") != "true" ||
				q.Get("EnableFavoriteSorting") != "true" || q.Get("AddCurrentProgram") != "true" {
				t.Errorf("lineup request: %s", r.URL)
			}
			fmt.Fprint(w, `{"Items":[{"Id":"channel/id","UserData":{"IsFavorite":true}}],"TotalRecordCount":1}`)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer server.Close()
	c := NewClient(Config{Server: server.URL}, Session{UserID: "viewer"})
	for _, favorite := range []bool{true, false} {
		if err := c.SetChannelFavorite(t.Context(), "channel/id", favorite); err != nil {
			t.Fatal(err)
		}
	}
	lineup, err := c.RefreshLiveChannels(t.Context())
	if err != nil || len(lineup) != 1 || !lineup[0].UserData.IsFavorite || calls != 3 {
		t.Fatalf("lineup = %v, calls = %d, err = %v", lineup, calls, err)
	}
}

func TestRefreshLiveChannelsReadsBoundedPages(t *testing.T) {
	const total = 2*media.BrowsePageSize + 1
	starts := make(chan int, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		start, _ := strconv.Atoi(q.Get("StartIndex"))
		if r.URL.Path != "/LiveTv/Channels" || q.Get("Limit") != strconv.Itoa(media.BrowsePageSize) {
			t.Errorf("expected a bounded channel page: %s", r.URL)
			http.Error(w, "expected bounded page", http.StatusBadRequest)
			return
		}
		select {
		case starts <- start:
		default:
			t.Error("requested another page after the end of the lineup")
			http.Error(w, "too many pages", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"Items":[`)
		for row := start; row < min(start+media.BrowsePageSize, total); row++ {
			if row != start {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"Id":"channel-%d"}`, row)
		}
		fmt.Fprintf(w, `],"TotalRecordCount":%d}`, total)
	}))
	defer server.Close()
	c := NewClient(Config{Server: server.URL}, Session{UserID: "viewer"})
	lineup, err := c.RefreshLiveChannels(t.Context())
	if err != nil || len(lineup) != total {
		t.Fatalf("lineup length = %d, err = %v", len(lineup), err)
	}
	close(starts)
	page := 0
	for start := range starts {
		if start != page*media.BrowsePageSize {
			t.Fatalf("page %d started at %d", page, start)
		}
		page++
	}
	if page != 3 {
		t.Fatalf("fetched %d pages", page)
	}
}
