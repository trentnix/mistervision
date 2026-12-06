package browser

import (
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

func TestFileLibraryOpensByFolderAndRemembersAllFiles(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.config.StateDir = t.TempDir()
	s.model.Current().Page.Items = []media.Item{{ID: "videos", Name: "Videos", CollectionType: "homevideos"}}
	if req := s.model.Key(control.Open); req.Location.Kind != "library-folders" || req.Location.ParentID != "videos" {
		t.Fatalf("home videos did not open by folder: %+v", req.Location)
	}
	if s.fileLibraryShortcut() != allFiles {
		t.Fatal("missing all-files shortcut")
	}
	s.client = musicListServer{}
	v := s.model.Current()
	v.Page.Items = []media.Item{{ID: "Anime", Type: "Folder", IsFolder: true}}
	s.dispatchKey(control.MusicBrowse)
	result := receiveOptionsResult(t, s).(pageResult)
	if result.request.Location.Kind != "items" || !s.model.allFilesView || v.Location.Kind != "library-folders" {
		t.Fatal("all-files request replaced the folder view early")
	}
	result.page.Items = []media.Item{{ID: "file", Type: "Video"}}
	s.client = nil
	if !result.apply(s) || v.Location.Kind != "items" || s.fileLibraryShortcut() != byFolder {
		t.Fatal("all-files results did not switch the view")
	}
	// Subfolders keep their normal listing and offer no switch.
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "items", ParentID: "Anime", Collection: "homevideos"}})
	if s.fileLibraryShortcut() != "" {
		t.Fatal("shortcut offered below the library root")
	}
	s.model = New()
	s.restoreFileView()
	s.model.Current().Page.Items = []media.Item{{ID: "videos", CollectionType: "homevideos"}}
	if req := s.model.Key(control.Open); req.Location.Kind != "items" {
		t.Fatal("saved all-files view was not restored")
	}
}

func TestFileLibraryShortcutOnlyForHomeVideos(t *testing.T) {
	for _, collection := range []string{"movies", "mixed", "music"} {
		s := testSession(t)
		s.controller.running = false
		s.model.Current().Page.Items = []media.Item{{ID: "lib", CollectionType: collection}}
		s.model.Key(control.Open)
		if s.fileLibraryShortcut() != "" || s.model.Current().Location.Kind == "library-folders" {
			t.Fatalf("%s offered folder browsing", collection)
		}
	}
}

// Nintendo-labeled pads in Xbox mode send Options for the printed Y button.
func TestFileLibraryOptionsAlsoSwitchesView(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.controls = control.Labels{control.MusicBrowse: "Y", control.Options: "X"}
	s.model.Current().Page.Items = []media.Item{{ID: "videos", CollectionType: "homevideos"}}
	s.model.Key(control.Open)
	s.client = musicListServer{}
	s.dispatchKey(control.Options)
	if result := receiveOptionsResult(t, s).(pageResult); result.request.Location.Kind != "items" {
		t.Fatalf("Options did not request all files: %+v", result.request.Location)
	}
}
