package browser

import (
	"os"
	"path/filepath"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/serverstate"
)

type musicMenuPage uint8

const (
	musicPlayerMenu musicMenuPage = iota
	musicReturnToAlbum
	musicAlbumLookup
)

func (s *browserSession) inMusicLibrary() bool {
	return len(s.model.Stack) >= 2 && s.model.Stack[1].Location.Collection == "music"
}

func (s *browserSession) atMusicLibraryRoot() bool {
	v := s.model.Current()
	return len(s.model.Stack) == 2 && s.inMusicLibrary() && v.Detail == nil &&
		(v.Location.Kind == "items" || v.Location.Kind == "library-albums")
}

const (
	repeatMusic  = "Repeat"
	shuffleMusic = "Shuffle"
	byAlbums     = "Browse by Album"
	byArtists    = "Browse by Artist"
	playAlbum    = "Play Album"
)

type musicLibraryAction uint8

const (
	noMusicAction musicLibraryAction = iota
	browseAlbums
	browseArtists
	playCurrentAlbum
)

func (a musicLibraryAction) label() string {
	switch a {
	case browseAlbums:
		return byAlbums
	case browseArtists:
		return byArtists
	case playCurrentAlbum:
		return playAlbum
	default:
		return ""
	}
}

// musicAction selects the shortcut by view. At the library root it always
// changes views, even when an album row is selected.
func (s *browserSession) musicAction() musicLibraryAction {
	v := s.model.Current()
	if !s.inMusicLibrary() || v.Detail != nil {
		return noMusicAction
	}
	if s.atMusicLibraryRoot() {
		if v.Location.Kind == "library-albums" {
			return browseArtists
		}
		return browseAlbums
	}
	if item := v.Item(); item != nil && (item.Type == "MusicAlbum" || v.Location.Kind == "album-tracks") {
		return playCurrentAlbum
	}
	return noMusicAction
}

func (s *browserSession) handleMusicLibraryKey(key control.Action) bool {
	if key != "" && key == s.musicGenreBinding() {
		// Opening the picker cancels the current listing request. Wait until
		// the destination view can be restored with Back.
		if s.model.Current().Loading {
			return false
		}
		if s.model.canClearMusicGenre() {
			s.load(s.model.setMusicGenre(media.Item{}))
			s.loadSelection()
		} else {
			s.openMusicGenres()
		}
		return true
	}
	if key != control.MusicBrowse && (key != control.Options || s.controls.Name(control.MusicBrowse) != "") {
		return false
	}
	switch action := s.musicAction(); action {
	case browseArtists, browseAlbums:
		if s.model.switchingMusicView() {
			return false
		}
		s.switchMusicView(action == browseAlbums)
	case playCurrentAlbum:
		s.loadAlbum()
	default:
		return false
	}
	return true
}

// returnToAlbum keeps local album playback running behind its original list.
func (s *browserSession) returnToAlbum() bool {
	if !s.canReturnToAlbum() {
		return false
	}
	if !s.playbackQueue.active {
		s.options.close()
		s.options.visible = true
		s.options.page = musicReturnToAlbum
		s.options.itemID = s.controller.item.ID
		s.ensureMusicQueue()
		if s.options.busy {
			return true
		}
	}
	s.showPlayingAlbum()
	return true
}

func (s *browserSession) canReturnToAlbum() bool {
	parent, ok := s.model.Parent()
	return ok && parent.Location.Kind == "album-tracks" && (s.controller.item.AlbumID == "" || s.controller.item.AlbumID == parent.Location.ParentID) && s.model.MusicQueueActive() && s.controller.running && !s.controller.stoppedByUser && !s.media.pending && !s.playbackQueue.switching
}

func (s *browserSession) showPlayingAlbum() {
	s.options.close()
	s.model.ReturnToParent()
	s.playbackQueue.albumList = true
	s.controller.state.HideControls()
	s.selection.key = ""
	s.loadSelection()
}

// playAlbumRow reopens the current song without seeking, or hands playback to
// the selected occurrence in the existing queue, including a shuffled queue.
func (s *browserSession) playAlbumRow() bool {
	if s.playbackQueue.switching {
		return false
	}
	v := s.model.Current()
	item := v.Item()
	if item == nil || item.Type != "Audio" {
		return false
	}
	q := &s.playbackQueue
	for i := 0; i < q.queue.Len(); i++ {
		entry := q.queue.EntryAt(i)
		if entry.ID != item.ID {
			continue
		}
		if row, ok := q.localRows[entry.Key]; ok && row != v.Start+v.Selected {
			continue
		}
		same := i == q.queue.Index()
		s.reopenAlbumPlayer(*item)
		if !same {
			q.queue.Select(i)
			q.paused = false
			q.start = nil
			s.switchQueueItem()
		}
		return true
	}
	return false
}

func (s *browserSession) reopenAlbumPlayer(item media.Item) {
	s.requests.cancel()
	s.model.Generation++
	s.model.Current().fetching = false
	s.model.Current().Loading = false
	s.model.Stack = append(s.model.Stack, View{Title: item.Name, Detail: &item})
	s.playbackQueue.albumList = false
	s.model.StartMusicQueue()
	s.selection.key = ""
	s.loadSelection()
}

// resumeMusicList restarts a listing interrupted by returning to the player.
func (s *browserSession) resumeMusicList() {
	v := s.model.Current()
	if s.client != nil && s.inMusicLibrary() && v.Detail == nil && len(v.Page.Items) == 0 && v.Page.TotalRecordCount == nil && v.Error == "" {
		s.load(s.model.Load(v.Start))
	}
}

// switchMusicView requests the other mode while retaining the current rows and artwork.
func (s *browserSession) switchMusicView(albums bool) {
	kind := "items"
	if albums {
		kind = "library-albums"
	}
	s.model.albumView = albums
	req := s.model.Load(0)
	req.Location.Kind = kind
	s.model.musicViewGeneration = req.Generation
	if dir := s.config.StateDir; dir != "" {
		if err := serverstate.WriteFile(filepath.Join(dir, "music-browse-view"), []byte(kind)); err != nil {
			s.model.Notice = messageMusicViewSaveFailed
		}
	}
	s.load(req)
}

// loadAlbum resolves the entire album, including tracks beyond the visible page.
func (s *browserSession) loadAlbum() {
	v := s.model.Current()
	loc := v.Location
	if loc.Kind != "album-tracks" {
		item := v.Item()
		if item == nil || item.Type != "MusicAlbum" {
			return
		}
		loc = media.Location{Kind: "album-tracks", Collection: "music", ParentID: item.ID}
	}
	s.options.close()
	s.options.visible = true
	s.options.page = musicAlbumLookup
	s.requestMusicQueue(loc, 0)
}

// startAlbum opens the resolved album at its first occurrence.
func (s *browserSession) startAlbum(queue localMusicQueue) {
	v := s.model.Current()
	if v.Location.Kind != "album-tracks" {
		album := v.Item()
		if album == nil || album.Type != "MusicAlbum" {
			return
		}
		total := len(queue.items)
		s.model.Stack = append(s.model.Stack, View{
			Title:    v.Title + " / " + album.Name,
			Location: media.Location{Kind: "album-tracks", ParentID: album.ID, Collection: "music"},
			Page:     media.Page{Items: queue.items, TotalRecordCount: &total},
		})
	}
	s.openQueueView()
	q := &s.playbackQueue
	q.replaceLocal(queue, 0)
	q.paused = false
	s.startSelectedQueueItem(nil)
}

func (s *browserSession) restoreMusicView() {
	if s.config.StateDir != "" {
		data, _ := os.ReadFile(filepath.Join(s.config.StateDir, "music-browse-view"))
		s.model.albumView = string(data) == "library-albums"
	}
}
