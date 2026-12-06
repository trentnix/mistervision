package browser

import (
	"os"
	"path/filepath"

	"mistervision/internal/input/control"
	"mistervision/internal/serverstate"
)

const (
	byFolder = "Browse by Folder"
	allFiles = "Browse All Files"
)

// atFileLibraryRoot reports a home-video library root in either view.
func (s *browserSession) atFileLibraryRoot() bool {
	v := s.model.Current()
	return len(s.model.Stack) == 2 && s.model.Stack[1].Location.Collection == "homevideos" && v.Detail == nil &&
		(v.Location.Kind == "items" || v.Location.Kind == "library-folders")
}

// fileLibraryShortcut names the view the shortcut switches to.
func (s *browserSession) fileLibraryShortcut() string {
	if !s.atFileLibraryRoot() {
		return ""
	}
	if s.model.Current().Location.Kind == "library-folders" {
		return allFiles
	}
	return byFolder
}

// handleFileLibraryKey accepts both face-button actions. Options has no other
// use here, and Nintendo-labeled pads in Xbox mode swap the printed X and Y.
func (s *browserSession) handleFileLibraryKey(key control.Action) bool {
	if key != control.MusicBrowse && key != control.Options {
		return false
	}
	if !s.atFileLibraryRoot() || s.model.switchingView() {
		return false
	}
	s.switchFileView(s.model.Current().Location.Kind == "library-folders")
	return true
}

// switchFileView keeps the current rows visible until the other view loads.
func (s *browserSession) switchFileView(all bool) {
	kind := "library-folders"
	if all {
		kind = "items"
	}
	s.model.allFilesView = all
	req := s.model.Load(0)
	req.Location.Kind = kind
	s.model.viewSwitchGeneration = req.Generation
	if dir := s.config.StateDir; dir != "" {
		if err := serverstate.WriteFile(filepath.Join(dir, "files-browse-view"), []byte(kind)); err != nil {
			s.model.Notice = messageFileViewSaveFailed
		}
	}
	s.load(req)
}

// restoreFileView defaults to folders when no choice has been saved.
func (s *browserSession) restoreFileView() {
	if s.config.StateDir != "" {
		data, _ := os.ReadFile(filepath.Join(s.config.StateDir, "files-browse-view"))
		s.model.allFilesView = string(data) == "items"
	}
}
