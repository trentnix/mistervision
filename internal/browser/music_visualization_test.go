package browser

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
	"mistervision/internal/musicviz"
	"mistervision/internal/playback"
	"mistervision/internal/settings"
)

func TestMissingMusicAssetIsLoggedBeforeNotice(t *testing.T) {
	s := testSession(t)
	path := filepath.Join(t.TempDir(), "log")
	log, err := diagnostics.Open(diagnostics.Config{Enabled: true, Path: path, MaxBytes: 4096})
	if err != nil {
		t.Fatal(err)
	}
	s.config.Diagnostics = log
	s.handleMusicAssets(musicAssetsResult{index: 0, err: fmt.Errorf("private asset path: %w", os.ErrNotExist)})
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(data, &event); err != nil {
		t.Fatal(err)
	}
	if event["msg"] != "configuration.fallback" || event["configuration"] != "music_visuals" || event["fallback"] != "selected-background-unavailable" || event["error_kind"] != "not-found" {
		t.Fatal(event)
	}
	if strings.Contains(string(data), "private") {
		t.Fatal("asset path exposed")
	}
	if s.music.error == "" {
		t.Fatal("logging removed the visible notice")
	}
}

// TestMusicFallbacksPreservePlayback runs real asset failures
// through the session, then exercises pause and preset selection after recovery.
func TestMusicFallbacksPreservePlayback(t *testing.T) {
	for _, tc := range []struct {
		name, data, kind, fallback string
	}{
		{"missing asset", "missing.png", "not-found", "selected-background-unavailable"},
		{"non-image asset", "private.txt", "invalid", "selected-background-unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSession(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "private.txt"), []byte("private asset contents"), 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "events.log")
			log, err := diagnostics.Open(diagnostics.Config{Enabled: true, Path: path, MaxBytes: 65536})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { log.Close() })
			s.config.Diagnostics = log
			s.controller.item.Type = "Audio"
			data := `{"default":"Custom","backgrounds":[{"name":"Custom","type":"image","files":["` + tc.data + `"]},{"name":"Off","type":"none"}]}`
			library, err := musicviz.ParsePresets(settings.Section{Path: filepath.Join(dir, "settings.json"), Data: []byte(data)})
			if err != nil {
				t.Fatal(err)
			}
			s.music.library = library
			s.music.loading = true
			loaded, assetErr := library.LoadAssets(0)
			if assetErr == nil {
				t.Fatal("expected unavailable asset")
			}
			s.handleMusicAssets(musicAssetsResult{music: loaded, index: 0, err: assetErr})
			if s.music.loading || s.music.error == "" || s.music.library != library {
				t.Fatal("asset recovery lost presets or left loading active")
			}
			s.cycleMusicBackground()
			if s.music.index != 1 || s.music.error != "" || s.music.loading {
				t.Fatal("cannot select a working preset after asset failure")
			}
			if !s.controller.running {
				t.Fatal("background failure stopped playback")
			}
			s.controller.Key(control.Open, time.Now())
			expectCommand(t, s.controller.active.controls, playback.SetPaused)
			if err := log.Close(); err != nil {
				t.Fatal(err)
			}
			events, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var event map[string]any
			if err := json.Unmarshal(events, &event); err != nil {
				t.Fatal(err)
			}
			if event["msg"] != "configuration.fallback" || event["configuration"] != "music_visuals" || event["fallback"] != tc.fallback || event["error_kind"] != tc.kind {
				t.Fatal(event)
			}
			if strings.Contains(string(events), "private") || strings.Contains(string(events), dir) {
				t.Fatal("music fallback exposed private data")
			}
		})
	}
}

// Artwork availability changes the cycle without changing the stored preference.
func TestMusicArtworkBackgroundCycle(t *testing.T) {
	s := testSession(t)
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.music.library = library
	art := image.NewRGBA(image.Rect(0, 0, 16, 9))
	none, eq := library.Index("None"), library.Index("EQ Bars")
	for _, tc := range []struct {
		name            string
		cover, backdrop image.Image
		cycle           []int
	}{
		{"both", art, art, []int{musicviz.ArtworkBackground, none, eq}},
		{"cover", art, nil, []int{none, eq}},
		{"backdrop", nil, art, []int{none, eq}},
		{"neither", nil, nil, []int{eq, none}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.music = musicPresentation{library: library}
			s.selection.current.artwork.Primary = tc.cover
			s.selection.current.artwork.Backdrop = tc.backdrop
			for i := 0; i <= len(tc.cycle); i++ {
				want := tc.cycle[i%len(tc.cycle)]
				if got := s.music.backgroundIndex(tc.backdrop != nil, tc.cover != nil, false); got != want {
					t.Fatalf("step %d: got %d, want %d", i, got, want)
				}
				s.cycleMusicBackground()
			}
		})
	}
}

func TestMusicBackgroundRemembersChoiceAcrossPlayback(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i, preset := range library.Config.Backgrounds {
		if preset.NeedsCover() {
			continue
		}
		m := musicPresentation{library: library, index: i, manual: true}
		for _, available := range []bool{true, false, true} {
			if got := m.backgroundIndex(available, available, false); got != i {
				t.Fatalf("%s changed after stopping or selecting another song", preset.Name)
			}
		}
		if got := m.backgroundIndex(false, false, true); got != i {
			t.Fatal("pending artwork replaced a remembered effect")
		}
	}
	m := musicPresentation{library: library, manual: true, backdrop: true}
	if got := m.backgroundIndex(false, false, true); got != musicviz.ArtworkBackground {
		t.Fatal("artwork loading flashed an effect")
	}
	if got := m.backgroundIndex(false, false, false); got != library.Index("EQ Bars") {
		t.Fatal("missing background did not use the default effect")
	}
	if got := m.backgroundIndex(true, false, false); got != library.Index("None") {
		t.Fatal("fallback erased the artwork preference")
	}
}

func TestAutomaticArtistBackdropFallback(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	m := musicPresentation{library: library}
	eq := library.Index("EQ Bars")
	for _, tc := range []struct {
		backdrop, cover, pending bool
		want                     int
	}{
		{false, false, true, musicviz.ArtworkBackground}, {false, true, false, library.Index("None")}, {true, false, true, library.Index("None")}, {true, true, false, musicviz.ArtworkBackground}, {true, false, false, library.Index("None")}, {false, false, false, eq},
	} {
		if got := m.backgroundIndex(tc.backdrop, tc.cover, tc.pending); got != tc.want {
			t.Fatalf("%+v: got %d", tc, got)
		}
	}
	library.Config.Backgrounds = library.Config.Backgrounds[:1]
	if m.backgroundIndex(false, false, false) != library.Index("None") {
		t.Fatal("custom cycle without EQ did not use its available preset")
	}
}

func TestMusicSpinningRequiresCoverNotBackdrop(t *testing.T) {
	library, err := musicviz.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	library.Config.Backgrounds = append(library.Config.Backgrounds, musicviz.Preset{Name: "Now Spinning", Type: "spinning"})
	spin := library.Index("Now Spinning")
	m := musicPresentation{library: library, index: spin, manual: true}
	if got := m.backgroundIndex(false, true, false); got != spin {
		t.Fatal("spinning with a cover incorrectly required a backdrop")
	}
	if got := m.backgroundIndex(true, false, false); got != library.Index("None") {
		t.Fatal("missing cover did not fall back to available backdrop")
	}
	if got := m.backgroundIndex(false, false, false); got != library.Index("EQ Bars") {
		t.Fatal("missing cover did not fall back to default effect")
	}
	if got := m.backgroundIndex(true, true, false); got != spin {
		t.Fatal("fallback erased the spinning preference")
	}
	library.Config.Default = "Now Spinning"
	if got := m.backgroundIndex(false, false, false); got < 0 || library.Config.Backgrounds[got].NeedsCover() {
		t.Fatal("unavailable configured default did not fall back safely")
	}
}

func TestMusicAssetLoaderLoadsEffectiveFallback(t *testing.T) {
	s := setupMusicSession(t)
	s.ctx = t.Context()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fallback.png"), artPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	data := `{"default_background":"Spinning","backgrounds":[{"name":"Spinning","type":"spinning"},{"name":"Fallback","type":"image","files":["fallback.png"]}]}`
	library, err := musicviz.ParsePresets(settings.Section{Path: filepath.Join(dir, "settings.json"), Data: []byte(data)})
	if err != nil {
		t.Fatal(err)
	}
	s.music.library = library
	s.music.index = library.Index("Spinning")
	fallback := s.music.backgroundIndex(false, false, false)
	if fallback != library.Index("Fallback") || library.Ready(fallback) {
		t.Fatal("fixture did not select the unloaded fallback")
	}
	s.loadMusicAssets(fallback)
	select {
	case result := <-s.events:
		result.apply(s)
	case <-time.After(2 * time.Second):
		t.Fatal("effective fallback never loaded")
	}
	if !s.music.library.Ready(fallback) || s.music.index != library.Index("Spinning") || s.music.error != "" {
		t.Fatal("fallback did not load without replacing the configured preference")
	}
}
