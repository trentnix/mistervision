package browser

import (
	"context"
	"slices"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
	"mistervision/internal/sound"
)

const (
	listJumpDelay = 1700 * time.Millisecond
	listJumpStep  = 320 * time.Millisecond
)

type listJump struct {
	index    *listJumpIndex
	key      control.Action
	location media.Location
	next     time.Time
	visible  bool
	choice   int
}

type listJumpIndex struct {
	location media.Location
	cancel   context.CancelFunc
	total    int
	ready    bool
	data     media.ListIndex
}

func (j *listJump) clear() bool {
	visible := j.visible
	j.key, j.visible, j.choice = "", false, -1
	return visible
}

func (j *listJump) reset() bool {
	if j.index != nil {
		j.index.cancel()
		j.index = nil
	}
	return j.clear()
}

func (j *listJump) letter() string {
	if !j.visible {
		return ""
	}
	if j.choice < 0 {
		return "…"
	}
	return j.index.data.Initials[j.choice].Letter
}

func (s *browserSession) canJumpList() bool {
	v := s.model.Current()
	return (len(s.model.Stack) > 1 || s.model.ListMode) && v.Detail == nil &&
		!s.model.switchingLibraryView() && !s.about.Visible && !s.confirmExit && !s.model.ExitConfirm && !s.options.visible &&
		!s.postPlay.visible && s.model.Notice == "" && s.setup.Kind == rendering.SetupHidden && !s.media.pending &&
		(!s.controller.running || s.controller.stoppedByUser || s.playbackQueue.albumList)
}

// prepareListJump starts optional indexing when the user holds Left or Right.
// Ordinary list loads and single page taps do not scan the rest of the library.
func (s *browserSession) prepareListJump() {
	j, v := &s.listJump, s.model.Current()
	total := listTotal(v)
	if j.index.matches(v) || len(v.Page.Items) == 0 {
		return
	}
	if total > 0 && total <= s.model.rowsFor(v) || !v.More() && v.Start == 0 && len(v.Page.Items) <= s.model.rowsFor(v) {
		return
	}
	if j.index != nil {
		j.index.cancel()
		j.visible, j.choice = false, -1
	}
	work, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	index := &listJumpIndex{location: v.Location, cancel: cancel, total: total}
	j.index = index
	client := s.client
	var names []string
	switch {
	case v.channelLineup != nil:
		names = media.ListNames(v.channelLineup)
	case v.Location.Kind == "views", v.Location.Kind == "continue", v.Location.Kind == "music-genres":
		// The browser already owns the complete displayed feed for these lists.
		names = media.ListNames(v.Page.Items)
	}
	go func() {
		defer cancel()
		var data media.ListIndex
		var err error
		switch {
		case names != nil:
			data, err = media.CollectListIndex(work, func(int) ([]string, bool, error) { return names, false, nil })
		case client != nil:
			if source, ok := client.(media.ListIndexer); ok {
				data, err = source.IndexList(work, index.location)
			} else {
				data, err = media.IndexCatalogList(work, client, index.location)
			}
		}
		s.send(s.ctx, listJumpResult{index, data, err})
	}()
}

// checkRows drops the index if a refresh changes the identities or names in
// the same absolute rows. Progress and artwork changes leave it usable.
func (j *listJump) checkRows(loc media.Location, before, after []media.Item) {
	if j.index != nil && j.index.location == loc && !slices.EqualFunc(before, after, func(a, b media.Item) bool {
		return a.ID == b.ID && a.BrowseName() == b.BrowseName()
	}) {
		j.reset()
	}
}

// checkPage compares just the refreshed part of the retained window. Adding a
// neighboring page must not make each held step restart its index request.
func (j *listJump) checkPage(before, after *View) {
	if j.index == nil || before.Location != after.Location || j.index.location != after.Location {
		return
	}
	first := max(before.Start, after.Start)
	last := min(before.Start+len(before.Page.Items), after.Start+len(after.Page.Items))
	if first < last {
		j.checkRows(after.Location, before.Page.Items[first-before.Start:last-before.Start],
			after.Page.Items[first-after.Start:last-after.Start])
	}
}

func listTotal(v *View) int {
	if v.Page.TotalRecordCount == nil {
		return 0
	}
	return *v.Page.TotalRecordCount
}

func (i *listJumpIndex) matches(v *View) bool {
	if i == nil || i.location != v.Location {
		return false
	}
	total := listTotal(v)
	if i.ready {
		return v.Page.TotalRecordCount == nil || i.data.Rows() == total
	}
	return i.total == 0 || total == 0 || i.total == total
}

// reconcileListJump keeps a completed index only while its list stays current.
func (s *browserSession) reconcileListJump() bool {
	j := &s.listJump
	active := s.canJumpList()
	if j.index != nil && (!j.index.matches(s.model.Current()) || !active && !j.index.ready) {
		return j.reset()
	}
	return !active && j.clear()
}

type listJumpResult struct {
	index *listJumpIndex
	data  media.ListIndex
	err   error
}

func (r listJumpResult) apply(s *browserSession) bool {
	j := &s.listJump
	if j.index != r.index {
		return false
	}
	v := s.model.Current()
	j.index.ready, j.index.data = true, r.data
	if r.err != nil || !j.index.matches(v) {
		// Let ordinary paging resume for the rest of this hold. A new hold can retry.
		return j.reset()
	}
	if !j.visible || !s.canJumpList() {
		return false
	}
	return j.choose(v.Start+v.Selected, time.Now())
}

func (j *listJump) choose(row int, now time.Time) bool {
	choice := j.index.data.Choice(row)
	if len(j.index.data.Initials) < 2 || choice < 0 {
		return j.clear()
	}
	j.choice = choice
	j.next = now.Add(listJumpStep)
	return true
}

// handleInput consumes release events before ordinary screen dispatch. Terminal
// inputs send individual presses, so they still page without opening a picker.
func (s *browserSession) handleInput(event control.Event, now time.Time) bool {
	s.controls = event.Labels
	key := event.Action.Base()
	j := &s.listJump
	loc := s.model.Current().Location
	if key != control.Previous && key != control.Next || !s.canJumpList() || j.key != "" && loc != j.location {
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
		if choice >= 0 && j.index.matches(s.model.Current()) {
			s.jumpToListRow(j.index.data.Initials[choice].Row)
		}
		return redraw
	}
	if !event.Action.IsRepeat() {
		redraw := j.clear()
		j.key, j.location, j.next = key, loc, now.Add(listJumpDelay)
		return s.handleKey(event.Action) || redraw
	}
	if j.key != key {
		return s.handleKey(event.Action)
	}
	s.prepareListJump()
	if !j.index.matches(s.model.Current()) || j.index.ready && len(j.index.data.Initials) < 2 {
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
			j.choose(v.Start+v.Selected, now)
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
	choice := min(max(0, j.choice+step), len(j.index.data.Initials)-1)
	changed := choice != j.choice
	j.choice, j.next = choice, now.Add(listJumpStep)
	return changed
}

func (s *browserSession) jumpToListRow(row int) {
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
