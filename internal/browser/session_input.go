package browser

import (
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// dispatchKey routes each action to the active screen. The return value requests
// an immediate redraw. Quit remains owned by the event loop.
func (s *browserSession) dispatchKey(key control.Action) bool {
	return s.dispatchKeyAt(key, time.Now())
}

// dispatchKeyAt accepts an explicit clock for hold timing tests.
func (s *browserSession) dispatchKeyAt(key control.Action, now time.Time) bool {
	if key == control.Quit {
		s.model.Quit = true
		return false
	}
	if key == control.ConfirmExit {
		s.confirmExit = true
		return true
	}
	if s.confirmExit || s.model.ExitConfirm {
		if key.IsRepeat() {
			return false
		}
		switch key {
		case control.Open:
			s.model.Quit = true
		case control.Back:
			s.confirmExit, s.model.ExitConfirm = false, false
		}
		return true
	}
	if s.postPlay.visible {
		return s.handlePostPlayKey(key)
	}
	photo := s.model.Current().Detail != nil && s.model.Current().Detail.Type == "Photo"
	playing := !s.playbackQueue.albumList && (s.model.MusicQueueActive() || s.controller.running && (!s.controller.stoppedByUser || s.model.Current().Detail != nil))
	repeated := key.IsRepeat()
	key = key.Base()
	preview := s.previewTracks()
	if repeated && (key == control.MusicBrowse || key == control.MusicTrackInfo || key == control.MusicGenres || key == control.BrowseLibrary || key == control.PreviewTracks || key == control.Options || key == control.Select || ((s.options.visible || preview.visible) && key != control.Up && key != control.Down)) {
		return false
	}
	if s.watched.busy {
		return false
	}
	if s.options.visible {
		return s.handleOptionsKey(key)
	}
	if preview.visible {
		return s.handlePreviewOptionsKey(preview, key)
	}
	if handled, changed := s.handleChapterKey(key, repeated, now); handled {
		return changed
	}
	music := s.playbackQueue.albumList || s.model.Current().Detail != nil && s.model.Current().Detail.Type == "Audio" && playing
	if (music && key == control.Select || !music && key == control.Down && !repeated) && s.optionsAvailable() {
		if music {
			s.openOptions()
		} else {
			s.changeWatched()
		}
		return true
	}
	if repeated {
		if key == control.About || (s.about.Visible && ((!s.about.NotesVisible && !s.about.ConnectionsVisible) || (key != control.Up && key != control.Down))) {
			return false
		}
		if playing && !s.controller.picker.visible && (key == control.Up || key == control.Down || key == control.TrackPrevious || key == control.TrackNext) {
			return false
		}
		if key == control.Open || key == control.Back || key == control.Select || (photo && key == control.Up) {
			return false
		}
	}
	// Account decisions are modal, including while the provider applies a reply.
	// Global About must not cover a confirmation that is waiting for input.
	if s.setup.Kind == rendering.SetupConfirm {
		return s.handleConfirmationKey(key)
	}
	if s.about.Visible {
		return s.handleAboutKey(key)
	}
	if key == control.About {
		if playing || photo || s.media.pending || s.playbackQueue.albumList {
			return false
		}
		s.watched.close()
		s.about.Visible = true
		if !s.about.Checked {
			s.checkUpdate()
		}
		return true
	}
	if key == control.Open && !s.controller.picker.visible && (playing || s.localPlaybackPending()) {
		s.controller.state.HideControls()
		return s.setPaused(!s.wantsPause(), now)
	}
	if playing && !s.controller.picker.visible {
		switch key {
		case control.Up, control.Down:
			key = control.ToggleControls
		case control.Previous:
			key = control.SeekBackward
		case control.Next:
			key = control.SeekForward
		}
	}
	if playing && !s.controller.picker.visible && (key == control.SeekBackward || key == control.SeekForward) {
		if !s.seekInput.accept(key, repeated, now) {
			return false
		}
	}
	if !playing {
		// Shoulder keys retain their existing page navigation outside playback.
		switch key {
		case control.TrackPrevious:
			key = control.Previous
		case control.TrackNext:
			key = control.Next
		}
	}
	if playing {
		if music {
			switch key {
			case control.Options:
				s.cycleMusicBackground()
				return true
			case control.MusicBrowse, control.MusicTrackInfo:
				s.music.hideTrackInfo = !s.music.hideTrackInfo
				return true
			}
		}
		if key == control.Back && music && s.returnToAlbum() {
			return true
		}
		if key == control.Back && s.playbackQueue.active && !s.controller.picker.visible {
			s.stopMusicOrVideoQueue()
			return true
		}
		if s.model.MusicQueueActive() {
			return s.handleMusicKey(key)
		}
		if !s.controller.picker.visible && (key == control.TrackPrevious || key == control.TrackNext) {
			direction := 1
			if key == control.TrackPrevious {
				direction = -1
			}
			if s.playbackQueue.active {
				return s.moveQueue(direction, false)
			}
			if s.playlistPlayback() {
				s.media.nextTrack = direction
				s.navigateMedia(direction)
				return true
			}
			return false
		}
		s.controller.Key(key, now)
		if !s.controller.running {
			s.output.Clear()
		}
		return true
	}
	if s.media.pending {
		return s.handlePendingMediaKey(key)
	}
	if photo {
		s.handlePhotoKey(key)
	}
	if key == control.Down {
		if s.canOpenServers() {
			return !repeated && s.openServers()
		}
		if s.setup.Kind == rendering.SetupFailure {
			return false
		}
	}
	if s.setup.Kind != rendering.SetupHidden {
		return s.handleSetupKey(key)
	}
	if key == control.Back && s.remoteRequests.resolving {
		s.cancelQueueRequests()
	}
	if repeated && key == control.Down && isVideoPreview(s.model.Current().Detail) {
		return false
	}
	return s.handleBrowseKey(key, now)
}

func (s *browserSession) handleMusicKey(key control.Action) bool {
	now := time.Now()
	switch key {
	case control.Back:
		s.controller.Key(control.Back, now)
		s.media.cancel()
		s.media.generation++
		s.media.pending = false
		s.media.queued = nil
		s.media.nextTrack = 0
		if !s.controller.running {
			s.model.ReturnToParent()
			s.loadSelection()
		}
	case control.Open, control.ToggleControls, control.SeekBackward, control.SeekForward:
		s.controller.Key(key, now)
	case control.TrackPrevious, control.TrackNext:
		s.media.nextTrack = -1
		if key == control.TrackNext {
			s.media.nextTrack = 1
		}
		s.navigateMedia(s.media.nextTrack)
	}
	return true
}

func (s *browserSession) handlePendingMediaKey(key control.Action) bool {
	if key == control.Back {
		s.media.cancel()
		s.media.generation++
		s.media.pending = false
		s.model.ReturnToParent()
		s.model.Notice = ""
		s.loadSelection()
	}
	return false
}

func (s *browserSession) handlePhotoKey(key control.Action) {
	if key == control.Back {
		s.model.Notice = ""
	}
	switch key {
	case control.Up:
		s.model.TogglePhotoControls(time.Now())
	case control.Previous, control.Next, control.Down:
		direction := 1
		if key == control.Previous {
			direction = -1
		}
		s.navigateMedia(direction)
	}
}

func (s *browserSession) handleBrowseKey(key control.Action, now time.Time) bool {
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
			s.stopMusicOrVideoQueue()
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
	if s.handleLibraryViewKey(key, now) {
		return true
	}
	if s.handleMusicLibraryKey(key) {
		return true
	}
	if s.client != nil && s.model.Notice == "" {
		if action := s.previewTrackShortcut(); action != "" && key == action {
			s.openPreviewTracks()
			return true
		}
	}
	if key == control.Retry && s.model.Current().Detail == nil && (s.model.Current().Location.Kind == "continue" || (s.model.Current().Item() != nil && s.model.Current().Item().ID == continueID)) {
		s.refreshHome()
		return true
	}
	depth := len(s.model.Stack)
	if key == control.Select && s.model.Notice == "" && resumableVideo(s.model.Current().Detail) {
		start := int64(0)
		s.startPreviewPlayback(&start)
		return false
	}
	if key == control.Open && s.model.Notice == "" && s.model.Current().Detail != nil && playback.Supported(*s.model.Current().Detail) {
		s.startPreviewPlayback(nil)
		return false
	}
	if key == control.Retry {
		s.listJump.reset()
		if item := s.model.Current().Item(); item != nil && item.Type != "MusicGenre" {
			s.selection.loader.forget(*item)
			delete(s.counts.retryAfter, item.ID)
		}
		s.selection.key = ""
	}
	before := s.model.Generation
	wasDetail := s.model.Current().Detail != nil
	req := s.model.Key(key)
	if key == control.Back && len(s.model.Stack) < depth && (len(s.model.Stack) == 1 || s.model.Current().Location.Kind == "continue") {
		s.refreshHome()
	}
	if s.model.Quit {
		return false
	}
	if s.model.Generation != before {
		s.requests.cancel()
	}
	s.load(req)
	if key == control.Open && !wasDetail && s.model.Current().Detail != nil && media.IsLive(*s.model.Current().Detail) {
		s.startPlayback(nil, false)
		return false
	}
	s.loadSelection()
	s.load(s.model.Prefetch())
	if key == control.Open && !wasDetail && s.model.Current().Detail != nil && s.model.Current().Detail.Type == "Audio" {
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
