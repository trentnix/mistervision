package jellyfin

import "testing"

func TestHomeVideoFolderViewDropsTypeFilter(t *testing.T) {
	folders := libraryItemsQuery("user", Location{Kind: "library-folders", ParentID: "videos", Collection: "homevideos"}, 0, 50)
	if folders.Has("IncludeItemTypes") || folders.Get("ParentId") != "videos" || folders.Has("Recursive") {
		t.Fatalf("folder view would flatten the library: %v", folders)
	}
	files := libraryItemsQuery("user", Location{Kind: "items", ParentID: "videos", Collection: "homevideos"}, 0, 50)
	if files.Get("IncludeItemTypes") != "Folder,PhotoAlbum,Video,Photo" {
		t.Fatalf("all-files view lost its type filter: %v", files)
	}
}
