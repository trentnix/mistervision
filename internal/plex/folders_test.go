package plex

import (
	"fmt"
	"net/http"
	"testing"

	"mistervision/internal/media"
)

func TestFolderListingFollowsSectionScopedChildren(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/sections/4/folder" {
			t.Errorf("folder listing path: %s", r.URL.Path)
		}
		q := r.URL.Query()
		switch q.Get("parent") {
		case "":
			if q.Get("X-Plex-Container-Start") != "1" || q.Get("X-Plex-Container-Size") != "2" {
				t.Errorf("missing folder paging: %s", r.URL)
			}
			fmt.Fprint(w, `{"MediaContainer":{"offset":1,"totalSize":3,"Metadata":[
				{"title":"Workshop","key":"/library/sections/4/folder?parent=7"},
				{"title":"Root clip","ratingKey":"14","type":"movie"}
			]}}`)
		case "7":
			fmt.Fprint(w, `{"MediaContainer":{"totalSize":1,"Directory":[
				{"title":"Drafts","key":"/library/sections/4/folder?parent=9"}
			]}}`)
		case "9":
			fmt.Fprint(w, `{"MediaContainer":{"totalSize":1,"Metadata":[
				{"title":"A clip","ratingKey":"81","type":"movie","editionTitle":"Restored"}
			]}}`)
		default:
			t.Errorf("unexpected folder request: %s", r.URL)
		}
	})
	loc := media.Location{Kind: media.FolderListing, ParentID: "library:4"}
	page, err := client.List(t.Context(), loc, 1, 2)
	if err != nil || len(page.Items) != 2 || page.TotalRecordCount == nil ||
		*page.TotalRecordCount != 3 || page.Items[1].ID != "14" {
		t.Fatalf("root folder page: %+v, %v", page, err)
	}
	for _, name := range []string{"Workshop", "Drafts"} {
		item := page.Items[0]
		if item.Name != name || item.Type != "Folder" || !item.IsFolder {
			t.Fatalf("folder row: %+v", item)
		}
		loc.ParentID = item.ID
		page, err = client.List(t.Context(), loc, 0, 64)
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("children of %s: %+v, %v", name, page, err)
		}
	}
	if item := page.Items[0]; item.ID != "81" || item.Edition != "Restored" || item.IsFolder {
		t.Fatalf("movie in nested folder: %+v", item)
	}
}

func TestPlexFolderReferencesMustStayInSection(t *testing.T) {
	for _, key := range []string{
		"https://other.invalid/library/sections/4/folder?parent=7",
		"/library/sections/5/folder?parent=7",
		"/library/sections/4/folder?parent=7&token=extra",
	} {
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"title":"Folder","key":%q}]}}`, key)
		})
		if _, err := client.List(t.Context(), media.Location{Kind: media.FolderListing, ParentID: "library:4"}, 0, 64); err == nil {
			t.Errorf("accepted folder reference %q", key)
		}
	}
}

func TestLibraryViewQueriesRemainScoped(t *testing.T) {
	for kind, itemType := range map[string]string{
		media.LibrarySeasons: "3", media.LibraryEpisodes: "4", media.LibraryTracks: "10",
	} {
		t.Run(kind, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/library/sections/4/all" || q.Get("type") != itemType ||
					q.Get("X-Plex-Container-Start") != "64" || q.Get("X-Plex-Container-Size") != "64" {
					t.Errorf("wrong view query: %s", r.URL)
				}
				fmt.Fprint(w, "{\"MediaContainer\":{\"offset\":64,\"totalSize\":64}}")
			})
			_, err := client.List(t.Context(), media.Location{Kind: kind, ParentID: "library:4"}, 64, 64)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
