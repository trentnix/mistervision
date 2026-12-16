package browser

import (
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// handleInput routes each event once. A press can dismiss the letter picker
// and still reach the active screen. Releases only finish a held direction.
func (s *browserSession) handleInput(event control.Event, now time.Time) bool {
	s.controls = event.Labels
	handled, redraw := s.handleListJump(event, now)
	if handled {
		return redraw
	}
	return s.handleKeyAt(event.Action, now) || redraw
}

// dispatchKeyAt routes actions to the frontmost screen. Its return value
// requests an immediate redraw. A screen can consume an action without one.
func (s *browserSession) dispatchKeyAt(key control.Action, now time.Time) bool {
	switch key {
	case control.Quit:
		s.model.Quit = true
		return false
	case control.ConfirmExit:
		s.confirmExit = true
		return true
	}
	if s.confirmExit || s.model.ExitConfirm {
		if key.IsRepeat() {
			return false
		}
		s.model.exitChoice(key)
		if key == control.Back {
			s.confirmExit = false
		}
		return true
	}
	if s.postPlay.visible {
		return s.handlePostPlayKey(key)
	}
	repeated := key.IsRepeat()
	key = key.Base()
	if repeated && !s.acceptsRepeat(key) {
		return false
	}
	if s.setupHasFocus() {
		if key == control.About && s.setup.Kind != rendering.SetupConfirm {
			return s.openAbout()
		}
		if key == control.Down && s.setup.Kind == rendering.SetupFailure {
			return !repeated && s.canOpenServers() && s.openServers()
		}
		return s.handleSetupKey(key)
	}
	if s.about.Visible {
		return s.handleAboutKey(key)
	}
	if s.watched.busy {
		return false
	}

	preview := s.previewTracks()
	if s.options.visible {
		return s.handleOptionsKey(key)
	}
	if preview.visible {
		return s.handlePreviewOptionsKey(preview, key)
	}
	if handled, redraw := s.handleChapterKey(key, repeated, now); handled {
		return redraw
	}
	playing := s.playbackHasFocus()
	if key == control.About {
		item := s.model.Current().Detail
		if playing || s.media.pending || s.playbackQueue.albumList || item != nil && item.Type == "Photo" {
			return false
		}
		return s.openAbout()
	}
	if key == control.Select && (playing || s.playbackQueue.albumList) && s.optionsAvailable() {
		s.openOptions()
		return true
	}
	if playing {
		return s.handlePlaybackKey(key, repeated, now)
	}
	return s.handlePageKey(key, repeated, now)
}

func (s *browserSession) openAbout() bool {
	s.watched.close()
	s.about.Visible = true
	if !s.about.Checked {
		s.checkUpdate()
	}
	return true
}

// handlePageKey routes input outside the player, including photos.
func (s *browserSession) handlePageKey(key control.Action, repeated bool, now time.Time) bool {
	// Shoulder buttons page through lists outside playback.
	switch key {
	case control.TrackPrevious:
		key = control.Previous
	case control.TrackNext:
		key = control.Next
	}
	if s.media.pending {
		return s.handlePendingMediaKey(key)
	}
	item := s.model.Current().Detail
	if item != nil && item.Type == "Photo" {
		if repeated && key == control.Up {
			return false
		}
		s.handlePhotoKey(key, now)
	}
	if key == control.Down {
		if s.canOpenServers() {
			return !repeated && s.openServers()
		}
		if repeated && isVideoPreview(item) {
			return false
		}
	}
	return s.handleBrowseKey(key, now)
}

// acceptsRepeat limits menus to vertical scrolling. Playback and browsing
// decide how to interpret held directions after a screen takes focus.
func (s *browserSession) acceptsRepeat(key control.Action) bool {
	vertical := key == control.Up || key == control.Down
	switch {
	case s.options.visible || s.preview.visible:
		return vertical
	case s.about.Visible:
		return vertical && (s.about.NotesVisible || s.about.ConnectionsVisible)
	}
	switch key {
	case control.Open, control.Back, control.Select, control.About, control.Options,
		control.MusicBrowse, control.MusicTrackInfo, control.MusicGenres, control.BrowseLibrary, control.PreviewTracks:
		return false
	}
	return true
}

// playbackHasFocus keeps controls active between decoders. The album list
// takes local input while its queue continues to accept remote commands.
func (s *browserSession) playbackHasFocus() bool {
	return !s.playbackQueue.albumList && s.playbackOwner() != playbackIdle
}

func (s *browserSession) handlePlaybackKey(key control.Action, repeated bool, now time.Time) bool {
	c := s.controller
	if c.picker.visible {
		c.Key(key, now)
		return true
	}
	item := s.model.Current().Detail
	music := item != nil && item.Type == "Audio"
	switch key {
	case control.Open:
		c.state.HideControls()
		return s.setPaused(!s.wantsPause(), now)
	case control.Back:
		if !music || !s.returnToAlbum() {
			s.stopPlayback()
		}
		return true
	case control.TrackPrevious, control.TrackNext:
		return !repeated && s.handleTrackKey(key)
	case control.Options:
		if music {
			s.cycleMusicBackground()
			return true
		}
	case control.MusicBrowse, control.MusicTrackInfo:
		if music {
			s.music.hideTrackInfo = !s.music.hideTrackInfo
			return true
		}
	case control.Up, control.Down:
		if repeated {
			return false
		}
		key = control.ToggleControls
	case control.Previous:
		key = control.SeekBackward
	case control.Next:
		key = control.SeekForward
	}
	if !s.decoderReadyForInput() {
		return false
	}
	if (key == control.SeekBackward || key == control.SeekForward) && !s.seekInput.accept(key, repeated, now) {
		return false
	}
	c.Key(key, now)
	if !c.running && !s.model.MusicQueueActive() {
		s.output.Clear()
	}
	return true
}

func (s *browserSession) handleTrackKey(key control.Action) bool {
	if key == control.TrackPrevious {
		return s.changeTrack(-1)
	}
	return s.changeTrack(1)
}

func (s *browserSession) handlePendingMediaKey(key control.Action) bool {
	if key == control.Back {
		s.media.reset()
		s.model.ReturnToParent()
		s.model.Notice = ""
		s.loadSelection()
	}
	return false
}

func (s *browserSession) handlePhotoKey(key control.Action, now time.Time) {
	if key == control.Back {
		s.model.Notice = ""
	}
	switch key {
	case control.Up:
		s.model.TogglePhotoControls(now)
	case control.Previous, control.Next, control.Down:
		direction := 1
		if key == control.Previous {
			direction = -1
		}
		s.navigateMedia(direction)
	}
}

func (s *browserSession) handleBrowseKey(key control.Action, now time.Time) bool {
	if key == control.Back && s.remoteRequests.resolving {
		s.cancelQueueRequests()
	}
	if key == control.Down && !s.playbackQueue.albumList && s.optionsAvailable() {
		s.changeWatched()
		return true
	}
	s.watched.close()
	if s.model.Current().Location.Kind == "livetv" && s.model.Current().Detail == nil {
		if key == control.Back {
			s.cancelChannelFavorite()
		}
		if key == control.Options && s.channelFavoriteAction() != "" {
			return s.toggleChannelFavorite()
		}
	}
	if s.playbackQueue.albumList {
		switch key {
		case control.Back:
			s.stopPlayback()
			if s.playbackQueue.active {
				s.endQueue()
			}
		case control.Open:
			return s.playAlbumRow()
		case control.MusicBrowse, control.Options:
			return false
		}
	}
	if key == control.Open && s.controller.running && s.controller.stoppedByUser {
		// A stopping decoder still owns audio or video output.
		return false
	}
	if s.model.switchingLibraryView() && key != control.Back {
		return false
	}
	if s.handleLibraryViewKey(key, now) || s.handleMusicLibraryKey(key) {
		return true
	}
	v := s.model.Current()
	if v.Detail != nil && s.model.Notice == "" {
		switch {
		case s.client != nil && key != "" && key == s.previewTrackShortcut():
			s.openPreviewTracks()
			return true
		case key == control.Select && resumableVideo(v.Detail):
			start := int64(0)
			s.startPreviewPlayback(&start)
			return false
		case key == control.Open && playback.Supported(*v.Detail):
			s.startPreviewPlayback(nil)
			return false
		}
	}
	if key == control.Retry {
		item := v.Item()
		if v.Detail == nil && (v.Location.Kind == "continue" || item != nil && item.ID == continueID) {
			s.refreshHome()
			return true
		}
		s.listJump.reset()
		if item != nil && item.Type != "MusicGenre" {
			s.selection.loader.forget(*item)
			delete(s.counts.retryAfter, item.ID)
		}
		s.selection.key = ""
	}
	return s.navigate(key)
}

// navigate applies a model action, then starts work for the resulting view.
// Channels tune immediately. Audio still needs its selection artwork.
func (s *browserSession) navigate(key control.Action) bool {
	m := s.model
	depth, generation := len(m.Stack), m.Generation
	opening := key == control.Open && m.Current().Detail == nil
	req := m.Key(key)
	if m.Quit {
		return false
	}
	if key == control.Back && len(m.Stack) < depth && (len(m.Stack) == 1 || m.Current().Location.Kind == "continue") {
		s.refreshHome()
	}
	if m.Generation != generation {
		s.requests.cancel()
	}
	s.load(req)
	item := m.Current().Detail
	if opening && item != nil && media.IsLive(*item) {
		s.startPlayback(nil, false)
		return false
	}
	s.loadSelection()
	s.load(m.Prefetch())
	if opening && item != nil && item.Type == "Audio" {
		s.startPlayback(nil, false)
	}
	return true
}

// seekRepeat caps held seeking independently of accelerated list navigation.
// Fresh presses always apply, including a change of direction. Scheduling from
// the accepted event prevents bursts after delayed input or a slow frame.
type seekRepeat struct {
	key  control.Action
	next time.Time
}

func (r *seekRepeat) accept(key control.Action, repeated bool, now time.Time) bool {
	if repeated && key == r.key && now.Before(r.next) {
		return false
	}
	r.key, r.next = key, now.Add(250*time.Millisecond)
	return true
}
