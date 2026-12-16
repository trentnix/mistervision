package browser

import (
	"context"
	"errors"
	"log/slog"
	"net/url"

	"mistervision/internal/connection"
	"mistervision/internal/diagnostics"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

// requestState keeps the original page window so a remote queue can resume it.
type requestState struct {
	cancel  context.CancelFunc
	current Request
}

// send delivers worker results unless that request has been canceled.
func (s *browserSession) send(work context.Context, r workerResult) {
	select {
	case s.events <- r:
	case <-work.Done():
	}
}

// resetAccountWork retires pending work before the sign-in screen takes
// ownership. Results already queued on the UI loop must also become stale.
func (s *browserSession) resetAccountWork() {
	s.media.reset()
	s.preview.reset()
	s.seekPreview.reset()
	s.listJump.reset()
	s.resetMusicGenres()
	s.segments.close()
	s.chapters.reset()
	s.postPlay.close()
	s.options.close()
	s.watched.close()
	s.cancelChannelFavorite()
	s.counts.reset()
	s.about.AccountMessage = ""
	s.pendingAuthError = nil
	s.stopRemote()
	s.controlSource = nil
	if s.home.cancel != nil {
		s.home.cancel()
	}
	s.home = homeState{generation: s.home.generation + 1}
	s.requests.cancel()
	s.model.Generation++
	s.selection.cancel()
	s.selection.generation++
	s.selection.current = selectionData{}
	s.selection.err = ""
	s.selection.key = ""
}

// authenticate starts a new attempt. The connection manager rejects results
// from superseded attempts.
func (s *browserSession) authenticate() {
	s.resetAccountWork()
	s.setup = s.setupPresentation(nil)
	if s.connection.profileAction == connection.ProfileForget {
		s.setup = connection.Presentation{Kind: connection.SetupConnecting, Title: titleSignOutCleanup, Message: messageSignOutCleanup}
	}
	s.connection.reauthenticate = s.client != nil
	s.connection.connect(s.ctx, s.send)
}

// load starts a listing request and cancels the previous listing request. Nil
// is a no-op. Results must match both authentication and navigation generations.
// The caller must not mutate req after passing it here.
func (s *browserSession) load(req *Request) {
	if req == nil {
		return
	}
	if req.Location.Kind == "continue" {
		s.loadContinue()
		return
	}
	s.requests.cancel()
	work, stop := context.WithCancel(s.ctx)
	s.requests.cancel = stop
	s.requests.current = *req
	client, generation := s.client, s.connection.generation
	view := s.model.Current()
	lineup, revalidating := view.channelLineup, view.revalidating
	go func() {
		result := pageResult{connectionGeneration: generation, request: *req}
		channels, hasLineup := client.(media.LiveChannelCatalog)
		switch {
		case req.Location.Kind == "views":
			result.page, result.err = client.Libraries(work)
		case req.Location.Kind == "livetv" && hasLineup:
			if lineup == nil {
				result.channelLineup, result.err = channels.LiveChannels(work)
				lineup = result.channelLineup
			}
			if result.err == nil {
				result.page = channelPage(lineup, req.Start)
			}
		default:
			result.request.Start, result.page, result.err = readListing(work, client, *req, revalidating)
		}
		s.send(work, result)
	}()
}

var errListingChanged = errors.New("library changed while reading pages")

// readListing keeps the server's page size for restored windows. A request
// that supersedes a refresh still recovers if the saved offsets disappeared.
func readListing(ctx context.Context, client itemLister, req Request, revalidating bool) (int, media.Page, error) {
	start := req.Start
	page, err := client.List(ctx, req.Location, start, PageSize)
	if revalidating && err == nil && len(page.Items) == 0 && start > 0 {
		start, page, err = recoverListingEnd(ctx, client, req.Location, start, page)
	}
	if err != nil || req.pages <= 1 {
		return start, page, err
	}

	// These windows contain catalog items. Playlists keep their own paging
	// path because the same item can occur at multiple positions.
	seen := make(map[string]bool, req.pages*PageSize)
	for _, item := range page.Items {
		seen[item.ID] = true
	}
	batchSize := len(page.Items)
	for remaining := req.pages - 1; remaining > 0 && batchSize == PageSize; remaining-- {
		next := start + len(page.Items)
		if page.TotalRecordCount != nil && next >= *page.TotalRecordCount {
			break
		}
		batch, err := client.List(ctx, req.Location, next, PageSize)
		if err != nil {
			return start, media.Page{}, err
		}
		batchSize = len(batch.Items)
		end := next + batchSize
		total := batch.TotalRecordCount
		if total == nil {
			total = page.TotalRecordCount
			if batchSize < PageSize {
				total = &end
			}
		}
		if total != nil && (end > *total || batchSize < PageSize && end != *total ||
			page.TotalRecordCount != nil && *page.TotalRecordCount != *total) {
			return start, media.Page{}, errListingChanged
		}
		for _, item := range batch.Items {
			if seen[item.ID] {
				return start, media.Page{}, errListingChanged
			}
			seen[item.ID] = true
		}
		page.Items = append(page.Items, batch.Items...)
		if total != nil {
			page.TotalRecordCount = total
		}
	}
	return start, page, nil
}

// recoverListingEnd uses the last page reported by the server. When the total
// is unknown, try the preceding page before falling back to the beginning.
func recoverListingEnd(ctx context.Context, client itemLister, loc media.Location, emptyStart int, empty media.Page) (int, media.Page, error) {
	end := emptyStart
	if empty.TotalRecordCount != nil {
		end = *empty.TotalRecordCount
	}
	start := max(0, end-1) / PageSize * PageSize
	if start >= emptyStart {
		return emptyStart, empty, nil
	}
	page, err := client.List(ctx, loc, start, PageSize)
	if err == nil && len(page.Items) == 0 && start > 0 {
		end, start = start, 0
		page, err = client.List(ctx, loc, start, PageSize)
	}
	if err == nil && page.TotalRecordCount == nil {
		total := start + len(page.Items)
		if len(page.Items) < PageSize || total == end {
			page.TotalRecordCount = &total
		}
	}
	return start, page, err
}

func (s *browserSession) handleAuthCode(r authCodeResult) bool {
	if !s.connection.current(r.generation) {
		return false
	}
	// Progress retains the preceding screen. A new server picker starts its
	// own navigation route, even when it has no preceding setup screen.
	if r.presentation.Back == connection.BackDefault && r.presentation.Kind != connection.SetupServers {
		r.presentation.Back = s.setup.Back
	}
	s.setup = r.presentation
	return true
}

func (s *browserSession) handleAuth(r authResult) bool {
	if !s.connection.current(r.generation) {
		return false
	}
	if errors.Is(r.err, connection.ErrSignedOut) {
		s.counts.reset()
		s.stopRemote()
		// Discard background results from the removed account, including errors
		// that could otherwise replace cleanup recovery instructions.
		s.pendingAuthError = nil
		s.requests.cancel()
		s.model.Generation++
		if s.home.cancel != nil {
			s.home.cancel()
		}
		s.home.generation++
		s.selection.cancel()
		s.selection.generation++
		s.client, s.controlSource = nil, nil
		s.about.Profile, s.about.ForgetLabel = nil, ""
		s.about.ProfileAction = connection.ProfileUnchanged
		s.config.ReturnConnectionID = ""
		s.about.CanReturnToConnection = false
		if s.config.Navigation != nil {
			*s.config.Navigation = Navigation{}
		}
		if r.err == connection.ErrSignedOut {
			s.connectionChange = &connection.Change{ID: s.config.ConnectionID}
			s.model.Quit = true
		} else {
			// Removal has committed. Retry must finish cleanup before sign-in.
			s.connection.profileAction = connection.ProfileForget
			s.setup = s.config.Connector.Describe(r.err)
		}
		return true
	}
	if errors.Is(r.err, connection.ErrCanceled) && s.config.ReturnConnectionID != "" {
		s.changeConnection(s.config.ReturnConnectionID)
		return true
	}
	if r.err != nil {
		s.setup = s.setupPresentation(r.err)
	} else {
		s.connection.newAccount = false
		s.connection.profileAction = connection.ProfileUnchanged
		s.connection.profilePIN = ""
		s.about.Profile = r.connection.profile
		if s.about.Profile != nil {
			profile := *s.about.Profile
			if avatar := s.connection.profileAvatars[profileAvatarKey(profile.ID, profile.AvatarKey)]; avatar != nil {
				profile.Avatar = avatar
			}
			s.about.Profile = &profile
		}
		s.about.ProfileAction = r.connection.profileAction
		s.about.ForgetLabel = r.connection.forgetLabel
		// Reauthentication can select another viewer without a new browser.
		// Outstanding decoders finish against the original account.
		if s.client == nil || s.client.Identity() != r.connection.client.Identity() {
			clear(s.controller.saves)
		}
		s.client = r.connection.client
		s.controlSource = r.connection.remote
		s.refreshConnections()
		s.about.CurrentConnection = s.config.ConnectionID
		if r.connection.recovered {
			s.startupNotices = append(s.startupNotices, messageRecoveredSignIn)
		}
		s.model = New()
		s.restoreMusicView()
		s.restoreNavigation()
		s.setVisibleRows()
		s.selection.key = ""
		s.selection.loader = r.connection.selection
		s.setup = rendering.SetupPresentation{}
		s.startRemote()
		if v := s.model.Current(); v.Detail == nil && v.Location.Kind != "music-genres" {
			s.load(s.model.Load(v.Start))
		} else {
			s.loadSelection()
		}
		s.refreshHome()
	}

	return true
}

func (s *browserSession) handlePage(r pageResult) bool {
	if !s.connection.current(r.connectionGeneration) {
		return false
	}
	if r.request.Location.Kind == "views" && r.err == nil {
		r.page = s.homeLibraries(r.page)
	}
	previous := *s.model.Current()
	if !s.model.Apply(r.request, r.page, r.err) {
		return false
	}
	if r.err == nil {
		if r.request.Location.Kind == "views" && s.selection.loader != nil {
			s.selection.loader.libraries.seedCounts(r.page.Items)
		}
		s.rememberMusicView()
		if r.channelLineup != nil {
			s.model.Current().channelLineup = r.channelLineup
		}
		s.listJump.checkPage(&previous, s.model.Current())
	}
	// Record accepted pages after applying them, so request completion can be
	// distinguished from a screen that is ready for navigation. Escape and
	// bound the opaque parent ID. Never log library names or response bodies.
	parent := url.PathEscape(r.request.Location.ParentID)
	s.config.Diagnostics.Record("browser.page",
		slog.String("kind", r.request.Location.Kind),
		slog.String("parent", parent[:min(256, len(parent))]),
		slog.Int("start", r.request.Start), slog.Bool("failed", r.err != nil), slog.String("error_kind", diagnostics.ErrorKind(r.err)))
	if errors.Is(r.err, media.ErrUnauthorized) {
		s.requireSignIn(r.err)
	} else if req := s.model.skipSingleSeason(); req != nil {
		s.loadSelection()
		s.load(req)
	} else {
		s.loadSelection()
		s.load(s.model.Prefetch())
	}
	return true
}
