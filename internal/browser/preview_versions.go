package browser

import (
	"context"
	"fmt"
	"strings"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/playback"
	"mistervision/internal/rendering"
)

const previewVersionTab = 2
const previewVersionTitle = "Version"

func (p *previewTrackPicker) onVersionTab() bool {
	return len(p.tabs) > 0 && p.tabs[p.tab].kind == previewVersionTab
}

func (p *previewTrackPicker) addVersionTab() {
	tab := previewTrackTab{kind: previewVersionTab, rows: make([]rendering.TrackRow, len(p.versions))}
	counts := make(map[[2]string]int, len(p.versions))
	for index, version := range p.versions {
		label, bitrate := versionLabel(version.Source, index)
		tab.rows[index] = rendering.TrackRow{Index: index, Label: label, Detail: bitrate, Active: version.Source.ID == p.tracks.SourceID}
		counts[[2]string{label, bitrate}]++
	}
	for index := range tab.rows {
		row := &tab.rows[index]
		if row.Active {
			tab.selected = index
		}
		if counts[[2]string{row.Label, row.Detail}] > 1 {
			row.Label = fmt.Sprintf("%d. %s", index+1, row.Label)
		}
	}
	p.tabs = append(p.tabs, tab)
	p.titles = append(p.titles, previewVersionTitle)
}

// versionLabel keeps the bitrate separate so long version names cannot clip it.
func versionLabel(source media.MediaSource, index int) (label, bitrate string) {
	size := source.VideoSize
	codec := ""
	rate := source.BitRate
	for _, stream := range source.MediaStreams {
		if stream.Type == "Video" {
			codec = stream.Codec
			if size.Width <= 0 || size.Height <= 0 {
				size = media.VideoSize{Width: stream.Width, Height: stream.Height}
			}
			if rate <= 0 {
				rate = stream.BitRate
			}
			break
		}
	}
	bitrate = versionBitrate(rate)
	if name := strings.TrimSpace(source.Name); name != "" {
		return name, bitrate
	}
	if size.Width <= 0 || size.Height <= 0 {
		return fmt.Sprintf("Version %d", index+1), bitrate
	}
	label = fmt.Sprintf("%d×%d", size.Width, size.Height)
	if codec != "" {
		label += " " + strings.ToUpper(codec)
	}
	return label, bitrate
}

// versionBitrate formats megabits to one decimal place.
func versionBitrate(rate int64) string {
	switch {
	case rate >= 1000000:
		return fmt.Sprintf("%.1f Mbps", float64(rate)/1000000)
	case rate >= 1000:
		return fmt.Sprintf("%d kbps", rate/1000)
	case rate > 0:
		return fmt.Sprintf("%d bps", rate)
	default:
		return ""
	}
}

func (s *browserSession) selectPreviewVersion(p *previewTrackPicker) bool {
	version := p.versions[p.tabs[p.tab].selected]
	if version.Source.ID == p.tracks.SourceID {
		return false
	}
	item := s.model.Current().Detail
	if itemID := version.Source.ItemID; itemID != "" && itemID != item.ID {
		// Keep the working preview until the alternate has its own metadata.
		if s.client == nil {
			return false
		}
		selected := *item
		selected.ID = itemID
		s.selection.cancel()
		s.selection.generation++
		p.pendingVersion = version.Source.ID
		s.startSelectionLoad(selected, false, true, false, p.pendingVersion)
		return true
	}
	p.explicitVersion = true
	p.showSubtitlesOff = false
	p.setSelection(version.Tracks, previewVersionTab)
	return true
}

func (s *browserSession) handlePreviewOptionsKey(p *previewTrackPicker, key control.Action) bool {
	if key == control.Back && p.refreshOnClose {
		p.pendingVersion = ""
		p.refreshOnClose = false
		p.visible = false
		s.refreshPreview()
		return true
	}
	if p.pendingVersion != "" {
		if key != control.Back {
			return false
		}
		s.cancelPreviewVersion(p)
	}
	if key == control.Open && p.onVersionTab() {
		return s.selectPreviewVersion(p)
	}
	return p.key(key)
}

// refreshPreview defers a late save refresh until the picker closes. Switching
// versions fetches new metadata and discards the old preview instead.
func (s *browserSession) refreshPreview() {
	if p := s.previewTracks(); p.visible {
		p.refreshOnClose = true
		return
	}
	s.selection.key = ""
	s.loadSelection()
}

func (s *browserSession) cancelPreviewVersion(p *previewTrackPicker) {
	p.pendingVersion = ""
	s.selection.cancel()
	s.selection.generation++
	// The alternate canceled the original preview's in-flight image requests.
	// Resume any missing artwork without reloading details or replacing drafts.
	item := *s.model.Current().Detail
	work, stop := context.WithCancel(s.ctx)
	s.selection.cancel = stop
	generation, loader := s.selection.generation, s.selection.loader
	go loader.itemImages(work, item, true, func(update artUpdate) {
		s.send(work, selectionResult{generation: generation, update: selectionUpdate{kind: selectionArtwork, art: update, err: update.err}})
	})
}

func (s *browserSession) applyPreviewVersion(r selectionResult) bool {
	p := s.previewTracks()
	if p.pendingVersion != r.versionSourceID {
		return false
	}
	err := r.update.err
	if err == nil && (r.tracks == nil || r.tracks.SourceID != p.pendingVersion) {
		err = playback.ErrVideoSourceUnavailable
	}
	if err != nil {
		s.cancelPreviewVersion(p)
		p.message = requestFailure(messagePreviewVersionFailed, err)
		return true
	}
	p.pendingVersion = ""
	p.refreshOnClose = false
	p.explicitVersion = true
	p.showSubtitlesOff = false
	item := r.update.detail
	s.model.Current().Detail = item
	p.itemID = item.ID
	if len(r.versions) > 0 {
		p.versions = r.versions
	}
	p.setSelection(*r.tracks, previewVersionTab)
	s.selection.key = "detail:" + item.ID
	s.selection.current = s.selection.loader.snapshot(*item, false)
	s.selection.err = ""
	s.loadChapters(item, nil)
	return true
}
