package jellyfin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"mistervision/internal/media"
)

func TestMovieFolderViewFollowsServerSetting(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("enabled=%t", enabled), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/UserViews" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, `{"Items":[
					{"Id":"cinema","Type":"CollectionFolder","CollectionType":"movies"},
					{"Id":"grouped","Type":"UserView","CollectionType":"movies"},
					{"Id":"home","Type":"CollectionFolder","CollectionType":"homevideos"},
					{"Id":"shows","Type":"CollectionFolder","CollectionType":"tvshows"},
					{"Id":"music","Type":"CollectionFolder","CollectionType":"music"}`)
				if enabled {
					fmt.Fprint(w, `,{"Id":"folders","Type":"UserView","CollectionType":"folders"}`)
				}
				fmt.Fprint(w, `]}`)
			}))
			defer server.Close()
			client := NewClient(Config{Server: server.URL}, Session{})
			page, err := client.Libraries(t.Context())
			if err != nil || len(page.Items) < 3 {
				t.Fatalf("library list: %+v, %v", page, err)
			}
			for _, item := range page.Items {
				var want []string
				switch item.ID {
				case "shows":
					want = []string{media.LibraryEpisodes}
				case "music":
					want = []string{media.LibraryTracks}
				}
				if enabled && (item.ID == "cinema" || item.ID == "shows" || item.ID == "music") {
					want = append(want, media.FolderListing)
				}
				if !slices.Equal(item.LibraryViews, want) {
					t.Errorf("views for %s = %v, want %v", item.ID, item.LibraryViews, want)
				}
			}
		})
	}
}

func TestMovieFolderListingRequestsImmediateChildren(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/Items" || q.Get("ParentId") != "nested" ||
			q.Get("Recursive") != "false" || q.Has("IncludeItemTypes") ||
			q.Get("EnableUserData") != "true" || q.Get("StartIndex") != "4" || q.Get("Limit") != "2" {
			t.Errorf("folder page request: %s", r.URL)
		}
		fmt.Fprint(w, `{"Items":[
			{"Id":"subfolder","Type":"Folder","IsFolder":true},
			{"Id":"movie","Type":"Movie","Path":"/films/Film {edition-Restored}.mkv","UserData":{"Played":true}}
		],"TotalRecordCount":6}`)
	}))
	defer server.Close()
	client := NewClient(Config{Server: server.URL}, Session{})
	page, err := client.List(t.Context(), Location{Kind: media.FolderListing, ParentID: "nested", Collection: "movies"}, 4, 2)
	if err != nil || len(page.Items) != 2 || !page.Items[0].IsFolder ||
		page.Items[1].Edition != "Restored" || !page.Items[1].UserData.Played ||
		page.TotalRecordCount == nil || *page.TotalRecordCount != 6 {
		t.Fatalf("folder page: %+v, %v", page, err)
	}
}

func TestLibraryViewQueriesRemainScoped(t *testing.T) {
	for _, tc := range []struct{ kind, collection, itemType string }{
		{media.LibraryEpisodes, "tvshows", "Episode"},
		{media.LibraryTracks, "music", "Audio"},
	} {
		query := libraryItemsQuery("viewer", Location{
			Kind: tc.kind, Collection: tc.collection, ParentID: "library",
		}, 64, 64)
		for key, want := range map[string]string{
			"ParentId": "library", "IncludeItemTypes": tc.itemType, "Recursive": "true",
			"EnableUserData": "true", "StartIndex": "64", "Limit": "64",
		} {
			if got := query.Get(key); got != want {
				t.Errorf("%s %s = %q, want %q", tc.kind, key, got, want)
			}
		}
	}
}
