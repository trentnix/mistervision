package browser

import (
	"context"
	"time"

	"mistervision/internal/connection"
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/platform"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
	"mistervision/internal/sound"
	"mistervision/internal/videoout"
)

// browserSession owns one browser run. Only the event loop mutates its state.
// Workers capture their inputs and return results through channels.
type browserSession struct {
	serversFromBrowse bool // Back returns to browsing when an error opened Servers.

	confirmExit      bool // Global confirmation survives asynchronous navigation changes.
	seekInput        seekRepeat
	seekPreview      seekPreviewState
	segments         segmentRequest
	chapters         chapterPicker
	postPlay         postPlay
	preview          previewTrackPicker
	options          itemOptions
	watched          watchedChange
	channelFavorite  *channelFavoriteChange
	update           updateWork
	connectionChange *connection.Change
	remote           remoteSession
	controlSource    remote.Source // Supplied by the authenticated connection and reusable after update cancellation.
	remoteRequests   remoteRequests
	localQueue       localQueueLookup
	playbackQueue    playbackQueue
	message          browserMessage
	startupNotices   []string // Pending until browsing can show each notice.

	ctx              context.Context
	config           Config
	model            *Model
	client           media.Server
	setup            rendering.SetupPresentation
	pendingAuthError error // Background sign-in failure deferred until local removal finishes.
	about            rendering.AboutPresentation
	connection       connectionManager
	requests         requestState
	guide            guideState
	home             homeState
	counts           libraryCountState
	selection        selectionState
	media            mediaNavigation
	music            musicPresentation
	listJump         listJump
	musicGenres      *musicGenreLoad
	events           chan workerResult
	controller       *PlaybackController
	driver           playbackDriver
	output           videoout.Output
	renderer         rendering.Renderer
	geometry         platform.Geometry
	ticker           *time.Ticker
	frameInterval    time.Duration
	lastVideoOverlay []byte
	screen           string // Identity of the last drawn screen, for output transitions.
	controls         control.Labels
	feedback         sound.Feedback
}

// newBrowserSession wires state, decoding, and frame pacing without starting
// network requests. The caller must cancel ctx before calling close. The caller
// retains ownership of output and renderer, which must not be used concurrently.
func newBrowserSession(ctx context.Context, config Config, player playback.Config, output videoout.Output, renderer rendering.Renderer, feedback sound.Feedback) *browserSession {
	geometry := output.Geometry()
	s := &browserSession{
		ctx: ctx, config: config, feedback: feedback, startupNotices: append([]string(nil), config.StartupNotices...),
		model: New(), output: output, renderer: renderer, geometry: geometry, controls: config.InitialControls,
		events: make(chan workerResult, 16), frameInterval: time.Second / 60,
		connection: newConnectionManager(config, geometry.Width, geometry.Height),
		requests:   requestState{cancel: func() {}},
		selection:  selectionState{cancel: func() {}},
		media:      mediaNavigation{cancel: func() {}},
	}
	s.driver = playbackDriver{feedback: feedback, ctx: ctx, config: player, output: output, events: make(chan PlaybackEvent, 16)}
	s.controller = newPlaybackController(func(request playback.Request) playbackProcess {
		return s.driver.launch(s.client, request)
	})
	s.setVisibleRows()
	s.about.Build = config.Build
	s.about.CanInstall = config.Updater != nil && config.UpdateInstructions == ""
	s.about.UpdateInstructions = config.UpdateInstructions
	s.refreshConnections()
	s.about.CurrentConnection = config.ReturnConnectionID
	s.about.CanReturnToConnection = config.ReturnConnectionID != ""
	for i, option := range s.about.Connections {
		if option.ID == config.ConnectionID {
			s.about.ConnectionSelected = i
			break
		}
	}
	s.music.library = config.MusicVisuals
	if s.music.library != nil {
		s.music.index = s.music.library.Index(s.music.library.Config.Default)
		if s.music.index < 0 {
			s.music.index = s.music.fallbackPreset()
		}
		s.loadMusicAssets(s.music.index)
	}
	s.ticker = time.NewTicker(s.frameInterval)
	return s
}

// close runs after the application context is canceled, so decoder callbacks
// cannot block shutdown while the event loop is no longer receiving results.
func (s *browserSession) close() {
	s.listJump.reset()
	s.resetMusicGenres()
	s.segments.close()
	s.chapters.reset()
	s.postPlay.close()
	s.options.close()
	s.watched.close()
	s.cancelChannelFavorite()
	s.preview.reset()
	s.ticker.Stop()
	s.guide.reset()
	s.counts.reset()
	s.update.close()
	s.connection.close()
	s.stopRemote()
	s.remote.workers.Wait()
	s.requests.cancel()
	if s.home.cancel != nil {
		s.home.cancel()
	}
	s.selection.cancel()
	s.media.cancel()
	s.controller.Close()
	s.driver.cleanup.Wait()
	s.output.Clear()
}

func (s *browserSession) layoutSize() (int, int) {
	w, h := s.geometry.Width, s.geometry.Height
	if w <= 0 || h <= 0 {
		w, h = 320, 240
	}
	b := s.config.SafeMargin.Bounds(w, h)
	return b.Dx(), b.Dy()
}

func (s *browserSession) setVisibleRows() {
	w, h := s.layoutSize()
	s.model.Rows = rendering.VisibleRows(w, h)
	s.model.HomeRows = rendering.HomeVisibleRows(w, h)
}
