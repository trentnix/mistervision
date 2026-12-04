package browser

import (
	"context"
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
)

func musicJumpSession(t *testing.T, kind string) *browserSession {
	t.Helper()
	s := testSession(t)
	s.controller.running = false
	loc := media.Location{Kind: kind, Collection: "music", ParentID: "library"}
	items := make([]media.Item, 48)
	s.model.Stack = append(s.model.Stack, View{Location: loc, Page: media.Page{Items: items}})
	s.musicJump.index = &musicJumpIndex{
		location: loc, cancel: func() {}, ready: true,
		initials: []media.MusicInitial{{Letter: "A", Row: 0}, {Letter: "B", Row: 12}, {Letter: "D", Row: 24}},
	}
	return s
}

func TestMusicJumpPagesThenFreezesAndCommits(t *testing.T) {
	for _, kind := range []string{"items", "library-albums"} {
		t.Run(kind, func(t *testing.T) {
			s := musicJumpSession(t, kind)
			start := time.Now()
			send := func(key control.Action, release bool, elapsed time.Duration) {
				t.Helper()
				s.handleInput(control.Event{Action: key, Released: release}, start.Add(elapsed))
			}
			right := control.Next
			send(right, false, 0)
			send(right, true, time.Millisecond)
			if v := s.model.Current(); v.Selected != 6 || s.musicJump.visible {
				t.Fatalf("tap selected %d, picker visible %t", v.Selected, s.musicJump.visible)
			}

			send(right, false, 100*time.Millisecond)
			send(right.Repeat(), false, 600*time.Millisecond)
			if v := s.model.Current(); v.Selected != 18 || s.musicJump.visible {
				t.Fatalf("ordinary hold selected %d, picker visible %t", v.Selected, s.musicJump.visible)
			}
			activate := 100*time.Millisecond + musicJumpDelay
			send(right.Repeat(), false, activate)
			if v := s.model.Current(); v.Selected != 18 || s.musicJump.letter() != "B" {
				t.Fatalf("picker opened on %q at row %d", s.musicJump.letter(), v.Selected)
			}
			send(right.Repeat(), false, activate+musicJumpStep-time.Millisecond)
			if s.musicJump.letter() != "B" {
				t.Fatal("picker advanced before its repeat interval")
			}
			send(right.Repeat(), false, activate+musicJumpStep)
			send(right.Repeat(), false, activate+2*musicJumpStep)
			send(right, true, activate+2*musicJumpStep+time.Millisecond)
			if v := s.model.Current(); v.Selected != 24 || s.musicJump.visible {
				t.Fatalf("release selected %d, picker visible %t", v.Selected, s.musicJump.visible)
			}

			leftStart := activate + time.Second
			send(control.Previous, false, leftStart)
			send(control.Previous.Repeat(), false, leftStart+musicJumpDelay)
			if s.musicJump.letter() != "B" {
				t.Fatalf("left hold opened on %q", s.musicJump.letter())
			}
			send(control.Previous.Repeat(), false, leftStart+musicJumpDelay+musicJumpStep)
			send(control.Previous, true, leftStart+musicJumpDelay+2*musicJumpStep)
			if v := s.model.Current(); v.Selected != 0 || s.musicJump.visible {
				t.Fatalf("left release selected %d, picker visible %t", v.Selected, s.musicJump.visible)
			}
		})
	}
}

func TestMusicJumpLoadsDestinationPage(t *testing.T) {
	s := musicJumpSession(t, "items")
	v := s.model.Current()
	total := 146
	v.Page.TotalRecordCount = &total
	s.client = musicJumpServer{}
	ctx, cancel := context.WithTimeout(s.ctx, time.Second)
	defer cancel()
	s.ctx = ctx
	s.jumpToMusicRow(117)
	if v.Target != 117 || v.PendingStart != 64 || !v.Loading {
		t.Fatalf("jump did not retain the target: %+v", v)
	}
	select {
	case result := <-s.events:
		if !result.apply(s) || v.Start+v.Selected != 117 {
			t.Fatalf("page did not restore the target: %+v", v)
		}
	case <-ctx.Done():
		t.Fatal("target page did not load")
	}
}

type musicJumpServer struct{ media.Server }

func (musicJumpServer) List(_ context.Context, _ media.Location, _, limit int) (media.Page, error) {
	total := 146
	return media.Page{Items: make([]media.Item, limit), TotalRecordCount: &total}, nil
}

func TestMusicJumpIgnoresTrackListAndTerminalPresses(t *testing.T) {
	s := musicJumpSession(t, "items")
	start := time.Now()
	for i := range 3 {
		s.handleInput(control.Event{Action: control.Next}, start.Add(time.Duration(i)*musicJumpDelay))
	}
	if s.musicJump.visible || s.model.Current().Selected != 18 {
		t.Fatal("individual terminal presses must remain page actions")
	}
	items := make([]media.Item, 48)
	s.model.Stack = append(s.model.Stack, View{Location: media.Location{Kind: "album-tracks"}, Page: media.Page{Items: items}})
	s.handleInput(control.Event{Action: control.Next}, start)
	s.handleInput(control.Event{Action: control.Next.Repeat()}, start.Add(musicJumpDelay))
	s.handleInput(control.Event{Action: control.Next, Released: true}, start.Add(2*musicJumpDelay))
	if s.musicJump.visible || s.model.Current().Selected != 12 {
		t.Fatal("track list must retain ordinary navigation")
	}
}
