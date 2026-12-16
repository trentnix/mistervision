package browser

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

// previewTrackPicker belongs to one detail selection. Its choices live only
// until the user leaves that preview or starts playback from it.
type previewTrackPicker struct {
	model            *Model
	generation       int
	itemID           string
	visible          bool
	tracks           playback.VideoTracks
	choice           media.TrackSelection
	tabs             []previewTrackTab
	titles           []string
	tab              int
	message          string
	showSubtitlesOff bool
	summary          rendering.TrackSummary
	versions         []playback.PreviewVersion
	explicitVersion  bool
	pendingVersion   string
	refreshOnClose   bool
}

type previewTrackTab struct {
	kind     int // Subtitle and audio match the in-playback tabs.
	rows     []rendering.TrackRow
	selected int
}

// previewTracks returns the current picker, discarding work if its view ended.
// Refreshing details on the same view does not advance the navigation generation.
func (s *browserSession) previewTracks() *previewTrackPicker {
	p := &s.preview
	item := s.model.Current().Detail
	if !isVideoPreview(item) || s.setup.Kind != rendering.SetupHidden {
		p.reset()
	} else if p.model != s.model || p.generation != s.model.Generation || p.itemID != item.ID {
		*p = previewTrackPicker{model: s.model, generation: s.model.Generation, itemID: item.ID, message: messageLoadingPreviewTracks}
	}
	return p
}

func (p *previewTrackPicker) reset() {
	*p = previewTrackPicker{}
}

func isVideoPreview(item *media.Item) bool {
	return item != nil && item.Type != "Audio" && !media.IsLive(*item) && playback.Supported(*item)
}

// previewTrackShortcut is available while track metadata loads and when it
// contains no alternate audio or subtitle tracks.
func (s *browserSession) previewTrackShortcut() control.Action {
	if !isVideoPreview(s.model.Current().Detail) {
		return ""
	}
	if s.controls.Name(control.PreviewTracks) != "" {
		return control.PreviewTracks
	}
	if s.controls.Name(control.Options) != "" {
		return control.Options
	}
	return ""
}

func (s *browserSession) openPreviewTracks() {
	p := s.previewTracks()
	p.visible = true
	if p.message == messagePreviewTracksUnavailable {
		p.message = messageLoadingPreviewTracks
		s.selection.key = ""
	}
	if p.message == messageLoadingPreviewTracks {
		s.loadSelection()
	}
}

// setTracks serves both the confirmation and picker from the same detail load.
// Preserve draft selections if artwork or metadata refreshes on the same view.
func (p *previewTrackPicker) setTracks(tracks playback.VideoTracks, versions ...playback.PreviewVersion) {
	if p.explicitVersion || p.choice != p.tracks.Selection {
		return
	}
	kind := 0
	if len(p.tabs) > 0 {
		kind = p.tabs[p.tab].kind
	}
	p.versions = versions
	p.setSelection(tracks, kind)
}

func (p *previewTrackPicker) setSelection(tracks playback.VideoTracks, tabKind int) {
	subtitles, audio := tracks.HasChoices()
	p.tracks, p.choice = tracks, tracks.Selection
	p.tabs, p.titles = nil, nil
	if subtitles {
		p.addTab(0, "Subtitles")
	}
	if audio {
		p.addTab(1, "Audio")
	}
	if len(p.versions) > 0 {
		p.addVersionTab()
	}
	p.message = messagePreviewTrackChoice
	p.tab = 0
	for i, tab := range p.tabs {
		if tab.kind == tabKind {
			p.tab = i
			break
		}
	}
	if len(p.tabs) == 0 {
		p.message = messagePreviewNoTrackChoices
	}
	p.updateSummary()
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
		p.visible = false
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
			if p.choice.SubtitleIndex != index {
				p.showSubtitlesOff = index < 0
			}
			p.choice.SubtitleIndex = index
		} else {
			p.choice.AudioIndex = index
		}
		// Replace the published slice so earlier render snapshots stay immutable.
		tab.rows = audioSubtitleRows(p.tracks.Streams, p.choice, tab.kind)
		p.updateSummary()
	default:
		return false
	}
	return true
}

func (p *previewTrackPicker) presentation() *rendering.TrackMenu {
	if !p.visible {
		return nil
	}
	if p.pendingVersion != "" {
		return &rendering.TrackMenu{Tabs: []string{previewVersionTitle}, Message: messageLoadingPreviewVersion}
	}
	if len(p.tabs) == 0 {
		return &rendering.TrackMenu{Tabs: []string{rendering.PreviewTracksLabel}, Message: p.message}
	}
	tab := p.tabs[p.tab]
	return &rendering.TrackMenu{Tabs: p.titles, Tab: p.tab, Selected: tab.selected, Rows: tab.rows, Message: p.message}
}

// updateSummary displays nondefault choices and confirms turning subtitles off.
func (p *previewTrackPicker) updateSummary() {
	p.summary = rendering.TrackSummary{}
	if stream, ok := p.tracks.Stream("Audio", p.choice.AudioIndex); ok {
		p.summary.Audio = previewTrackLabel(stream, "Audio")
	}
	if stream, ok := p.tracks.Stream("Subtitle", p.choice.SubtitleIndex); ok {
		p.summary.Subtitles = previewTrackLabel(stream, "Subtitles")
	} else if p.showSubtitlesOff && p.choice.SubtitleIndex < 0 {
		p.summary.Subtitles = "Subtitles off"
	}
}

// previewTrackLabel summarizes the language and role on the video preview.
func previewTrackLabel(stream media.MediaStream, kind string) string {
	name := strings.TrimSpace(stream.Language)
	if tag, err := language.Parse(name); err == nil {
		name = ""
		if tag != language.Und {
			name = display.English.Languages().Name(tag)
		}
	}

	words := strings.FieldsFunc(strings.ToLower(stream.Title+" "+stream.DisplayTitle), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	role := ""
	switch {
	case stream.IsForced || slices.Contains(words, "forced"):
		role = "forced"
	case slices.Contains(words, "sdh"):
		role = "SDH"
	case slices.Contains(words, "commentary"):
		role = "commentary"
	}
	if prefix := strings.TrimSpace(name + " " + role); prefix != "" {
		return prefix + " " + strings.ToLower(kind)
	}
	return kind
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
