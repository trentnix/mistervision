package browser

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
	"mistervision/internal/videoout"
)

// Tests that do not exercise held input can omit the event timestamp.
func (s *browserSession) handleKey(key control.Action) bool {
	return s.handleKeyAt(key, time.Now())
}

func (s *browserSession) dispatchKey(key control.Action) bool {
	return s.dispatchKeyAt(key, time.Now())
}

func testSession(t *testing.T) *browserSession {
	t.Helper()
	f := newControllerFixture(t)
	s := &browserSession{
		ctx: context.Background(), model: New(), controller: f.c,
		events: make(chan workerResult, 16), output: sessionTestOutput{},
		connection: newConnectionManager(Config{}, 640, 240),
		requests:   requestState{cancel: func() {}},
		selection:  selectionState{cancel: func() {}},
		media:      mediaNavigation{cancel: func() {}},
	}
	return s
}

func TestSessionRoutesUpWithoutRepeatingToggle(t *testing.T) {
	for _, kind := range []string{"Movie", "Audio", "Photo"} {
		t.Run(kind, func(t *testing.T) {
			s := testSession(t)
			s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: kind}})
			s.controller.item.Type = kind
			s.controller.state.PlayingVideo = kind == "Movie"
			if kind == "Audio" {
				s.model.StartMusicQueue()
			}
			controlsVisible := func() bool {
				if kind == "Photo" {
					return s.model.PhotoControlsVisible(time.Now())
				}
				return s.controller.Snapshot(time.Now()).ControlsVisible
			}
			s.controller.running = kind != "Photo"
			if !s.handleKey(control.Up) || !controlsVisible() {
				t.Fatal("Up did not show controls")
			}
			if s.handleKey("up-repeat") || !controlsVisible() {
				t.Fatal("held Up toggled controls")
			}
			if !s.handleKey(control.Up) || controlsVisible() {
				t.Fatal("second Up did not hide controls")
			}
		})
	}
}

func TestSessionTogglesTrackInfoOnlyDuringMusicPlayback(t *testing.T) {
	s := testSession(t)
	s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: "Movie"}})
	s.controller.running = true
	s.controller.state.PlayingVideo = true
	s.dispatchKey(control.MusicTrackInfo)
	if s.music.hideTrackInfo {
		t.Fatal("video playback changed music track info")
	}

	s.model.Current().Detail = &media.Item{Type: "Audio"}
	s.controller.state.PlayingVideo = false
	s.model.StartMusicQueue()
	if !s.dispatchKey(control.MusicBrowse) || !s.music.hideTrackInfo {
		t.Fatal("controller music-browse binding did not hide track info")
	}
	if s.dispatchKey(control.MusicBrowse.Repeat()) || !s.music.hideTrackInfo {
		t.Fatal("held controller button toggled track info")
	}

	s.model.Current().Detail = &media.Item{Type: "Audio", Name: "Next track"}
	if !s.dispatchKey(control.MusicTrackInfo) || s.music.hideTrackInfo {
		t.Fatal("keyboard shortcut did not restore track info on the next track")
	}
	if s.dispatchKey(control.MusicTrackInfo.Repeat()) || s.music.hideTrackInfo {
		t.Fatal("held keyboard shortcut toggled track info")
	}
}

func TestSessionCancelRejectsLateNeighbor(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: "Audio"}})
	s.media.pending = true
	canceled := false
	s.media.cancel = func() { canceled = true }
	late := neighborResult{generation: s.media.generation, item: &media.Item{ID: "late", Type: "Audio"}}
	s.handleKey(control.Back)
	if !canceled || s.media.pending || len(s.model.Stack) != 1 {
		t.Fatal("Back did not cancel navigation")
	}
	if s.handleResult(late) || s.model.Current().Detail != nil {
		t.Fatal("late result reopened canceled item")
	}
}

func TestSessionRejectsStaleAuthAndSelection(t *testing.T) {
	s := testSession(t)
	s.connection.generation = 2
	s.selection.generation = 3
	s.setup = rendering.SetupPresentation{Kind: rendering.SetupApproval, Code: "current"}
	for _, r := range []workerResult{
		authCodeResult{generation: 1, presentation: rendering.SetupPresentation{Code: "stale"}},
		selectionResult{generation: 2, update: selectionUpdate{kind: selectionDetails, detail: &media.Item{ID: "stale"}}},
		selectionResult{generation: 2, update: selectionUpdate{kind: selectionArtwork, art: artUpdate{kind: "cover", total: 1}}},
	} {
		if s.handleResult(r) {
			t.Fatal("stale result requested redraw")
		}
	}
	if s.setup.Code != "current" || s.model.Current().Detail != nil || s.selection.current.artwork.Covers != nil {
		t.Fatal("stale result changed current screen")
	}
}

// These handler tests only clear output. Rendering has separate contract tests.
type sessionTestOutput struct{ videoout.Output }

func (sessionTestOutput) Clear() {}

func setupMusicSession(t *testing.T) *browserSession {
	t.Helper()
	s := testSession(t)
	tracks := []media.Item{
		{ID: "first", Name: "First", Type: "Audio"},
		{ID: "second", Name: "Second", Type: "Audio"},
	}
	s.model.Current().Location.Kind = "items"
	s.model.Current().Page.Items = tracks
	s.model.Key(control.Open)
	s.startPlayback(nil, false)
	return s
}

func receiveNeighbor(t *testing.T, s *browserSession) neighborResult {
	t.Helper()
	select {
	case r := <-s.events:
		neighbor, ok := r.(neighborResult)
		if !ok {
			t.Fatalf("unexpected result: %+v", r)
		}
		return neighbor
	case <-time.After(time.Second):
		t.Fatal("neighbor request did not complete")
		return neighborResult{}
	}
}

func TestMusicQueueSurvivesDecoderCompletion(t *testing.T) {
	s := setupMusicSession(t)
	now := time.Now()
	s.controller.Key(control.ToggleControls, now)
	if !s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id}) {
		t.Fatal("track completion did not request a redraw")
	}
	snapshot := s.controller.Snapshot(now)
	scene := sceneFromModel(s.model, snapshot, rendering.SetupPresentation{}, selectionData{}, "", now)
	if snapshot.Active || !scene.Audio || scene.Video || !scene.Playback.ControlsVisible || !s.media.pending {
		t.Fatalf("between-track screen changed: %+v", scene)
	}
	if s.model.Current().Detail.ID != "first" {
		t.Fatal("selection moved before neighbor arrived")
	}
	s.handleNeighbor(receiveNeighbor(t, s))
	if !s.controller.running || !s.model.MusicQueueActive() || s.model.Current().Title != "Second" {
		t.Fatal("next track did not start on the music screen")
	}
	if snapshot.Active || !snapshot.ControlsVisible {
		t.Fatal("starting next track mutated old snapshot")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	s.handleNeighbor(receiveNeighbor(t, s))
	if s.model.MusicQueueActive() || s.controller.running || len(s.model.Stack) != 1 || s.model.Current().Selected != 1 {
		t.Fatal("queue completion did not restore the last track in the list")
	}
}

func TestTrackSelectionWaitsForDecoderExit(t *testing.T) {
	s := setupMusicSession(t)
	s.handleKey("track-next-repeat")
	if s.media.pending {
		t.Fatal("held track input changed tracks")
	}
	s.handleKey(control.TrackNext)
	s.handleNeighbor(receiveNeighbor(t, s))
	if s.media.queued == nil || s.model.Current().Detail.ID != "first" {
		t.Fatal("neighbor selection did not wait for the active decoder")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	parent, _ := s.model.Parent()
	if s.media.queued != nil || s.model.Current().Detail.ID != "second" || parent.Selected != 1 || !s.controller.running {
		t.Fatal("decoder exit did not commit the queued selection and start playback")
	}
	s.handleKey(control.Back)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	if s.model.MusicQueueActive() || len(s.model.Stack) != 1 || s.model.Current().Selected != 1 {
		t.Fatal("stop did not restore the selected track in the list")
	}
}

func TestPlaybackVerticalDirectionsOnlyToggleMenu(t *testing.T) {
	for _, kind := range []string{"Movie", "Episode", "TvChannel", "Audio"} {
		for _, key := range []control.Action{"up", "down"} {
			t.Run(kind+"/"+string(key), func(t *testing.T) {
				s := testSession(t)
				s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: kind}})
				s.controller.item.Type = kind
				s.controller.running = true
				s.controller.state.ProgressSeen = true
				s.controller.state.PlayingVideo = kind != "Audio"
				if kind == "Audio" {
					s.model.StartMusicQueue()
				}
				s.handleKey(key)
				if !s.controller.Snapshot(time.Now()).ControlsVisible {
					t.Fatal("direction did not show menu")
				}
				for i := 0; i < 10; i++ {
					s.handleKey(key + "-repeat")
				}
				if !s.controller.Snapshot(time.Now()).ControlsVisible {
					t.Fatal("held direction toggled menu")
				}
				s.handleKey(key)
				if s.controller.Snapshot(time.Now()).ControlsVisible || s.controller.state.SeekTarget != nil || s.media.pending {
					t.Fatal("direction changed playback or failed to hide menu")
				}
			})
		}
	}
}

func TestMusicSeekingDoesNotChangeTrackOrShowControls(t *testing.T) {
	s := testSession(t)
	s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: "Audio"}})
	s.model.StartMusicQueue()
	s.controller.item.Type = "Audio"
	s.controller.running = true
	s.controller.state.ProgressSeen = true
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		key     control.Action
		seconds int
	}{{"seek-backward", -10}, {"seek-forward", 10}, {"seek-forward-repeat", 10}} {
		s.dispatchKeyAt(tc.key, now)
		now = now.Add(250 * time.Millisecond)
		select {
		case c := <-s.controller.active.controls:
			if c.Kind != "seek" || c.Seconds != tc.seconds {
				t.Fatal(c)
			}
		default:
			t.Fatal("seek command missing")
		}
	}
	if s.media.pending || s.controller.Snapshot(time.Now()).ControlsVisible {
		t.Fatal("seeking changed track or showed menu")
	}
}

func TestPlaylistPauseSurvivesLocalTransition(t *testing.T) {
	for _, phase := range []string{"resolving", "stopping", "between_tracks"} {
		for _, input := range []struct {
			name   string
			apply  func(*browserSession)
			paused bool
		}{
			{"remote_pause", func(s *browserSession) { s.handleRemote(remote.Command{Kind: remote.Pause}) }, true},
			{"remote_pause_toggle", func(s *browserSession) {
				s.handleRemote(remote.Command{Kind: remote.Pause})
				s.handleRemote(remote.Command{Kind: remote.TogglePause})
			}, false},
			{"remote_resume_toggle", func(s *browserSession) {
				s.handleRemote(remote.Command{Kind: remote.Resume})
				s.handleRemote(remote.Command{Kind: remote.TogglePause})
			}, true},
			{"local_toggle", func(s *browserSession) { s.handleKey(control.Open) }, true},
			{"local_two_toggles", func(s *browserSession) { s.handleKey(control.Open); s.handleKey(control.Open) }, false},
		} {
			t.Run(phase+"/"+input.name, func(t *testing.T) {
				s := setupMusicSession(t)
				s.model.Stack[len(s.model.Stack)-2].Location.Kind = "playlist"
				old := s.controller.active.id
				s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: old, Ticks: 10000000})
				if phase == "between_tracks" {
					s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old})
				} else {
					s.handleRemote(remote.Command{Kind: remote.Next})
					if phase == "stopping" {
						s.handleNeighbor(receiveNeighbor(t, s))
					}
				}
				input.apply(s)
				if phase != "stopping" {
					s.handleNeighbor(receiveNeighbor(t, s))
				}
				if phase != "between_tracks" {
					s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old})
				}
				s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: s.controller.active.id, Ticks: 1})
				if s.controller.item.ID != "second" || s.controller.wantsPause() != input.paused {
					t.Fatalf("next item=%q paused=%v, want paused=%v", s.controller.item.ID, s.controller.wantsPause(), input.paused)
				}
				if input.paused {
					expectCommand(t, s.controller.active.controls, playback.SetPaused)
				}
				if len(s.controller.active.controls) != 0 {
					t.Fatal("unexpected command reached replacement")
				}
			})
		}
	}
}

func TestNextAndPreviousStartPlayingAfterPausedItem(t *testing.T) {
	for _, queue := range []string{"library", "playlist", "remote"} {
		for _, command := range []remote.Kind{remote.Next, remote.Previous} {
			t.Run(queue+"/"+string(command), func(t *testing.T) {
				s := testSession(t)
				kind := "Audio"
				if queue == "playlist" || queue == "remote" {
					kind = "Movie"
				}
				items := []media.Item{{ID: "first", Type: kind}, {ID: "middle", Type: kind}, {ID: "last", Type: kind}}
				v := s.model.Current()
				v.Location.Kind = "items"
				if queue == "playlist" {
					v.Location.Kind = "playlist"
				}
				v.Page.Items = items
				v.Selected = 1
				s.model.Key(control.Open)
				s.startPlayback(nil, false)
				if queue == "remote" {
					s.adoptLocalQueue()
					s.playbackQueue.replace(items, 1)
				}
				old := s.controller.active.id
				s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: old, Ticks: 10000000})
				setControllerPaused(t, s.controller, true, time.Now())
				s.handleRemote(remote.Command{Kind: command})
				if queue == "library" || queue == "playlist" {
					s.handleNeighbor(receiveNeighbor(t, s))
				}
				s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old})
				s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: s.controller.active.id, Ticks: 1})
				want := "last"
				if command == remote.Previous {
					want = "first"
				}
				if s.controller.item.ID != want || s.controller.wantsPause() || len(s.controller.active.controls) != 0 {
					t.Fatalf("next item=%q paused=%v: navigation inherited the previous pause", s.controller.item.ID, s.controller.wantsPause())
				}
			})
		}
	}
}

func TestCanceledPlaylistTransitionDiscardsPause(t *testing.T) {
	s := setupMusicSession(t)
	s.model.Stack[len(s.model.Stack)-2].Location.Kind = "playlist"
	old := s.controller.active.id
	s.handleRemote(remote.Command{Kind: remote.Next})
	result := receiveNeighbor(t, s)
	s.handleRemote(remote.Command{Kind: remote.Pause})
	s.handleRemote(remote.Command{Kind: remote.Stop})
	if s.handleNeighbor(result) {
		t.Fatal("stopped transition accepted late item")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old})
	if s.controller.running || s.localPlaybackPending() {
		t.Fatal("canceled playback remained active")
	}
	s.model.Key(control.Open)
	s.startPlayback(nil, false)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: s.controller.active.id, Ticks: 1})
	if s.wantsPause() || len(s.controller.active.controls) != 0 {
		t.Fatal("new playback inherited canceled pause")
	}
}

func TestPlaybackFailureUsesReadableBanner(t *testing.T) {
	for _, queued := range []bool{false, true} {
		for _, kind := range []string{"Movie", "Audio", "TvChannel"} {
			t.Run(fmt.Sprintf("%s/queue=%v", kind, queued), func(t *testing.T) {
				s := testSession(t)
				item := media.Item{ID: "item", Type: kind}
				s.model.Stack = append(s.model.Stack, View{Detail: &item})
				s.controller.item = item
				s.playbackQueue.active = queued
				s.playbackQueue.returnDepth = 1
				before := time.Now()
				err := fmt.Errorf("start: %w", playback.ErrStartupTimeout)
				if !s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id, Err: err}) {
					t.Fatal("failure did not return to browsing")
				}
				if s.controller.running || s.playbackQueue.active || s.model.Notice != "" {
					t.Fatal("failure retained playback or single-line notice")
				}
				if s.message.Header != "Playback didn't start" || s.message.Text != "The stream did not start in time. Try playing it again. If this keeps happening, check your media server." {
					t.Fatalf("unexpected message: %+v", s.message)
				}
				if s.message.Until.Before(before.Add(8*time.Second)) || s.message.Until.After(time.Now().Add(8*time.Second)) {
					t.Fatal("recovery guidance does not stay visible for eight seconds")
				}
				// Retrying must not display the previous failure over the new stream.
				s.model.Stack = append(s.model.Stack, View{Detail: &item})
				s.startPlayback(nil, false)
				if s.message.Text != "" {
					t.Fatal("retry retained failure banner")
				}
			})
		}
	}
}

func TestPlaybackFailureHidesRawErrorsAndIgnoresStaleEvents(t *testing.T) {
	s := testSession(t)
	err := errors.New("private stream URL and response")
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id + 1, Err: playback.ErrStartupTimeout})
	if s.message.Text != "" || !s.controller.running {
		t.Fatal("stale decoder replaced current playback with an error")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id, Err: err})
	if s.message.Header != "Playback didn't start" || s.message.Text != "Could not open this stream. Try again." {
		t.Fatal("non-timeout failure exposed provider text or lost retry guidance")
	}
}

func TestReportingWarningPreservesQueueAdvancement(t *testing.T) {
	for _, queue := range []string{"album", "playlist", "remote"} {
		t.Run(queue, func(t *testing.T) {
			s := testSession(t)
			kind := "Audio"
			if queue == "playlist" || queue == "remote" {
				kind = "Movie"
			}
			items := []media.Item{{ID: "first", Type: kind}, {ID: "second", Type: kind}}
			v := s.model.Current()
			v.Location.Kind = "items"
			if queue == "playlist" {
				v.Location.Kind = "playlist"
			}
			v.Page.Items = items
			s.model.Key(control.Open)
			s.startPlayback(nil, false)
			if queue == "remote" {
				s.adoptLocalQueue()
				s.playbackQueue.replace(items, 0)
			}
			s.controller.state.ControlsUntil = time.Now().Add(time.Hour)
			old := s.controller.active.id
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old, Err: fmt.Errorf("report: %w", playback.ErrProgress)})
			if queue == "album" || queue == "playlist" {
				if !s.media.pending {
					t.Fatal("reporting warning stopped local advancement")
				}
				s.handleNeighbor(receiveNeighbor(t, s))
			}
			if !s.controller.running || s.controller.item.ID != "second" {
				t.Fatal("reporting warning stopped next item")
			}
			if s.message.Header != "Progress update failed" || !time.Now().Before(s.message.Until) {
				t.Fatal("track change erased reporting warning")
			}
			warning := s.message
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old, Err: playback.ErrProgress})
			if s.message != warning {
				t.Fatal("stale completion extended warning")
			}
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id, Err: playback.ErrInterrupted})
			if s.controller.running || s.playbackQueue.active || s.model.MusicQueueActive() {
				t.Fatal("decoder failure continued queue")
			}
			if s.message.preserveOnPlayback {
				t.Fatal("playback failure retained warning policy")
			}
			s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{ID: "retry", Type: "Audio"}})
			s.startPlayback(nil, false)
			if s.message.Text != "" {
				t.Fatal("retry retained failure")
			}
		})
	}
}

func TestReportingWarningDoesNotRestartStoppedPlayback(t *testing.T) {
	s := setupMusicSession(t)
	s.controller.stopByUser()
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id, Err: playback.ErrProgress})
	if s.controller.running || s.media.pending || s.model.MusicQueueActive() {
		t.Fatal("warning restarted stopped playback")
	}
}

// seasonRequestServer verifies the redirect reaches the shared provider boundary.
type seasonRequestServer struct {
	media.Server
	requests chan media.Location
}

func (s seasonRequestServer) List(_ context.Context, loc media.Location, _, _ int) (media.Page, error) {
	s.requests <- loc
	return media.Page{}, nil
}

func TestSeasonPageStartsEpisodeRequestWithoutAnotherKey(t *testing.T) {
	s := testSession(t)
	s.ctx = t.Context()
	requests := make(chan media.Location, 1)
	s.client = seasonRequestServer{requests: requests}
	s.model.Stack = append(s.model.Stack, View{Title: "Show", Location: media.Location{Kind: "seasons", SeriesID: "show"}})
	request := s.model.Load(0)
	if !s.handlePage(pageResult{request: *request, page: media.Page{Items: []media.Item{{ID: "season", Name: "Season 1", Type: "Season"}}}}) {
		t.Fatal("season result rejected")
	}
	select {
	case loc := <-requests:
		if loc.Kind != "episodes" || loc.ParentID != "season" || loc.SeriesID != "show" {
			t.Fatalf("unexpected request: %+v", loc)
		}
	case <-time.After(time.Second):
		t.Fatal("no automatic episode request")
	}
	if s.model.Current().Location.Kind != "episodes" || !s.model.Current().Loading || len(s.model.Stack) != 2 {
		t.Fatal("season list remained in navigation")
	}
	s.requests.cancel()
}

func TestPlaybackTrackButtonsChangeQueueOnce(t *testing.T) {
	for _, kind := range []string{"Movie", "Episode", "Audio"} {
		t.Run(kind, func(t *testing.T) {
			s := testSession(t)
			s.applyQueueItems(remote.Command{PlayMode: "now", StartIndex: 1}, []media.Item{
				{ID: "first", Type: kind}, {ID: "middle", Type: kind}, {ID: "last", Type: kind},
			})
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
			for _, step := range []struct {
				key  control.Action
				want string
			}{{control.TrackNext, "last"}, {control.TrackPrevious, "middle"}} {
				s.handleKey(step.key)
				s.handleKey(step.key.Repeat())
				if s.playbackQueue.queue.Current().ID != step.want {
					t.Fatal("track button did not change exactly one item")
				}
				s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
				if s.controller.item.ID != step.want || s.controller.Snapshot(time.Now()).ControlsVisible {
					t.Fatal("queue change failed or opened controls")
				}
			}
		})
	}
}

func TestTrackButtonsAtQueueBoundaryLeavePlaybackAlone(t *testing.T) {
	s := setupMusicSession(t)
	s.model.Stack[0].Page.Items = s.model.Stack[0].Page.Items[:1]
	s.adoptLocalQueue()
	for _, key := range []control.Action{control.TrackPrevious, control.TrackNext} {
		if s.handleKey(key) || s.media.pending || s.media.nextTrack != 0 || s.playbackQueue.switching {
			t.Fatalf("%s started a change for a one-track queue", key)
		}
		if s.controller.stoppedByUser || s.playbackQueue.queue.Current().ID != "first" {
			t.Fatalf("%s interrupted the current track", key)
		}
	}
}

func TestMusicTrackButtonChangesTrackWithoutOpeningControls(t *testing.T) {
	s := setupMusicSession(t)
	s.handleKey(control.TrackNext)
	s.handleKey(control.TrackNext.Repeat())
	s.handleNeighbor(receiveNeighbor(t, s))
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	if s.model.Current().Detail.ID != "second" || s.controller.Snapshot(time.Now()).ControlsVisible {
		t.Fatal("Next track did not advance one music track without opening controls")
	}
}

func TestLiveTVIgnoresSeeking(t *testing.T) {
	s := testSession(t)
	s.controller.item.Type = "TvChannel"
	for _, key := range []control.Action{control.Previous, control.Next, control.Next.Repeat(), control.SeekBackward, control.SeekForward, control.SeekForward.Repeat()} {
		s.handleKey(key)
	}
	if s.controller.state.SeekTarget != nil || len(s.controller.active.controls) != 0 {
		t.Fatal("Live TV accepted a seek")
	}
}

func TestPlaybackDirectionsSeekInsteadOfChangingItems(t *testing.T) {
	for _, kind := range []string{"Movie", "Episode", "Audio"} {
		t.Run(kind, func(t *testing.T) {
			s := testSession(t)
			s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{ID: "current", Type: kind}})
			s.controller.item.Type = kind
			if kind == "Audio" {
				s.model.StartMusicQueue()
			}
			s.handleKey(control.Next)
			if kind == "Audio" {
				select {
				case command := <-s.controller.active.controls:
					if command.Kind != "seek" || command.Seconds != 10 {
						t.Fatal("Right did not seek music forward ten seconds", command)
					}
				default:
					t.Fatal("Right did not seek music")
				}
				s.handleKey(control.Previous)
				if command := <-s.controller.active.controls; command.Kind != "seek" || command.Seconds != -10 {
					t.Fatal("Left did not seek music backward ten seconds", command)
				}
			} else {
				if target := s.controller.state.SeekTarget; target == nil || *target != 320000000 {
					t.Fatal("Right did not seek video forward thirty seconds", target)
				}
				s.handleKey(control.Previous)
				if target := s.controller.state.SeekTarget; target == nil || *target != 20000000 {
					t.Fatal("Left did not reverse the pending seek", target)
				}
			}
			if s.media.pending || s.controller.Snapshot(time.Now()).ControlsVisible || s.model.Current().Detail.ID != "current" {
				t.Fatal("direction changed item or toggled controls")
			}
		})
	}
}

func TestPauseAndResumeIndicator(t *testing.T) {
	for _, kind := range []string{"Audio", "Movie"} {
		t.Run(kind, func(t *testing.T) {
			s := testSession(t)
			s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{Type: kind}})
			s.controller.item.Type = kind
			if kind == "Audio" {
				s.model.StartMusicQueue()
			}
			start := time.Unix(100, 0)
			check := func(at time.Time, want rendering.TransportIndicator) {
				t.Helper()
				if got := s.controller.Snapshot(at).Transport; got != want {
					t.Fatalf("at %v: indicator %v, want %v", at.Sub(start), got, want)
				}
			}
			check(start, rendering.TransportHidden)
			s.dispatchKeyAt(control.Open, start)
			check(start, rendering.TransportPause)
			for _, step := range []struct {
				age     time.Duration
				opacity uint8
			}{
				{0, 255}, {1400 * time.Millisecond, 255}, {1450 * time.Millisecond, 128}, {1475 * time.Millisecond, 64}, {1500 * time.Millisecond, 0},
			} {
				if got := s.controller.Snapshot(start.Add(step.age)).TransportOpacity; got != step.opacity {
					t.Fatalf("after %v opacity=%d, want %d", step.age, got, step.opacity)
				}
			}
			check(start.Add(1500*time.Millisecond), rendering.TransportHidden)
			resume := start.Add(2 * time.Second)
			s.dispatchKeyAt(control.Open, resume)
			check(resume, rendering.TransportPlay)
			again := resume.Add(1450 * time.Millisecond)
			s.dispatchKeyAt(control.Open, again)
			if s.controller.Snapshot(again).TransportOpacity != 255 {
				t.Fatal("new pause did not reset the fade")
			}
			check(resume.Add(1500*time.Millisecond), rendering.TransportPause)
			check(again.Add(1500*time.Millisecond), rendering.TransportHidden)
		})
	}
}
