package browser

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
)

func TestRemoteCommandsIgnoreMenusAndPreserveLabels(t *testing.T) {
	s := testSession(t)
	s.about.Visible = true
	s.controller.picker.visible = true
	s.handleRemote(remote.Command{Kind: remote.Pause})
	expectCommand(t, s.controller.active.controls, "set-pause")
	s.handleRemote(remote.Command{Kind: remote.Pause})
	expectCommand(t, s.controller.active.controls, "set-pause")
	s.handleRemote(remote.Command{Kind: remote.Resume})
	expectCommand(t, s.controller.active.controls, "resume")
	if s.controller.wantsPause() {
		t.Fatal("remote pause scheduled an extra toggle")
	}
	s.handleRemote(remote.Command{Kind: remote.Stop})
	if !s.controller.stoppedByUser || s.model.Quit {
		t.Fatal("Stop did not target playback")
	}
}

func TestRemoteQueueSwitchesOnceAndAdvancesOnCompletion(t *testing.T) {
	s := testSession(t)
	items := []media.Item{{ID: "a", Type: "Audio", Name: "A"}, {ID: "b", Type: "Audio", Name: "B"}, {ID: "c", Type: "Audio", Name: "C"}}
	s.applyQueueItems(remote.Command{PlayMode: "now", StartIndex: 1}, items)
	if !s.playbackQueue.switching {
		t.Fatal("replacement skipped cleanup")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
	if s.controller.item.ID != "b" {
		t.Fatal("StartIndex ignored")
	}
	s.handleRemote(remote.Command{Kind: remote.Previous})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
	if s.controller.item.ID != "a" {
		t.Fatal("previous required multiple presses")
	}
	s.handleRemote(remote.Command{Kind: remote.Repeat, Repeat: remote.RepeatOne})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 3})
	if s.controller.item.ID != "a" || !s.controller.running {
		t.Fatal("repeat one failed")
	}
	s.handleRemote(remote.Command{Kind: remote.Next})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 4})
	if s.controller.item.ID != "b" {
		t.Fatal("explicit Next did not override repeat one")
	}
	s.handleRemote(remote.Command{Kind: remote.Stop})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 5})
	if s.playbackQueue.active || s.controller.running || len(s.model.Stack) != 1 {
		t.Fatal("Stop did not restore browsing")
	}
}

func TestRapidNextAccumulatesAndStopCancelsReplacement(t *testing.T) {
	s := testSession(t)
	s.applyQueueItems(remote.Command{PlayMode: "now"}, []media.Item{{ID: "a", Type: "Audio"}, {ID: "b", Type: "Audio"}, {ID: "c", Type: "Audio"}})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
	s.handleRemote(remote.Command{Kind: remote.Next})
	s.handleRemote(remote.Command{Kind: remote.Next})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
	if s.controller.item.ID != "c" {
		t.Fatal("rapid next lost a command")
	}
	s.handleRemote(remote.Command{Kind: remote.Previous})
	s.handleRemote(remote.Command{Kind: remote.Stop})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 3})
	if s.controller.running {
		t.Fatal("stopped replacement reopened playback")
	}
}

func TestRemoteSeekAndPauseDuringHandoff(t *testing.T) {
	f := newControllerFixture(t)
	target := int64(90 * 10000000)
	f.c.SeekTo(target, f.now)
	f.c.Tick(f.now.Add(time.Second))
	f.c.SetPaused(true)
	if !f.c.wantsPause() {
		t.Fatal("lost remote pause intent")
	}
	f.c.SetPaused(false)
	if f.c.wantsPause() {
		t.Fatal("lost remote resume intent")
	}
	f.c.SeekTo(target+10000000, f.now.Add(time.Second))
	if f.c.seekPhase != seekRetargeting {
		t.Fatal("did not retarget")
	}
	live := newControllerFixture(t)
	live.c.item.Type = "TvChannel"
	live.c.SeekTo(target, live.now)
	if live.c.state.SeekTarget != nil {
		t.Fatal("Live TV accepted seek")
	}
}

func TestRemoteMessageUsesSharedOverlay(t *testing.T) {
	now := time.Now()
	scene := rendering.Scene{Now: now, Video: true, Playback: rendering.PlaybackPresentation{Active: true}, Message: rendering.MessagePresentation{Text: "Remote message", Until: now.Add(time.Second)}}
	renderer := rendering.NewRenderer()
	frame := renderer.Render(640, 240, scene)
	visible := append([]byte(nil), frame.Overlay...)
	scene.Now = now.Add(2 * time.Second)
	frame = renderer.Render(640, 240, scene)
	if bytes.Equal(visible, frame.Overlay) {
		t.Fatal("banner did not expire")
	}
}

func TestCanceledRemoteResultDoesNotStartPlayback(t *testing.T) {
	s := testSession(t)
	s.cancelQueueRequests()
	if (remoteItemsResult{generation: 0, items: []media.Item{{ID: "stale", Type: "Audio"}}}).apply(s) {
		t.Fatal("stale result accepted")
	}
	s.remote.generation = 2
	if (remoteCommandResult{generation: 1, command: remote.Command{Kind: remote.Stop}}).apply(s) {
		t.Fatal("old account command accepted")
	}
}

func TestLocalBackClosesPickerBeforeRemoteQueue(t *testing.T) {
	s := testSession(t)
	s.playbackQueue.active = true
	s.controller.picker.visible = true
	s.handleKey(control.Back)
	if s.controller.stoppedByUser || s.controller.picker.visible {
		t.Fatal("Back stopped playback instead of closing View")
	}
}

func TestLocalLiveQueueReturnsToChannelList(t *testing.T) {
	s := testSession(t)
	s.controller.item.Type = "TvChannel"
	s.model.Stack = append(s.model.Stack, View{Title: "Channels"}, View{Detail: &s.controller.item})
	s.adoptLocalQueue()
	s.endQueue()
	if len(s.model.Stack) != 2 || s.model.Current().Title != "Channels" {
		t.Fatal("live queue retained channel detail")
	}
}

func TestQueueReorderKeepsCurrentDecoder(t *testing.T) {
	s := testSession(t)
	items := []media.Item{{ID: "a", Type: "Audio"}, {ID: "b", Type: "Audio"}}
	s.applyQueueItems(remote.Command{PlayMode: "now"}, items)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
	active := s.controller.active.id
	s.applyQueueItems(remote.Command{PlayMode: "now", StartIndex: 1}, []media.Item{items[1], items[0]})
	if s.controller.active.id != active || s.playbackQueue.switching || s.controller.stoppedByUser {
		t.Fatal("queue reorder restarted the decoder")
	}
}

func TestLocalQueueKeepsSelectedLibraryTrack(t *testing.T) {
	s := testSession(t)
	items := []media.Item{{ID: "a", Type: "Audio"}, {ID: "b", Type: "Audio"}}
	s.controller.item = items[0]
	s.model.Stack = append(s.model.Stack, View{Page: media.Page{Items: items}}, View{Detail: &items[0]})
	s.adoptLocalQueue()
	s.moveQueue(1, false)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
	s.handleRemote(remote.Command{Kind: remote.Stop})
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
	if s.model.Current().Selected != 1 {
		t.Fatal("returning to library lost track selection")
	}
}

func TestCatalogCancellationPreservesPlaybackAndRejectsLocalResult(t *testing.T) {
	s := testSession(t)
	s.controller.item = media.Item{ID: "current", Type: "Audio"}
	remoteCtx, cancelRemote := context.WithCancel(context.Background())
	localCtx, cancelLocal := context.WithCancel(context.Background())
	defer cancelRemote()
	defer cancelLocal()
	s.remoteRequests.cancel = cancelRemote
	s.localQueue.cancel = cancelLocal
	s.remoteRequests.resolving = true
	s.remoteRequests.requests = []remote.Command{{Kind: remote.Play, PlayMode: remote.PlayNext}}
	s.cancelQueueRequests()
	if remoteCtx.Err() == nil || localCtx.Err() == nil || s.remoteRequests.resolving || len(s.remoteRequests.requests) != 0 {
		t.Fatal("catalog work survived cancellation")
	}
	result := localQueueResult{generation: 0, itemID: "current", queue: localCatalog{items: []media.Item{s.controller.item}}}
	result.apply(s)
	if s.playbackQueue.active || !s.controller.running || s.controller.stoppedByUser {
		t.Fatal("stale local result changed playback or installed a queue")
	}
}

func TestRemoteAudioTargetBecomesRelativeDecoderOffset(t *testing.T) {
	f := newControllerFixture(t)
	f.c.item.Type = "Audio"
	f.c.state.PositionTicks = 60 * 10000000
	setControllerPaused(t, f.c, true, f.now)
	for _, tc := range []struct {
		target int64
		offset int
	}{{90 * 10000000, 30}, {23 * 10000000, -37}} {
		f.c.SeekTo(tc.target, f.now)
		select {
		case command := <-f.c.active.controls:
			if command.Kind != playback.SeekAudioRelative || command.Seconds != tc.offset {
				t.Fatal(command)
			}
		default:
			t.Fatal("remote audio seek was not sent")
		}
		if !f.c.state.Paused || len(f.calls) != 1 {
			t.Fatal("remote audio seek changed pause or reloaded media")
		}
	}
}

func TestRemotePauseDuringQueueHandoffUsesNextTrackIntent(t *testing.T) {
	for _, oldPaused := range []bool{false, true} {
		prefix := "from_playing/"
		if oldPaused {
			prefix = "from_paused/"
		}
		for _, tc := range []struct {
			name       string
			commands   []remote.Kind
			wantPaused bool
		}{
			{"pause_then_toggle", []remote.Kind{remote.Pause, remote.TogglePause}, false},
			{"two_toggles", []remote.Kind{remote.TogglePause, remote.TogglePause}, false},
			{"resume_then_toggle", []remote.Kind{remote.Resume, remote.TogglePause}, true},
			{"repeated_pause", []remote.Kind{remote.Pause, remote.Pause}, true},
			{"toggle", []remote.Kind{remote.TogglePause}, true},
		} {
			t.Run(prefix+tc.name, func(t *testing.T) {
				s := testSession(t)
				setControllerPaused(t, s.controller, oldPaused, time.Now())
				old := s.controller.active
				s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow}, []media.Item{{ID: "next", Type: "Audio"}})
				if !s.playbackQueue.switching {
					t.Fatal("test did not enter queue handoff")
				}
				for _, kind := range tc.commands {
					s.handleRemote(remote.Command{Kind: kind})
				}
				if len(old.controls) != 0 {
					t.Fatal("handoff commands reached the outgoing decoder")
				}
				s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: old.id})
				s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: s.controller.active.id, Ticks: 1})
				if s.controller.item.ID != "next" || s.controller.wantsPause() != tc.wantPaused {
					t.Fatalf("next item=%q paused=%v, want paused=%v", s.controller.item.ID, s.controller.wantsPause(), tc.wantPaused)
				}
				if tc.wantPaused {
					expectCommand(t, s.controller.active.controls, playback.SetPaused)
				}
				if len(s.controller.active.controls) != 0 {
					t.Fatal("replacement received unexpected controls")
				}
			})
		}
	}
}

func TestRemoteQueueResumesInterruptedListing(t *testing.T) {
	for _, switching := range []bool{false, true} {
		s := testSession(t)
		s.controller.running = false
		s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "items", ParentID: "films", Collection: "movies"}})
		req := s.model.Load(0)
		if switching {
			req = s.model.cycleLibraryView(media.FolderListing, time.Now())
		}
		server := folderTestServer{total: 2}
		s.client = server
		s.load(req)
		late := receiveOptionsResult(t, s).(pageResult)
		// Keep the result queued until the cast has taken ownership of the screen.
		s.client = nil
		s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow}, []media.Item{{ID: "song", Type: "Audio"}})
		s.handleRemote(remote.Command{Kind: remote.Stop})
		s.client = server
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
		if late.apply(s) {
			t.Fatal("stale response replaced the restored view")
		}
		resumed := receiveOptionsResult(t, s).(pageResult)
		s.client = nil
		if !resumed.apply(s) || s.model.Current().Location != req.Location || s.model.Current().Loading || s.model.Current().fetching || s.model.Current().Item() == nil {
			t.Fatalf("listing not restored after cast: %+v", s.model.Current())
		}
		s.requests.cancel()
	}
}

func TestQueueEndsBetweenSeekDecoders(t *testing.T) {
	for _, action := range []string{"back", "stop", "failed seek"} {
		t.Run(action, func(t *testing.T) {
			s := testSession(t)
			c, now := s.controller, time.Now()
			s.openQueueView()
			s.playbackQueue.replace([]media.Item{c.item, {ID: "next", Type: "Movie"}}, 0)
			s.model.Current().Detail = &c.item
			c.Key(control.SeekForward, now)
			c.Tick(now.Add(time.Second))
			s.handlePlayback(PlaybackEvent{Kind: PlaybackPrepared, ID: 2})
			c.Key(control.SeekForward, now.Add(time.Second))
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
			if c.active.id != 0 || !c.running {
				t.Fatal("expected a retargeted seek between decoders")
			}
			switch action {
			case "back":
				s.handleKey(control.Back)
			case "stop":
				s.handleRemote(remote.Command{Kind: remote.Stop})
			case "failed seek":
				c.Tick(now.Add(2 * time.Second))
				s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 3, Err: errors.New("replacement unavailable")})
				if s.message.Text == "" {
					t.Fatal("failed seek did not report an error")
				}
			}
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
			if s.playbackQueue.active || c.running || len(s.model.Stack) != 1 {
				t.Fatal("queue or player view left open")
			}
		})
	}
}

func TestNextWhileSeekingPlaylist(t *testing.T) {
	for _, between := range []bool{false, true} {
		s := testSession(t)
		c, now := s.controller, time.Now()
		item := c.item
		next := media.Item{ID: "next", Type: "Movie"}
		s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "playlist"}, Page: media.Page{Items: []media.Item{item, next}}}, View{Detail: &item})
		c.Key(control.SeekForward, now)
		c.Tick(now.Add(time.Second))
		if between {
			s.handlePlayback(PlaybackEvent{Kind: PlaybackPrepared, ID: 2})
			c.Key(control.SeekForward, now.Add(time.Second))
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
		}
		s.handleKey(control.TrackNext)
		receiveNeighbor(t, s).apply(s)
		if !between {
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
		}
		s.handlePlayback(PlaybackEvent{Kind: PlaybackPrepared, ID: 2})
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
		if !c.running || c.item.ID != next.ID || c.pending.id != 0 || s.media.queued != nil {
			t.Fatal("seek took precedence over explicit Next")
		}
	}
}

func TestBackCancelsRemoteTakeover(t *testing.T) {
	for _, adopted := range []bool{false, true} {
		s := testSession(t)
		local := s.controller.item
		s.model.Stack = append(s.model.Stack, View{Title: local.Name, Detail: &local})
		if adopted {
			s.adoptLocalQueue()
		}
		s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow}, []media.Item{{ID: "cast", Type: "Movie"}})
		s.handleKey(control.Back)
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
		if s.controller.running || s.playbackQueue.active || len(s.model.Stack) != 2 || s.model.Current().Detail != &local {
			t.Fatalf("Back failed to cancel cast or restore local preview (adopted=%v)", adopted)
		}
	}
}

func TestRemoteTakeoverReturnsToList(t *testing.T) {
	for _, item := range []media.Item{{ID: "live", Type: "TvChannel"}, {ID: "song", Type: "Audio"}} {
		s := testSession(t)
		s.controller.item = item
		s.model.Stack = append(s.model.Stack, View{Title: "List", Page: media.Page{Items: []media.Item{item}}})
		s.model.Key(control.Open)
		if item.Type == "Audio" {
			s.model.StartMusicQueue()
		}
		s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow}, []media.Item{{ID: "cast", Type: "Movie"}})
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
		if !s.controller.running || s.controller.item.ID != "cast" {
			t.Fatal("cast did not start")
		}
		s.handleRemote(remote.Command{Kind: remote.Stop})
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
		if len(s.model.Stack) != 2 || s.model.Current().Title != "List" || s.model.Current().Detail != nil || s.model.MusicQueueActive() {
			t.Fatalf("cast stranded an idle %s player", item.Type)
		}
	}
}

func TestRemoteTransportIgnoresIdlePlaylistPreview(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	items := []media.Item{{ID: "first", Type: "Movie"}, {ID: "second", Type: "Movie"}, {ID: "third", Type: "Movie"}}
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "playlist"}, Page: media.Page{Items: items}, Selected: 1})
	s.model.Key(control.Open)
	preview := s.model.Current().Detail
	for _, kind := range []remote.Kind{remote.Previous, remote.Next, remote.Stop} {
		s.handleRemote(remote.Command{Kind: kind})
		if s.media.pending || s.controller.running || preview == nil || s.model.Current().Detail != preview {
			t.Fatalf("%v changed an idle preview", kind)
		}
	}
	s.startPlayback(nil, false)
	if !s.prepareScene(time.Now()).Playback.QueueNavigation || !s.handleRemote(remote.Command{Kind: remote.Next}) {
		t.Fatal("playing playlist lost track navigation")
	}
	receiveNeighbor(t, s).apply(s)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
	if s.controller.item.ID != "third" || !s.controller.running {
		t.Fatal("remote Next failed during playback")
	}
}

func TestRemoteQueuePreservesAdoptedMoviePreview(t *testing.T) {
	for _, mode := range []remote.PlayMode{remote.PlayNext, remote.PlayLast, remote.PlayNow} {
		t.Run(string(mode), func(t *testing.T) {
			s := testSession(t)
			movie := s.controller.item
			s.model.Stack = append(s.model.Stack, View{Title: movie.Name, Detail: &movie})
			s.adoptLocalQueue()
			items := []media.Item{{ID: "song", Type: "Audio", Name: "Song"}}
			if mode == remote.PlayNow {
				items = append([]media.Item{movie}, items...)
			}
			s.applyQueueItems(remote.Command{PlayMode: mode}, items)
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
			if !s.controller.running || s.controller.item.ID != "song" {
				t.Fatal("queue did not advance")
			}
			s.handleRemote(remote.Command{Kind: remote.Stop})
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 2})
			if len(s.model.Stack) != 2 || s.model.Current().Detail != &movie {
				t.Fatal("queue replaced original movie preview")
			}
		})
	}
}

func TestRepeatKeepsOriginalMoviePreview(t *testing.T) {
	s := testSession(t)
	movie := s.controller.item
	s.model.Stack = append(s.model.Stack, View{Detail: &movie})
	s.adoptLocalQueue()
	s.playbackQueue.queue.SetRepeat(remote.RepeatOne)
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: 1})
	if !s.controller.running || len(s.model.Stack) != 2 || s.model.Current().Detail != &movie {
		t.Fatal("repeating the current movie replaced its preview")
	}
}

func TestRemoteRepeatAdoptsVideoPlaylistAtSelectedRow(t *testing.T) {
	for _, stage := range []string{"playing", "looking up next", "stopping decoder"} {
		t.Run(stage, func(t *testing.T) {
			s := playlistSession(t, "Movie", "Movie")
			s.model.Stack[0].Page.Items[1].ID = "second"
			s.remote.source = &playlistRemote{}
			s.prepareLocalQueue()
			if stage != "playing" {
				s.changeTrack(1)
			}
			if stage == "stopping decoder" {
				receiveNeighbor(t, s).apply(s)
			}
			s.handleRemote(remote.Command{Kind: remote.Repeat, Repeat: remote.RepeatAll})
			if stage == "looking up next" {
				receiveNeighbor(t, s).apply(s)
			}
			for _, want := range []string{"second", "duplicate"} {
				s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
				if !s.controller.running || s.controller.item.ID != want || s.media.changing() {
					t.Fatalf("expected %s, got %s with queue %+v", want, s.controller.item.ID, s.playbackQueue.queue.Snapshot())
				}
			}
			s.stopPlayback()
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
			if len(s.model.Stack) != 1 || s.model.Current().Location.Kind != "playlist" {
				t.Fatal("stop did not return to the playlist")
			}
		})
	}
}

func TestRemoteSongReplacesNextEpisodeSelection(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	next := media.Item{ID: "next", Type: "Episode"}
	s.model.Stack = append(s.model.Stack, View{Detail: &media.Item{ID: "old", Type: "Episode"}})
	s.postPlay.visible = true
	s.postPlay.sequence.next = &mediaSelection{item: next}
	s.loadSelection()
	s.applyQueueItems(remote.Command{PlayMode: remote.PlayNow}, []media.Item{{ID: "song", Type: "Audio"}})
	if s.postPlay.visible || s.selection.key != "detail:song" {
		t.Fatalf("selection still belongs to episode prompt: %q", s.selection.key)
	}
	wrong := selectionResult{generation: s.selection.generation, update: selectionUpdate{kind: selectionDetails, detail: &next}}
	if s.handleSelection(wrong) || s.model.Current().Detail.ID != "song" {
		t.Fatal("episode metadata replaced the playing song")
	}
}

func TestRemotePlayShuffleRestoresSuppliedOrder(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	ids := []string{"first", "second", "first", "last"}
	var items []media.Item
	for _, id := range ids {
		items = append(items, media.Item{ID: id, Type: "Audio"})
	}
	s.applyQueueItems(remote.Command{PlayMode: remote.PlayShuffle}, items)
	q := &s.playbackQueue.queue
	playing := q.Current()
	if !q.Shuffled() || playing.ID != s.controller.item.ID {
		t.Fatal("shuffle and playback disagree")
	}
	s.handleRemote(remote.Command{Kind: remote.Shuffle, Shuffled: false})
	if q.Shuffled() || q.Current() != playing {
		t.Fatal("unshuffle changed the playing occurrence")
	}
	for i, want := range ids {
		if got := q.EntryAt(i).ID; got != want {
			t.Fatalf("row %d after unshuffle = %q, want %q", i, got, want)
		}
	}
}

type playlistServer struct {
	media.Server
	catalog pagedPlaylist
}

func (s *playlistServer) List(ctx context.Context, loc media.Location, start, limit int) (media.Page, error) {
	return s.catalog.List(ctx, loc, start, limit)
}

func TestRemoteRepeatPreservesPagedVideoOccurrence(t *testing.T) {
	s := playlistSession(t, "Movie", "Audio")
	row := &s.model.Stack[0]
	row.Start = 200
	total := row.Start + len(row.Page.Items)
	row.Page.TotalRecordCount = &total
	row.Page.Items[1].ID = "song"
	items := make([]media.Item, row.Start)
	for i := range items {
		items[i] = media.Item{ID: "pic", Type: "Photo"}
	}
	items[0] = s.controller.item
	client := &playlistServer{catalog: pagedPlaylist{items: append(items, row.Page.Items...)}}
	s.client = client
	s.handleRemote(remote.Command{Kind: remote.Repeat, Repeat: remote.RepeatAll})
	receiveOptionsResult(t, s).apply(s)
	q := &s.playbackQueue.queue
	if q.Index() != 1 || q.Len() != 3 || q.EntryAt(2).ID != "song" || q.Repeat() != remote.RepeatAll {
		t.Fatalf("paged playlist lost the selected video occurrence: %+v", q.Snapshot())
	}
}

func TestSeekCannotReplaceRetiringPlaylistDecoder(t *testing.T) {
	for _, useRemote := range []bool{false, true} {
		s := playlistSession(t, "Movie", "Movie")
		s.model.Stack[0].Page.Items[1].ID = "next"
		id := s.controller.active.id
		now := time.Now()
		s.handlePlayback(PlaybackEvent{Kind: PlaybackPosition, ID: id, Ticks: 100000000})
		s.changeTrack(1)
		receiveNeighbor(t, s).apply(s)
		if s.media.queued == nil {
			t.Fatal("no next")
		}
		if useRemote {
			dest := int64(200000000)
			s.handleRemote(remote.Command{Kind: remote.Seek, Position: &dest})
		} else {
			s.handleKeyAt(control.Next, now)
		}
		s.controller.Tick(now.Add(time.Second))
		if s.controller.pending.id != 0 {
			t.Fatal("seek launched a replacement for a retiring decoder")
		}
		s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: id})
		if s.controller.item.ID != "next" || s.media.changing() {
			t.Errorf("remote=%v current=%q phase=%v pending=%d queued=%v", useRemote, s.controller.item.ID, s.controller.seekPhase, s.controller.pending.id, s.media.queued != nil)
		}
	}
}

func TestRemoteAdditionAfterFinalPlaylistEntry(t *testing.T) {
	for _, mode := range []remote.PlayMode{remote.PlayLast, remote.PlayNext} {
		t.Run(string(mode), func(t *testing.T) {
			s := playlistSession(t, "Movie")
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
			if !s.localPlaybackPending() {
				t.Fatal("not pending")
			}
			accepted := s.applyQueueItems(remote.Command{Kind: remote.Play, PlayMode: mode}, []media.Item{{ID: "more", Type: "Audio"}})
			receiveNeighbor(t, s).apply(s)
			if !s.controller.running || s.controller.item.ID != "more" {
				t.Errorf("accepted=%v running=%v owner=%d queued=%v", accepted, s.controller.running, s.playbackOwner(), len(s.localQueue.remote))
			}
		})
	}
}

func TestRemotePlaybackRestoresIdlePlaylistPreview(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.model.Stack = append(s.model.Stack, View{})
	v := s.model.Current()
	v.Location.Kind = "playlist"
	v.Page.Items = []media.Item{{ID: "movie", Type: "Movie"}}
	s.handleKey(control.Open)
	if s.model.Current().Detail == nil || s.controller.running {
		t.Fatal("expected preview")
	}
	s.applyQueueItems(remote.Command{Kind: remote.Play, PlayMode: remote.PlayNow}, []media.Item{{ID: "song", Type: "Audio"}})
	s.stopPlayback()
	s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: s.controller.active.id})
	if s.model.Current().Detail == nil || s.model.Current().Detail.ID != "movie" {
		t.Error("playlist preview lost")
	}
}

func TestSignInDuringMusicTakesFocus(t *testing.T) {
	s := setupMusicSession(t)
	t.Cleanup(s.connection.close)
	s.handleSelection(selectionResult{generation: s.selection.generation, update: selectionUpdate{kind: selectionArtwork, err: media.ErrUnauthorized}})
	sc := s.prepareScene(time.Now())
	if sc.Setup.Retry == "" || sc.Audio || sc.Playback.Active || !s.controller.stoppedByUser {
		t.Fatal("no sign in retry")
	}
	s.handleKey(control.Open)
	if s.controller.wantsPause() || s.connection.generation != 1 {
		t.Errorf("Open toggled pause with %q visible", sc.Setup.Title)
	}
}

func TestSignInCancelsPendingRemotePlay(t *testing.T) {
	s := testSession(t)
	s.controller.running = false
	s.remoteRequests.resolving = true
	s.controlSource = &playlistRemote{}
	r := remoteItemsResult{generation: s.remoteRequests.generation, command: remote.Command{Kind: remote.Play, PlayMode: remote.PlayNow}, items: []media.Item{{ID: "movie", Type: "Movie"}}}
	s.requireSignIn(media.ErrUnauthorized)
	if r.apply(s) || s.controller.running || s.controlSource != nil {
		t.Fatal("remote playback survived sign-in recovery")
	}
}

func TestRemotePlaybackWhileStopping(t *testing.T) {
	for _, mode := range []remote.PlayMode{remote.PlayNow, remote.PlayNext, remote.PlayLast} {
		t.Run(string(mode), func(t *testing.T) {
			s := testSession(t)
			s.controller.running = false
			cmd := remote.Command{Kind: remote.Play, PlayMode: remote.PlayNow}
			items := []media.Item{{ID: "song", Type: "Audio"}, {ID: "another", Type: "Audio"}}
			s.applyQueueItems(cmd, items)
			id := s.controller.active.id
			s.handleRemote(remote.Command{Kind: remote.Stop})
			if !s.controller.running {
				t.Fatal("stopped synchronously")
			}
			cmd.PlayMode = mode
			s.applyQueueItems(cmd, items)
			s.handlePlayback(PlaybackEvent{Kind: PlaybackEnded, ID: id})
			if !s.controller.running || s.controller.item.ID != "song" || s.playbackQueue.queue.Len() != len(items) {
				t.Errorf("playing=%t, id=%q", s.controller.running, s.controller.item.ID)
			}
		})
	}
}

func TestRemoteCommandBacklogReportsBusy(t *testing.T) {
	s := testSession(t)
	s.remoteRequests.resolving = true
	s.remoteRequests.requests = make([]remote.Command, maxPendingRemoteRequests)
	if s.handleRemote(remote.Command{Kind: remote.Play, PlayMode: remote.PlayLast}) || s.message.Text != messageQueueBusy {
		t.Fatal("full lookup backlog silently accepted another request")
	}
	s = playlistSession(t, "Movie", "Movie")
	s.changeTrack(1)
	s.localQueue.remote = make([]localQueueCommand, maxPendingRemoteRequests)
	if s.handleRemote(remote.Command{Kind: remote.Repeat}) || s.message.Text != messageQueueBusy {
		t.Fatal("full local backlog reported an item count error")
	}
}

func TestPendingRemotePlaylistsShareQueueLimit(t *testing.T) {
	s := playlistSession(t, "Movie", "Movie")
	s.changeTrack(1)
	cmd := remote.Command{Kind: remote.Play, PlayMode: remote.PlayLast}
	if !s.applyQueueItems(cmd, make([]media.Item, queueItemLimit)) {
		t.Fatal("rejected a single playlist at the limit")
	}
	if s.applyQueueItems(cmd, []media.Item{{ID: "extra", Type: "Audio"}}) || len(s.localQueue.remote) != 1 || s.message.Text != messageQueueLimit {
		t.Fatal("second playlist exceeded the shared entry limit")
	}
}
