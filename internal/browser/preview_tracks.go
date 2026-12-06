package browser

import (
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// previewDefault marks the row that keeps the saved choice for this video.
const previewDefault = -2

var previewTrackTabs = []string{"Subtitles", "Audio"}

// previewTracks holds audio and subtitle choices made on a video preview.
// They apply only when that item starts playing, then playback saves them
// with the other per-video choices.
type previewTracks struct {
	visible  bool
	itemID   string
	tab      int
	selected [2]int
	choice   playback.TrackOverride
}

// take returns the choice for item and clears the picker. Choices made for a
// different preview never apply.
func (p *previewTracks) take(item string) playback.TrackOverride {
	choice := p.choice
	if p.itemID != item {
		choice = playback.TrackOverride{}
	}
	*p = previewTracks{}
	return choice
}

// previewStreams mirrors playback, which reads the first media source when
// the server provides one.
func previewStreams(item media.Item) []media.MediaStream {
	if len(item.MediaSources) > 0 && len(item.MediaSources[0].MediaStreams) > 0 {
		return item.MediaSources[0].MediaStreams
	}
	return item.MediaStreams
}

// previewTracksAvailable offers the picker on an idle recorded-video preview
// that has a subtitle or more than one audio track.
func (s *browserSession) previewTracksAvailable() bool {
	if s.about.Visible || s.setup.Kind != rendering.SetupHidden || s.model.ExitConfirm || s.model.Notice != "" || s.media.pending || s.postPlay.visible || s.options.visible || s.controller.running {
		return false
	}
	item := s.model.Current().Detail
	// Home-video and mixed libraries report plain files as Video.
	if item == nil || item.Type == "Audio" || media.IsLive(*item) || !playback.Supported(*item) {
		return false
	}
	audio, subtitles := 0, 0
	for _, stream := range previewStreams(*item) {
		switch stream.Type {
		case "Audio":
			audio++
		case "Subtitle":
			subtitles++
		}
	}
	return audio > 1 || subtitles > 0
}

func (s *browserSession) openPreviewTracks() {
	p := &s.previewTracks
	item := s.model.Current().Detail.ID
	if p.itemID != item {
		*p = previewTracks{itemID: item}
	}
	p.visible = true
	for tab := range p.selected {
		p.selected[tab] = 0
		for i, row := range s.previewTrackRows(tab) {
			if row.Active {
				p.selected[tab] = i
			}
		}
	}
}

// previewTrackRows lists Default first. Its index is previewDefault.
func (s *browserSession) previewTrackRows(tab int) []rendering.TrackRow {
	p := &s.previewTracks
	kind, chosen := "Subtitle", p.choice.Subtitle
	if tab == 1 {
		kind, chosen = "Audio", p.choice.Audio
	}
	active := func(index int) bool {
		if chosen == nil {
			return index == previewDefault
		}
		return *chosen == index
	}
	rows := []rendering.TrackRow{{Index: previewDefault, Label: "Default", Active: active(previewDefault)}}
	if tab == 0 {
		rows = append(rows, rendering.TrackRow{Index: -1, Label: "Off", Active: active(-1)})
	}
	if item := s.model.Current().Detail; item != nil {
		for _, stream := range previewStreams(*item) {
			if stream.Type == kind {
				rows = append(rows, rendering.TrackRow{Index: stream.Index, Label: stream.Label(), Active: active(stream.Index)})
			}
		}
	}
	return rows
}

// handlePreviewTracksKey keeps the picker open after a choice so both tabs
// can be set before returning to the preview.
func (s *browserSession) handlePreviewTracksKey(key control.Action) bool {
	p := &s.previewTracks
	switch key {
	case control.Back, control.Select:
		p.visible = false
	case control.Previous, control.TrackPrevious:
		p.tab = max(0, p.tab-1)
	case control.Next, control.TrackNext:
		p.tab = min(len(previewTrackTabs)-1, p.tab+1)
	case control.Up, control.Down:
		delta := 1
		if key == control.Up {
			delta = -1
		}
		p.selected[p.tab] = max(0, min(len(s.previewTrackRows(p.tab))-1, p.selected[p.tab]+delta))
	case control.Open:
		rows := s.previewTrackRows(p.tab)
		if len(rows) == 0 {
			return true
		}
		p.selected[p.tab] = min(p.selected[p.tab], len(rows)-1)
		var choice *int
		if index := rows[p.selected[p.tab]].Index; index != previewDefault {
			choice = &index
		}
		if p.tab == 1 {
			p.choice.Audio = choice
		} else {
			p.choice.Subtitle = choice
		}
	default:
		return false
	}
	return true
}

func (s *browserSession) previewTracksPresentation() *rendering.TrackMenu {
	p := &s.previewTracks
	if !p.visible {
		return nil
	}
	rows := s.previewTrackRows(p.tab)
	selected := max(0, min(p.selected[p.tab], len(rows)-1))
	menu := &rendering.TrackMenu{Tabs: previewTrackTabs, Tab: p.tab, Selected: selected, Rows: rows}
	if len(rows) == 1 {
		menu.Message = "This video has no other audio tracks."
	} else if rows[selected].Index == previewDefault {
		menu.Message = "Uses your last choice for this video, or the server default."
	}
	return menu
}
