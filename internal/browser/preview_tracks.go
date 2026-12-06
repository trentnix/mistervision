package browser

import (
	"context"
	"errors"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// previewTrackPicker belongs to one detail selection. Its choices live only
// until the user leaves that preview or starts playback from it.
type previewTrackPicker struct {
	model      *Model
	generation int
	itemID     string
	visible    bool
	load       *previewTrackLoad
	tracks     playback.VideoTracks
	choice     media.TrackSelection
	tabs       []previewTrackTab
	titles     []string
	tab        int
	message    string
}

type previewTrackTab struct {
	kind     int // Matches the playback menu's subtitle and audio tabs.
	rows     []rendering.TrackRow
	selected int
}

type previewTrackLoad struct{ cancel context.CancelFunc }

// previewTracks returns the current picker, discarding work if its view ended.
// Refreshing details on the same view does not advance the navigation generation.
func (s *browserSession) previewTracks() *previewTrackPicker {
	p := &s.preview
	if p.model != nil {
		item := s.model.Current().Detail
		if p.model != s.model || p.generation != s.model.Generation ||
			item == nil || p.itemID != item.ID || s.setup.Kind != rendering.SetupHidden {
			p.reset()
		}
	}
	return p
}

func (p *previewTrackPicker) close() {
	p.visible = false
	if p.load != nil {
		p.load.cancel()
		p.load = nil
	}
}

func (p *previewTrackPicker) reset() {
	p.close()
	*p = previewTrackPicker{}
}

// previewTrackShortcut reserves a slot on a playable video preview and exposes
// the action as soon as details confirm an alternate audio or subtitle track.
func (s *browserSession) previewTrackShortcut() (control.Action, bool) {
	item := s.model.Current().Detail
	if item == nil || item.Type == "Audio" || media.IsLive(*item) || !playback.Supported(*item) {
		return "", false
	}
	action := control.PreviewTracks
	if s.controls.Name(action) == "" {
		action = control.MusicBrowse
	}
	if s.controls.Name(action) == "" {
		return "", false
	}
	subtitles, audio := playback.VideoTrackMetadata(*item).HasChoices()
	return action, subtitles || audio
}

func (s *browserSession) openPreviewTracks() {
	p := s.previewTracks()
	p.visible = true
	if len(p.tabs) > 0 {
		return
	}
	work, cancel := context.WithTimeout(s.ctx, 12*time.Second)
	load := &previewTrackLoad{cancel}
	item := s.model.Current().Detail.ID
	p.model, p.generation, p.itemID = s.model, s.model.Generation, item
	p.load, p.message = load, messageLoadingPreviewTracks
	client, prefs := s.client, s.driver.config.Preferences
	go func() {
		defer cancel()
		tracks, err := playback.LoadPreviewTracks(work, client, prefs, item)
		s.send(s.ctx, previewTrackResult{load, tracks, err})
	}()
}

type previewTrackResult struct {
	load   *previewTrackLoad
	tracks playback.VideoTracks
	err    error
}

func (r previewTrackResult) apply(s *browserSession) bool {
	p := s.previewTracks()
	if p.load == nil || p.load != r.load {
		return false
	}
	p.load = nil
	if errors.Is(r.err, media.ErrUnauthorized) {
		s.requireSignIn(r.err)
		return true
	}
	if r.err != nil {
		p.message = messagePreviewTracksUnavailable
		return true
	}
	subtitles, audio := r.tracks.HasChoices()
	p.tracks, p.choice = r.tracks, r.tracks.Selection
	if subtitles {
		p.addTab(0, "Subtitles")
	}
	if audio {
		p.addTab(1, "Audio")
	}
	p.message = messagePreviewTrackChoice
	if len(p.tabs) == 0 {
		p.message = messagePreviewNoTrackChoices
	}
	return true
}

func (p *previewTrackPicker) addTab(kind int, title string) {
	tab := previewTrackTab{kind: kind, rows: audioSubtitleRows(p.tracks.Streams, p.choice, kind)}
	for i, row := range tab.rows {
		if row.Active {
			tab.selected = i
			break
		}
	}
	p.tabs = append(p.tabs, tab)
	p.titles = append(p.titles, title)
}

func (p *previewTrackPicker) key(key control.Action) bool {
	if key == control.Back {
		p.close()
		return true
	}
	if len(p.tabs) == 0 {
		return false
	}
	tab := &p.tabs[p.tab]
	switch key {
	case control.Previous:
		p.tab = max(p.tab-1, 0)
	case control.Next:
		p.tab = min(p.tab+1, len(p.tabs)-1)
	case control.Up:
		tab.selected = max(tab.selected-1, 0)
	case control.Down:
		tab.selected = min(tab.selected+1, len(tab.rows)-1)
	case control.Open:
		index := tab.rows[tab.selected].Index
		if tab.kind == 0 {
			p.choice.SubtitleIndex = index
		} else {
			p.choice.AudioIndex = index
		}
		// Replace the published slice so earlier render snapshots stay immutable.
		tab.rows = audioSubtitleRows(p.tracks.Streams, p.choice, tab.kind)
	default:
		return false
	}
	return true
}

func (p *previewTrackPicker) presentation() *rendering.TrackMenu {
	if !p.visible {
		return nil
	}
	if len(p.tabs) == 0 {
		return &rendering.TrackMenu{Tabs: []string{"Tracks"}, Message: p.message}
	}
	tab := p.tabs[p.tab]
	return &rendering.TrackMenu{Tabs: p.titles, Tab: p.tab, Selected: tab.selected, Rows: tab.rows, Message: p.message}
}

// initial freezes only the edited choices. Saved picture mode and untouched
// tracks are resolved by playback against fresh source metadata.
func (p *previewTrackPicker) initial() *playback.InitialTracks {
	if p.choice == p.tracks.Selection {
		return nil
	}
	change := func(kind string, old, next int) *media.MediaStream {
		if old == next {
			return nil
		}
		if next == -1 {
			return &media.MediaStream{Type: kind, Index: -1}
		}
		stream, ok := p.tracks.Stream(kind, next)
		if !ok {
			return nil
		}
		return &stream
	}
	return &playback.InitialTracks{
		SourceID: p.tracks.SourceID,
		Audio:    change("Audio", p.tracks.Selection.AudioIndex, p.choice.AudioIndex),
		Subtitle: change("Subtitle", p.tracks.Selection.SubtitleIndex, p.choice.SubtitleIndex),
	}
}
