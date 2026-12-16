package browser

import (
	"bytes"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/musicviz"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// draw presents one frame at the output's cadence. Paused video requires an
// explicit decoder refresh whenever the overlay changes.
func (s *browserSession) draw() error {
	// Wait for a canceled video decoder to relinquish the framebuffer before
	// drawing a sign-in screen over it.
	if s.setup.Kind != rendering.SetupHidden && s.controller.running && s.controller.state.PlayingVideo && s.controller.stoppedByUser {
		return nil
	}
	scene := s.prepareScene(time.Now())
	interval := s.output.FrameInterval(scene.Video)
	if interval != s.frameInterval {
		s.frameInterval = interval
		s.ticker.Reset(interval)
	}
	frame := s.renderer.Render(s.geometry.Width, s.geometry.Height, scene)
	if err := s.output.Present(frame); err != nil {
		return err
	}
	if !frame.Video || !scene.Playback.Paused {
		s.lastVideoOverlay = s.lastVideoOverlay[:0]
	} else if !bytes.Equal(s.lastVideoOverlay, frame.Overlay) && s.controller.Refresh() {
		// A busy decoder must retry on the next frame. Remember the overlay
		// only after both presentation and the redraw request succeed.
		s.lastVideoOverlay = append(s.lastVideoOverlay[:0], frame.Overlay...)
	}
	return nil
}

// prepareScene reads state without changing it. The scene borrows its data
// until the next event on the browser loop.
func (s *browserSession) prepareScene(now time.Time) rendering.Scene {
	scene := sceneFromModel(s.model, s.controller.Snapshot(now), s.setup, s.selection.visible(), s.selection.err, now)
	if item := scene.Content.Item(); scene.Root && item != nil && item.ID == continueID {
		scene.LibraryLoading = !s.home.loaded
	}
	if s.guide.active {
		scene.Guide = s.guide.programs
	}
	scene.ExitConfirm = scene.ExitConfirm || s.confirmExit
	scene.Title = s.config.Title
	scene.Background = s.config.Background
	scene.Message = s.message.MessagePresentation
	scene.About = s.about
	scene.ServersAvailable = s.canOpenServers()
	scene.Controls = s.controls
	if setup := s.setupHasFocus(); setup || s.about.Visible {
		scene.About.Visible = !setup
		scene.Video, scene.Audio = false, false
		scene.Playback = rendering.PlaybackPresentation{}
		return scene
	}
	scene.OptionsAvailable = s.optionsAvailable()
	scene.ChannelFavoriteAction = s.channelFavoriteAction()
	scene.Options = s.optionsPresentation()
	scene.PreviewTrackAction = s.previewTrackShortcut()
	preview := &s.preview
	scene.PreviewTracks = preview.presentation()
	scene.PreviewTrackSummary = preview.summary
	scene.PreviewDurationTicks = preview.tracks.RunTimeTicks
	s.presentListing(&scene)
	s.presentMusic(&scene)
	if s.postPlay.visible {
		scene.PostPlay = s.postPlayPresentation()
		scene.OptionsAvailable = false
	}
	if item := scene.Content.Detail; item != nil && !scene.Playback.Active && item.ID == s.watched.itemID {
		scene.WatchedMessage = s.watched.message
	}
	s.presentChapters(&scene)
	scene.Playback.SeekThumbnail = s.seekPreview.thumbnail(s.controller, scene.Playback)
	switch s.playbackOwner() {
	case playbackLocalSequence:
		scene.Playback.QueueNavigation = s.inPlaylist()
	case playbackQueued:
		scene.Playback.QueueNavigation = s.playbackQueue.queue.Len() > 1
	}
	return scene
}

// presentListing selects the shortcuts and labels for the current library.
func (s *browserSession) presentListing(scene *rendering.Scene) {
	v := s.model.Current()
	if next := s.model.nextLibraryView(); next != "" {
		scene.LibraryViewRoot = true
		scene.ListShortcut = s.libraryViewBinding()
		scene.ListShortcutLabel = libraryViewLabel(next, v.Location.Collection)
		if v.Location.Kind != "items" || v.Location.Collection == "music" {
			scene.Content.Title += " / " + libraryViewLabel(v.Location.Kind, v.Location.Collection)
		}
	} else if s.canPlayAlbumFromList() && !s.playbackQueue.albumList {
		scene.ListShortcut = control.MusicBrowse
		if s.controls.Name(scene.ListShortcut) == "" {
			scene.ListShortcut = control.Options
		}
		scene.ListShortcutLabel = playAlbum
	}
	scene.GenreShortcut = s.musicGenreShortcut()
	scene.GenresAvailable = s.musicGenreBinding() != ""
	scene.ClearGenreLabel = s.model.musicGenreClearLabel()
	if s.canJumpList() {
		scene.ListJumpLetter = s.listJump.letter()
	}
}

// presentMusic keeps album navigation and the music player on the same track.
func (s *browserSession) presentMusic(scene *rendering.Scene) {
	scene.BackToAlbum = s.canReturnToAlbum()
	if s.playbackQueue.albumList {
		scene.AlbumListening = true
		current := s.playbackQueue.queue.Current()
		if !s.playbackQueue.switching && s.controller.running {
			scene.NowPlayingID = current.ID
			if row, ok := s.playbackQueue.localRows[current.Key]; ok {
				scene.NowPlayingRow = &row
			}
		}
	}
	if s.options.page == musicAlbumLookup {
		scene.Notice = s.options.message
	}
	if s.inMusicLibrary() && s.model.Current().Location.Kind != "music-genres" {
		if genre := s.model.Stack[1].GenreName; genre != "" {
			scene.Content.Title = genre + " / " + scene.Content.Title
		}
	}
	scene.Music = s.music.library
	scene.MusicIndex = s.music.assetIndex
	scene.Shuffle = s.playbackQueue.active && s.playbackQueue.queue.Shuffled()
	scene.MusicMessage = s.music.error
	if s.music.library != nil && !s.music.library.Ready(scene.MusicIndex) && s.music.loading {
		scene.MusicMessage = "Loading background..."
	}
	if scene.MusicIndex == musicviz.ArtworkBackground {
		scene.MusicMessage = ""
	}
	scene.MusicLabel = scene.Now.Before(s.music.labelUntil)
	scene.HideMusicTrackInfo = s.music.hideTrackInfo
	signal := s.music.levels
	if scene.Now.Sub(s.music.levelTime) > 250*time.Millisecond || !s.controller.running {
		signal = playback.AudioLevels{}
	}
	scene.MusicFrame = musicviz.Frame{Now: scene.Now, Levels: signal.Stereo, Bands: signal.Bands, Paused: scene.Playback.Paused, Stopped: !scene.Playback.Active, Artwork: scene.Artwork.Primary}
}
