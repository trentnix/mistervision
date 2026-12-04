package browser

import (
	"context"
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/remote"
)

// Start through the same album and detail stack used by both providers.
func listeningInLibrary(t *testing.T) *browserSession {
	s := setupMusicSession(t)
	album := s.model.Stack[0]
	album.Location = media.Location{Kind: "album-tracks", ParentID: "album", Collection: "music"}
	root := View{Location: media.Location{Kind: "items", Collection: "music", ParentID: "lib"}}
	s.model.Stack = []View{{Location: media.Location{Kind: "views"}}, root, album, s.model.Stack[1]}
	return s
}

func TestLibraryPlaybackSettings(t *testing.T) {
	s := listeningInLibrary(t)
	id := s.controller.active.id
	s.dispatchKey(control.Select)
	menu := s.optionsPresentation()
	if len(menu.Rows) != 2 || menu.Rows[0] != repeatMusic || menu.Rows[1] != shuffleMusic || menu.Selected != 0 {
		t.Fatalf("unexpected Playback menu: %+v", menu)
	}
	s.dispatchKey(control.Back)
	if s.options.visible || s.controller.active.id != id || !s.controller.running {
		t.Fatal("Back interrupted the current track")
	}
}

func TestAlbumListKeepsPlaybackAndStopsAtBoundary(t *testing.T) {
	s := listeningInLibrary(t)
	id := s.controller.active.id
	s.dispatchKey(control.Back)
	if !s.playbackQueue.albumList || s.model.Current().Detail != nil || s.controller.active.id != id || s.controller.stoppedByUser {
		t.Fatal("Back interrupted album playback")
	}
	s.dispatchKey(control.Open)
	if s.controller.active.id != id || !s.model.MusicQueueActive() || s.playbackQueue.albumList {
		t.Fatal("reopening the playing song restarted it")
	}
	s.dispatchKey(control.Back)
	s.dispatchKey(control.Down)
	if s.model.Current().Selected != 1 || s.controller.item.ID != "first" {
		t.Fatal("scrolling changed playback")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: id})
	if !s.playbackQueue.albumList || s.controller.item.ID != "second" || s.model.Current().Detail != nil {
		t.Fatal("advancement took over album list")
	}
	s.dispatchKey(control.Select)
	if s.optionsPresentation() == nil || len(s.optionsPresentation().Rows) != 2 {
		t.Fatal("missing album playback settings")
	}
	s.dispatchKey(control.Back)
	s.dispatchKey(control.Up)
	s.dispatchKey(control.Open)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	if s.controller.item.ID != "first" || !s.model.MusicQueueActive() {
		t.Fatal("selecting another row did not play that song")
	}
	s.dispatchKey(control.Back)
	s.dispatchKey(control.Back)
	if s.playbackQueue.active || s.playbackQueue.albumList || !s.controller.stoppedByUser || s.model.Current().Location.Kind == "album-tracks" {
		t.Fatal("leaving album did not stop playback")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	if len(s.model.Stack) != 2 {
		t.Fatal("decoder cleanup navigated twice")
	}
}

func TestReturnToPagedAlbumKeepsPlayingOccurrence(t *testing.T) {
	s := listeningInLibrary(t)
	parent := &s.model.Stack[len(s.model.Stack)-2]
	tracks := append([]media.Item{}, parent.Page.Items...)
	tracks = append(tracks, tracks...)
	total := len(tracks)
	parent.Start, parent.Selected, parent.Page = 2, 0, media.Page{Items: tracks[2:], TotalRecordCount: &total}
	s.client = optionsServer{tracks: tracks}
	id := s.controller.active.id
	s.dispatchKey(control.Back)
	result := receiveOptionsResult(t, s)
	s.client = nil // The fixture only implements queue lookup.
	result.apply(s)
	q := &s.playbackQueue
	if !q.albumList || q.localRows[q.queue.Current().Key] != 2 || s.controller.active.id != id {
		t.Fatal("album lookup lost playing occurrence")
	}
	s.dispatchKey(control.Open)
	if s.controller.active.id != id || q.queue.Index() != 2 || q.albumList {
		t.Fatal("reopening duplicate occurrence disturbed playback")
	}
}

func TestPlayAlbumCancelsStaleLookupAndPreservesOrder(t *testing.T) {
	s := testSession(t)
	tracks := []media.Item{{ID: "first", Name: "Z", Type: "Audio"}, {ID: "second", Name: "A", Type: "Audio"}}
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Collection: "music", Kind: "library-albums"}, Page: media.Page{Items: []media.Item{{ID: "album", Type: "MusicAlbum"}}}})
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "album-tracks", Collection: "music", ParentID: "album"}, Page: media.Page{Items: tracks}, Selected: 1})
	if s.musicAction() != playCurrentAlbum {
		t.Fatal("missing direct album action")
	}
	s.controller.running = false
	s.client = optionsServer{tracks: tracks}
	s.dispatchKey(control.MusicBrowse)
	if s.optionsPresentation() != nil || !s.options.busy {
		t.Fatal("Play Album should load without opening a menu")
	}
	old := receiveOptionsResult(t, s)
	s.dispatchKey(control.Back)
	if old.apply(s) || s.playbackQueue.active {
		t.Fatal("canceled album opened")
	}
	s.dispatchKey(control.MusicBrowse)
	result := receiveOptionsResult(t, s)
	s.client = nil // No artwork worker is needed by this fixture.
	result.apply(s)
	if s.controller.item.ID != "first" || s.playbackQueue.queue.EntryAt(1).ID != "second" || !s.model.MusicQueueActive() {
		t.Fatal("play album lost disc/track order")
	}
}

func TestLibraryAlbumsScopedAndRemembered(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.config.StateDir = t.TempDir()
	s.model.Current().Page.Items = []media.Item{{ID: "lib", Name: "Music", CollectionType: "music"}}
	s.model.Key(control.Open)
	// The root preference survives the model and applies only to music libraries.
	s.client = musicListServer{}
	if s.musicAction() != browseAlbums {
		t.Fatal("missing album-view shortcut")
	}
	s.dispatchKey(control.MusicBrowse)
	if s.options.visible || s.musicAction() != browseArtists {
		t.Fatal("view did not switch directly")
	}
	s.dispatchKey(control.MusicBrowse.Repeat())
	if s.model.Current().Location.ParentID != "lib" || s.model.Current().Location.Kind != "library-albums" {
		t.Fatal("album index lost library")
	}
	receiveOptionsResult(t, s)
	s.model = New()
	s.restoreMusicView()
	s.model.Current().Page.Items = []media.Item{{ID: "other", CollectionType: "music"}}
	req := s.model.Key(control.Open)
	if req.Location.Kind != "library-albums" || req.Location.ParentID != "other" {
		t.Fatal("saved album mode did not reopen in the chosen library")
	}
	s.dispatchKey(control.MusicBrowse)
	if s.musicAction() != browseAlbums || s.model.albumView || s.options.visible {
		t.Fatal("could not switch back to artists")
	}
	receiveOptionsResult(t, s)
}

type musicListServer struct{ optionsServer }

func (musicListServer) List(context.Context, media.Location, int, int) (media.Page, error) {
	return media.Page{}, nil
}

func TestWholeLibraryShuffleOmitsPlaybackOptions(t *testing.T) {
	s := listeningInLibrary(t)
	parent, _ := s.model.Parent()
	s.shuffle = shuffleQueue{library: "lib", items: parent.Page.Items}
	s.dispatchKey(control.Select)
	if s.options.visible {
		t.Fatal("rolling shuffle offered playback settings")
	}
	q := &s.playbackQueue
	// A remote queue can adopt the rolling source.
	q.radio = s.shuffle.library
	s.adoptLocalQueue()
	s.media.pending = true
	s.media.generation = 5
	s.shuffle.library = q.radio
	q.queue.Select(1)
	newTrack := media.Item{ID: "third", Type: "Audio"}
	s.controller.running = false
	s.handleShuffle(shuffleResult{generation: 5, page: media.Page{Items: []media.Item{newTrack}}})
	if s.controller.item.ID != "third" || q.queue.Len() != 3 || q.queue.Index() != 2 || s.options.selected != 0 {
		t.Fatal("refill lost order, history or queue selection")
	}
	s.media.pending = true
	s.dispatchKey(control.Back) // Stop and cancel the outstanding refill.
	if s.handleShuffle(shuffleResult{generation: 5, page: media.Page{Items: []media.Item{newTrack}}}) {
		t.Fatal("stale refill survived stop")
	}
}

func TestPlaybackSettingsKeepVideoAndDuplicateOccurrencesInMixedPlaylist(t *testing.T) {
	s := setupMusicSession(t)
	parent := &s.model.Stack[0]
	parent.Location.Kind = "playlist"
	first := s.controller.item
	parent.Page.Items = []media.Item{first, {ID: "pic", Type: "Photo"}, {ID: "film", Type: "Movie"}, first}
	s.dispatchKey(control.Select)
	q := &s.playbackQueue
	if q.queue.Len() != 3 || q.queue.EntryAt(1).ID != "film" || q.localRows[q.queue.EntryAt(2).Key] != 3 {
		t.Fatal("Playback settings changed mixed playlist contents or occurrence positions")
	}
}

func TestLateAlbumQueueDoesNotOverrideTrackNavigation(t *testing.T) {
	for _, pending := range []bool{true, false} {
		s := listeningInLibrary(t)
		s.media.pending = pending
		if !pending {
			s.media.queued = &mediaSelection{item: media.Item{ID: "second", Type: "Audio"}}
		}
		parent, _ := s.model.Parent()
		result := localQueueResult{
			generation: s.localQueue.generation,
			itemID:     s.controller.item.ID,
			queue:      localMusicQueue{items: parent.Page.Items},
			album:      true,
		}
		result.apply(s)
		if s.playbackQueue.active {
			t.Fatalf("album lookup took ownership during track navigation (lookup pending=%v)", pending)
		}
	}
}

func TestRemoteMusicCommandsWaitForPagedAlbumQueue(t *testing.T) {
	s := listeningInLibrary(t)
	parent := &s.model.Stack[len(s.model.Stack)-2]
	items := append([]media.Item{{ID: "earlier", Type: "Audio"}}, parent.Page.Items...)
	parent.Start = 1
	s.localQueue.cancel = func() {}
	generation := s.localQueue.generation
	added := media.Item{ID: "added", Type: "Audio"}
	s.handleRemote(remote.Command{Kind: remote.Repeat, Repeat: remote.RepeatOne})
	s.applyQueueItems(remote.Command{Kind: remote.Play, PlayMode: remote.PlayNext}, []media.Item{added})
	if s.playbackQueue.active {
		t.Fatal("remote command replaced the loading catalog with one track")
	}
	result := localQueueResult{
		generation: generation, itemID: s.controller.item.ID,
		queue: localMusicQueue{items: items}, row: 1, album: true,
	}
	result.apply(s)
	q := &s.playbackQueue.queue
	if q.Current().ID != "first" || q.Len() != 4 || q.Repeat() != remote.RepeatOne || q.EntryAt(2).ID != "added" || q.EntryAt(3).ID != "second" {
		t.Fatalf("remote commands discarded album order or selection: %+v", q.Snapshot())
	}
}

func TestPlaybackMenuSharesAlbumLookupWithRemoteCommands(t *testing.T) {
	s := listeningInLibrary(t)
	parent := &s.model.Stack[len(s.model.Stack)-2]
	items := append([]media.Item{{ID: "earlier", Type: "Audio"}}, parent.Page.Items...)
	parent.Start = 1
	s.localQueue.cancel = func() {}
	s.handleRemote(remote.Command{Kind: remote.Repeat, Repeat: remote.RepeatOne})
	s.dispatchKey(control.Select)
	if !s.options.busy || s.localQueue.menu != s.options.generation {
		t.Fatal("opening Playback replaced the in-flight album lookup")
	}
	result := localQueueResult{
		generation: s.localQueue.generation, itemID: s.controller.item.ID,
		queue: localMusicQueue{items: items}, row: 1, album: true,
	}
	result.apply(s)
	menu := s.optionsPresentation()
	if menu == nil || menu.Busy || len(menu.Trailing) != 2 || menu.Trailing[0] != "One" {
		t.Fatalf("menu did not show the resolved queue and deferred repeat: %+v", menu)
	}
}
