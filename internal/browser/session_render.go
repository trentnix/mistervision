package browser

import (
	"bytes"
	"fmt"
	"time"

	"mistervision/internal/musicviz"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
	"mistervision/internal/videoout"
)

// draw owns frame pacing and the paused-overlay refresh check.
func (s *browserSession) draw() error {
	now := time.Now()
	s.refreshGuide(now)
	scene := sceneFromModel(s.model, s.controller.Snapshot(now), s.setup, s.selection.visible(), s.selection.err, now)
	if item := scene.Content.Item(); scene.Root && item != nil && item.ID == continueID {
		scene.LibraryLoading = !s.home.loaded
	}
	// Start the notice timer when browsing can actually display it, including
	// after a long Quick Connect sign-in. Consume it so navigation cannot repeat it.
	if len(s.startupNotices) > 0 && !now.Before(s.message.Until) && scene.Setup.Kind == rendering.SetupHidden && !s.about.Visible && scene.Content.Detail == nil && !scene.Content.Loading && scene.Content.Error == "" {
		s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: "Settings", Text: s.startupNotices[0], Until: now.Add(4 * time.Second)}}
		s.startupNotices = s.startupNotices[1:]
	}
	if s.guide.active {
		scene.Guide = s.guide.programs
	}
	scene.ExitConfirm = scene.ExitConfirm || s.confirmExit
	scene.OptionsAvailable = s.optionsAvailable()
	scene.ChannelFavoriteAction = s.channelFavoriteAction()
	scene.Options = s.optionsPresentation()
	scene.PreviewTrackAction = s.previewTrackShortcut()
	preview := s.previewTracks()
	scene.PreviewTracks = preview.presentation()
	scene.PreviewTrackSummary = preview.summary
	scene.MusicShortcut = s.musicAction().label()
	scene.GenreShortcut = s.musicGenreShortcut()
	scene.GenresAvailable = s.musicGenreBinding() != ""
	scene.ClearGenreLabel = s.model.musicGenreClearLabel()
	if s.canJumpList() {
		scene.ListJumpLetter = s.listJump.letter()
	}

	scene.BackToAlbum = s.canReturnToAlbum()
	if s.playbackQueue.albumList {
		scene.MusicShortcut = ""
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
	scene.MusicLibraryRoot = s.atMusicLibraryRoot()
	if scene.MusicLibraryRoot {
		if s.model.Current().Location.Kind == "library-albums" {
			scene.Content.Title += " / Albums"
		} else {
			scene.Content.Title += " / Artists"
		}
	}
	if s.postPlay.visible {
		scene.PostPlay = s.postPlayPresentation()
		scene.OptionsAvailable = false
	}
	if item := scene.Content.Detail; item != nil && !scene.Playback.Active && item.ID == s.watched.itemID {
		scene.WatchedMessage = s.watched.message
	}
	scene.Title = s.config.Title
	scene.Background = s.config.Background
	scene.Message = s.message.MessagePresentation
	scene.About = s.about
	scene.ServersAvailable = s.canOpenServers()
	scene.Controls = s.controls
	s.presentChapters(&scene)
	scene.Playback.SeekThumbnail = s.seekPreview.thumbnail(s.controller, scene.Playback)
	scene.Playback.QueueNavigation = s.playlistPlayback() || (s.playbackQueue.active && s.playbackQueue.queue.Len() > 1)
	scene.Music = s.music.library
	scene.MusicIndex = s.music.backgroundIndex(scene.Artwork.Backdrop != nil, scene.Artwork.Primary != nil, s.selection.coverPending || s.selection.backdropPending)
	if scene.Audio {
		s.loadMusicAssets(scene.MusicIndex)
	}
	scene.Shuffle = s.playbackQueue.active && s.playbackQueue.queue.Shuffled()
	scene.MusicMessage = s.music.error
	if s.music.library != nil && !s.music.library.Ready(scene.MusicIndex) && s.music.loading {
		scene.MusicMessage = "Loading background..."
	}
	if scene.MusicIndex == musicviz.ArtworkBackground {
		scene.MusicMessage = ""
	}
	scene.MusicLabel = now.Before(s.music.labelUntil)
	scene.HideMusicTrackInfo = s.music.hideTrackInfo
	signal := s.music.levels
	if now.Sub(s.music.levelTime) > 250*time.Millisecond || !s.controller.running {
		signal = playback.AudioLevels{}
	}
	scene.MusicFrame = musicviz.Frame{Now: now, Levels: signal.Stereo, Bands: signal.Bands, Paused: scene.Playback.Paused, Stopped: !scene.Playback.Active, Artwork: scene.Artwork.Primary}
	interval := s.output.FrameInterval(scene.Video)
	if interval != s.frameInterval {
		s.frameInterval = interval
		s.ticker.Reset(interval)
	}
	if t, ok := s.output.(videoout.Transitioner); ok {
		detail := ""
		if scene.Content.Detail != nil {
			detail = scene.Content.Detail.ID
		}
		screen := fmt.Sprint(len(s.model.Stack), scene.Content.Title, detail, scene.About.Visible, scene.Setup.Kind, scene.Video, scene.Audio, scene.PostPlay != nil)
		if s.screen != "" && screen != s.screen {
			t.Transition()
		}
		s.screen = screen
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
