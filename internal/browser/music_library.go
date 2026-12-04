package browser

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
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

const (
	repeatMusic  = "Repeat"
	shuffleMusic = "Shuffle"
	byAlbums     = "Browse by Album"
	byArtists    = "Browse by Artist"
	playAlbum    = "Play Album"
)

// musicShortcut names the direct action for the current library depth. At the
// root the action always switches views, even when an album row is selected.
func (s *browserSession) musicShortcut() string {
	if !s.inMusicLibrary() || s.model.Current().Detail != nil {
		return ""
	}
	v := s.model.Current()
	if len(s.model.Stack) == 2 {
		if v.Location.Kind == "library-albums" {
			return byArtists
		}
		return byAlbums
	}
	if item := v.Item(); item != nil && (item.Type == "MusicAlbum" || v.Location.Kind == "album-tracks") {
		return playAlbum
	}
	return ""
}

func (s *browserSession) handleMusicLibraryKey(key control.Action) bool {
	if !s.inMusicLibrary() || s.model.Current().Detail != nil {
		return false
	}
	if key == control.MusicBrowse || (key == control.Options && s.controls.Name(control.MusicBrowse) == "") {
		switch action := s.musicShortcut(); action {
		case byArtists, byAlbums:
			s.switchMusicView(action == byAlbums)
			return true
		case playAlbum:
			s.loadAlbum()
			return true
		}
	}
	return false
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
	return ok && parent.Location.Kind == "album-tracks" && (s.controller.item.AlbumID == "" || s.controller.item.AlbumID == parent.Location.ParentID) && s.model.MusicQueueActive() && s.controller.running && !s.controller.stoppedByUser && !s.media.pending && !s.playbackQueue.switching && s.hasPlaybackSettings()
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

func (s *browserSession) switchMusicView(albums bool) {
	v := s.model.Current()
	s.requests.cancel()
	loc := v.Location
	s.model.albumView = albums
	loc.Kind = "items"
	if s.model.albumView {
		loc.Kind = "library-albums"
	}
	*v = View{Title: v.Title, Location: loc}
	if dir := s.config.StateDir; dir != "" {
		if err := serverstate.WriteFile(filepath.Join(dir, "music-browse-view"), []byte(loc.Kind)); err != nil {
			s.model.Notice = messageMusicViewSaveFailed
		}
	}
	s.selection.key = ""
	s.loadSelection()
	s.load(s.model.Load(0))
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
	ctx, gen, conn := s.optionsRequest(messageQueueLoading)
	client := s.client
	go func() {
		items, err := client.AudioQueue(ctx, loc)
		if err == nil && len(items) == 0 {
			err = errors.New("empty album")
		}
		s.send(s.ctx, albumTracksResult{gen, conn, items, err})
	}()
}

type albumTracksResult struct {
	generation, connection int
	items                  []media.Item
	err                    error
}

func (r albumTracksResult) apply(s *browserSession) bool {
	o := &s.options
	if o.page != musicAlbumLookup || !o.visible || o.generation != r.generation || r.connection != s.connection.generation {
		return false
	}
	if r.err != nil {
		o.close()
		s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: playAlbum, Text: requestFailure(messageQueueOptionsFailed, r.err), Until: time.Now().Add(6 * time.Second)}}
		if errors.Is(r.err, media.ErrUnauthorized) {
			s.requireSignIn(r.err)
		}
		return true
	}
	o.close()
	// Play Album can start on the album index. Retain its track list beneath the player.
	if v := s.model.Current(); v.Location.Kind != "album-tracks" {
		if album := v.Item(); album != nil && album.Type == "MusicAlbum" {
			total := len(r.items)
			s.model.Stack = append(s.model.Stack, View{Title: v.Title + " / " + album.Name, Location: media.Location{Kind: "album-tracks", ParentID: album.ID, Collection: "music"}, Page: media.Page{Items: r.items, TotalRecordCount: &total}})
		}
	}
	var start int64
	s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow, Position: &start}, r.items)
	return true
}

func (s *browserSession) restoreMusicView() {
	if s.config.StateDir != "" {
		data, _ := os.ReadFile(filepath.Join(s.config.StateDir, "music-browse-view"))
		s.model.albumView = string(data) == "library-albums"
	}
}
