package browser

import (
	"context"
	"sort"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
	"mistervision/internal/sound"
)

const (
	musicJumpDelay = 1700 * time.Millisecond
	musicJumpStep  = 320 * time.Millisecond
)

type musicJump struct {
	index   *musicJumpIndex
	key     control.Action
	next    time.Time
	visible bool
	choice  int
}

type musicJumpIndex struct {
	location media.Location
	cancel   context.CancelFunc
	total    int
	ready    bool
	initials []media.MusicInitial
}

func (j *musicJump) clear() bool {
	visible := j.visible
	j.key, j.visible, j.choice = "", false, -1
	return visible
}

func (j *musicJump) reset() {
	if j.index != nil {
		j.index.cancel()
		j.index = nil
	}
	j.clear()
}

func (j *musicJump) letter() string {
	if !j.visible {
		return ""
	}
	if j.choice < 0 {
		return "…"
	}
	return j.index.initials[j.choice].Letter
}

func (s *browserSession) canJumpMusic() bool {
	v := s.model.Current()
	return len(s.model.Stack) == 2 && s.inMusicLibrary() && v.Detail == nil &&
		(v.Location.Kind == "items" || v.Location.Kind == "library-albums") &&
		!s.model.switchingMusicView() && !s.about.Visible && !s.confirmExit && !s.model.ExitConfirm && !s.options.visible &&
		s.setup.Kind == rendering.SetupHidden && !s.media.pending &&
		(!s.controller.running || s.controller.stoppedByUser)
}

// prepareMusicJump warms the index while the real list remains interactive. The
// last completed index can be reused when returning from an artist or album.
func (s *browserSession) prepareMusicJump() {
	j := &s.musicJump
	if !s.canJumpMusic() {
		j.clear()
		if j.index != nil && !j.index.ready {
			j.reset()
		}
		return
	}
	v := s.model.Current()
	client, ok := s.client.(media.MusicIndexer)
	if !ok || len(v.Page.Items) == 0 {
		return
	}
	total := 0
	if v.Page.TotalRecordCount != nil {
		total = *v.Page.TotalRecordCount
	}
	if j.index != nil && j.index.location == v.Location && (j.index.total == 0 || total == 0 || j.index.total == total) {
		return
	}
	if total > 0 && total <= s.model.rowsFor(v) || !v.More() && v.Start == 0 && len(v.Page.Items) <= s.model.rowsFor(v) {
		return
	}
	j.reset()
	work, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	index := &musicJumpIndex{location: v.Location, cancel: cancel, total: total}
	j.index = index
	go func() {
		defer cancel()
		initials, err := client.MusicInitials(work, index.location)
		// Deliver a deadline failure as well so a held direction can resume paging.
		if err != nil {
			initials = nil
		}
		s.send(s.ctx, musicJumpResult{index, initials})
	}()
}

type musicJumpResult struct {
	index    *musicJumpIndex
	initials []media.MusicInitial
}

func (r musicJumpResult) apply(s *browserSession) bool {
	j := &s.musicJump
	if j.index != r.index {
		return false
	}
	j.index.ready, j.index.initials = true, r.initials
	if !j.visible || !s.canJumpMusic() {
		return false
	}
	if len(r.initials) < 2 {
		return j.clear()
	}
	j.choose(s.model.Current().Target, time.Now())
	return true
}

func (j *musicJump) choose(row int, now time.Time) {
	initials := j.index.initials
	j.choice = max(0, sort.Search(len(initials), func(i int) bool {
		return initials[i].Row > row
	})-1)
	j.next = now.Add(musicJumpStep)
}

// handleInput consumes release events before ordinary screen dispatch. Terminal
// inputs send individual presses, so they still page without opening a picker.
func (s *browserSession) handleInput(event control.Event, now time.Time) bool {
	s.controls = event.Labels
	key := event.Action.Base()
	j := &s.musicJump
	if key != control.Previous && key != control.Next || !s.canJumpMusic() || j.index == nil || j.index.location != s.model.Current().Location {
		redraw := j.clear()
		if event.Released {
			return redraw
		}
		return s.handleKey(event.Action) || redraw
	}
	if event.Released {
		if j.key != key {
			return false
		}
		choice := j.choice
		redraw := j.clear()
		if choice >= 0 {
			s.jumpToMusicRow(j.index.initials[choice].Row)
		}
		return redraw
	}
	if !event.Action.IsRepeat() {
		redraw := j.clear()
		j.key, j.next = key, now.Add(musicJumpDelay)
		return s.handleKey(event.Action) || redraw
	}
	if j.key != key || j.index.ready && len(j.index.initials) < 2 {
		return s.handleKey(event.Action)
	}
	if now.Before(j.next) {
		return !j.visible && s.handleKey(event.Action)
	}
	if !j.visible {
		v := s.model.Current()
		if v.fetching {
			s.requests.cancel()
			s.model.Generation++
			v.Loading, v.fetching = false, false
			v.Target = v.Start + v.Selected
		}
		j.visible = true
		if j.index.ready {
			j.choose(v.Target, now)
		}
		return true
	}
	if j.choice < 0 {
		return false
	}
	step := 1
	if key == control.Previous {
		step = -1
	}
	choice := min(max(0, j.choice+step), len(j.index.initials)-1)
	changed := choice != j.choice
	j.choice, j.next = choice, now.Add(musicJumpStep)
	return changed
}

func (s *browserSession) jumpToMusicRow(row int) {
	v := s.model.Current()
	previous := v.Start + v.Selected
	if v.Page.TotalRecordCount != nil {
		row = min(row, max(0, *v.Page.TotalRecordCount-1))
	}
	v.direction = row - previous
	s.load(s.model.selectRow(row))
	s.loadSelection()
	s.load(s.model.Prefetch())
	if row != previous && s.feedback != nil {
		s.feedback.Play(sound.Navigate)
	}
}
