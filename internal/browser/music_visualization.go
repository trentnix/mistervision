package browser

import (
	"time"

	"mistervision/internal/musicviz"
	"mistervision/internal/playback"
)

// musicPresentation owns music display preferences and the latest audio
// measurement. Effect animation itself belongs to rendering.RasterRenderer.
type musicPresentation struct {
	library    *musicviz.Library
	index      int
	manual     bool // A user-selected background persists until the app closes.
	backdrop   bool
	labelUntil time.Time
	levels     playback.AudioLevels
	levelTime  time.Time
	assetIndex int
	loading    bool
	error      string

	hideTrackInfo bool // Retained across tracks and playback sessions.
}

// refreshMusicAssets follows artwork availability as asynchronous lookups finish.
// Rendering reads the resolved index without starting background work.
func (s *browserSession) refreshMusicAssets() {
	if s.model.MusicQueueActive() {
		art := s.selection.visible().artwork
		index := s.music.backgroundIndex(art.Backdrop != nil, art.Primary != nil, s.selection.coverPending || s.selection.backdropPending)
		s.loadMusicAssets(index)
	}
}

func (s *browserSession) cycleMusicBackground() {
	if s.music.library == nil {
		return
	}
	art := s.selection.visible().artwork
	index := s.music.backgroundIndex(art.Backdrop != nil, art.Primary != nil, s.selection.coverPending || s.selection.backdropPending)
	// Artwork is the slot before the configured presets. Skip missing images
	// rather than presenting an empty background or a disc without its cover.
	for range len(s.music.library.Config.Backgrounds) + 1 {
		index++
		if index == len(s.music.library.Config.Backgrounds) {
			index = musicviz.ArtworkBackground
		}
		if index == musicviz.ArtworkBackground {
			if art.Backdrop == nil || art.Primary == nil {
				continue
			}
		} else if s.music.library.Config.Backgrounds[index].NeedsCover() && art.Primary == nil {
			continue
		}
		s.music.backdrop = index == musicviz.ArtworkBackground
		if s.music.backdrop {
			s.music.index = s.music.fallbackPreset()
		} else {
			s.music.index = index
		}
		s.music.manual = true
		break
	}
	s.music.labelUntil = time.Now().Add(1500 * time.Millisecond)
	s.music.error = ""
	s.loadMusicAssets(index)
}

// backgroundIndex preserves the listener's choice across playback sessions.
// Artwork-dependent choices fall back only while their required image is absent.
func (m *musicPresentation) backgroundIndex(backdrop, cover, pending bool) int {
	if m.library == nil {
		return m.index
	}
	index := m.library.Index(m.library.Config.Default)
	if m.manual {
		index = m.index
		if m.backdrop {
			index = musicviz.ArtworkBackground
		}
	}
	if index >= 0 && (cover || !m.library.Config.Backgrounds[index].NeedsCover()) {
		return index
	}
	if backdrop && cover {
		return musicviz.ArtworkBackground
	}
	if backdrop || cover {
		for i, preset := range m.library.Config.Backgrounds {
			if preset.Type == "none" {
				return i
			}
		}
		// Custom cycles can omit None. Keep the available image on screen.
		return musicviz.ArtworkBackground
	}
	if pending {
		return musicviz.ArtworkBackground
	}
	return m.fallbackPreset()
}

// fallbackPreset prefers EQ when artwork is missing, then another usable preset
// in the listener's configured cycle.
func (m *musicPresentation) fallbackPreset() int {
	for i, p := range m.library.Config.Backgrounds {
		if p.Type == "eq-bars" {
			return i
		}
	}
	for i, p := range m.library.Config.Backgrounds {
		if !p.NeedsCover() {
			return i
		}
	}
	// A configuration containing only spinning effects has no usable effect.
	return musicviz.ArtworkBackground
}

// loadMusicAssets follows the displayed preset, including a fallback chosen
// because the current track lacks artwork. Only one worker updates the library.
func (s *browserSession) loadMusicAssets(index int) {
	if s.music.assetIndex != index {
		s.music.assetIndex = index
		s.music.error = ""
	}
	library := s.music.library
	if library == nil || index < 0 || s.music.loading || s.music.error != "" || library.Ready(index) {
		return
	}
	s.music.loading = true
	go func() {
		loaded, err := library.LoadAssets(index)
		s.send(s.ctx, musicAssetsResult{music: loaded, index: index, err: err})
	}()
}

func (s *browserSession) handleMusicAssets(r musicAssetsResult) bool {
	s.music.loading = false
	if r.err != nil {
		s.config.Diagnostics.ConfigurationFallback("music_visuals", "selected-background-unavailable", r.err)
	}
	if r.err == nil {
		s.music.library = r.music
	} else if r.index == s.music.assetIndex {
		s.music.error = messageMusicBackgroundFailed
	}
	return true
}
