package rendering

import (
	"bytes"
	"image"
	"slices"
	"testing"
	"time"

	"mistervision/internal/caption"
	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/ui"
)

func TestPreviewUsesSharedButtonBadges(t *testing.T) {
	for _, height := range []int{240, 288} {
		for _, tc := range []struct {
			name, kind string
			position   int64
			labels     control.Labels
			want       []controlHint
		}{
			{"play", "Movie", 0, control.KeyboardLabels(), []controlHint{{"Esc", "Back"}, {"Enter", "Play"}}},
			{"resume episode", "Episode", 900000000, control.KeyboardLabels(), []controlHint{{"Tab", "Restart"}, {"Esc", "Back"}, {"Enter", "Resume"}}},
			{"custom controller", "Movie", 900000000, control.Labels{"open": "Cross", "select": "Touchpad", "back": "Circle"}, []controlHint{{"Touchpad", "Restart"}, {"Circle", "Back"}, {"Cross", "Resume"}}},
			{"unbound restart", "Movie", 900000000, control.Labels{"open": "Cross", "back": "Circle"}, []controlHint{{"Circle", "Back"}, {"Cross", "Resume"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				item := media.Item{Name: "Preview", Type: tc.kind, RunTimeTicks: 6000000000}
				item.UserData.PlaybackPositionTicks = tc.position
				s := Scene{Content: Content{Detail: &item, CanResume: tc.position > 0}, Controls: tc.labels, Now: time.Unix(100, 0)}
				got := renderScene(ui.New(640, height), nil, s, Animation{})
				want := ui.New(640, height)
				widths := s.footerControlWidths()
				rows := widths.rows(640, tc.want)
				bottom := height - 8 - safeY(640, height)
				widths.draw(want, bottom, rows)
				start := controlsTop(bottom, rows) * 640 * 4
				if !bytes.Equal(got[start:], want.Pixels[start:]) {
					t.Fatal("preview did not render the expected shared badges")
				}
			})
		}
	}
}

func TestControlLabelsReachSharedVideoRenderer(t *testing.T) {
	p := PlaybackPresentation{Active: true, ControlsVisible: true, Seekable: true, Title: "Episode"}
	s := Scene{Video: true, Playback: p, Now: time.Unix(100, 0), Controls: control.KeyboardLabels()}
	r := NewRenderer()
	keyboard := append([]byte(nil), r.Render(640, 240, s).Overlay...)
	expected := renderVideoOverlayOn(ui.NewOverlay(640, 240), p, s.Now, s.Controls, &caption.Renderer{}, 0)
	if !bytes.Equal(keyboard, expected) {
		t.Fatal("scene labels did not reach video overlay")
	}
	s.Controls = control.Labels{"seek-backward": "L1", "seek-forward": "R1", "open": "Cross", "back": "Circle", "up": "Hat up"}
	if bytes.Equal(keyboard, r.Render(640, 240, s).Overlay) {
		t.Fatal("controller kept keyboard instructions")
	}
	s.Playback.ControlsVisible = false
	if got := r.Render(640, 240, s).Overlay; !bytes.Equal(got, make([]byte, len(got))) {
		t.Fatal("hidden menu retained instructions")
	}
}

func TestVideoHintsPutContextBeforeTransport(t *testing.T) {
	for _, tc := range []struct {
		name     string
		playback PlaybackPresentation
		want     []controlHint
	}{
		{"live TV", PlaybackPresentation{TracksAvailable: true}, []controlHint{{"Select", "Options"}, {"A", "Stop"}, {"B", "Pause"}}},
		{"paused episode", PlaybackPresentation{Seekable: true, TracksAvailable: true, QueueNavigation: true, Paused: true}, []controlHint{{"Left", "-30s"}, {"Right", "+30s"}, {"LB", "Previous"}, {"RB", "Next"}, {"Select", "Options"}, {"A", "Stop"}, {"B", "Play"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := videoControlHints(nil, tc.playback); !slices.Equal(got, tc.want) {
				t.Fatalf("video hints = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestVideoTransportHintsWrapTogether(t *testing.T) {
	const width = 640
	p := PlaybackPresentation{Seekable: true, TracksAvailable: true, ChapterAction: control.MusicBrowse}
	want := []controlHint{{"A", "Stop"}, {"B", "Pause"}}
	rows := videoControlRows(width, nil, p)
	if len(rows) != 2 || !slices.Equal(rows[1], want) {
		t.Fatalf("wrapped video controls = %v, want %v on the second row", rows, want)
	}
	if !slices.Equal(slices.Concat(rows...), videoControlHints(nil, p)) {
		t.Fatal("wrapping changed the hint order")
	}

	p.ChapterAction = ""
	rows = videoControlRows(width, nil, p)
	if len(rows) != 1 || !slices.Equal(rows[0], videoControlHints(nil, p)) {
		t.Fatalf("video controls that fit should stay on one row: %v", rows)
	}
}

func TestControlRowsFitSafeAreaAndOmitUnboundActions(t *testing.T) {
	labels := control.Labels{"open": "Long button!", "back": "Other button", "up": "Stick upward"}
	for _, size := range [][2]int{{640, 240}, {640, 288}, {320, 240}} {
		rows := controlRows(size[0], videoControlHints(labels, PlaybackPresentation{}))
		count := 0
		for _, row := range rows {
			width := max(0, len(row)-1) * 20
			for _, hint := range row {
				width += hint.width()
				count++
			}
			if width > size[0]-48 {
				t.Fatal("instructions overflow", size, width)
			}
		}
		if count != 2 {
			t.Fatal("lost a bound action", count)
		}
		canvas := ui.NewOverlay(size[0], size[1])
		drawControls(canvas, size[1]-8-safeY(size[0], size[1]), rows)
		for y := 0; y < size[1]; y++ {
			for x := 0; x < size[0]; x++ {
				if (x < 24 || x >= size[0]-24) && canvas.Pixels[(y*size[0]+x)*4+3] != 0 {
					t.Fatal("legend escaped safe area")
				}
			}
		}
	}
	if rows := controlRows(640, videoControlHints(control.Labels{}, PlaybackPresentation{})); len(rows) != 0 {
		t.Fatal("unbound actions advertised", rows)
	}
}

func TestBrowsingUsesConfiguredBadges(t *testing.T) {
	for _, height := range []int{240, 288} {
		for _, tc := range []struct {
			name                                 string
			root, list, empty, failed, musicRoot bool
			clearGenreLabel                      string
			listShortcutLabel                    string
			genreShortcut, listShortcut          control.Action
			secondRow                            int
			labels                               control.Labels
			want                                 []controlHint
		}{
			{name: "keyboard carousel", root: true, labels: control.KeyboardLabels(), want: []controlHint{{"Tab", "List"}, {"F1", "About"}, {"Esc", "Exit"}, {"Enter", "Select"}}},
			{name: "controller carousel", root: true, want: []controlHint{{"Select", "List"}, {"Start", "About"}, {"A", "Exit"}, {"B", "Select"}}},
			{name: "controller library", want: []controlHint{{"A", "Back"}, {"B", "Select"}}},
			{name: "controller folder shortcut", listShortcut: control.MusicBrowse, listShortcutLabel: "Folders", want: []controlHint{{"Y", "Folders"}, {"A", "Back"}, {"B", "Select"}}},
			{name: "keyboard folder shortcut", listShortcut: control.BrowseLibrary, listShortcutLabel: "Folders", labels: control.KeyboardLabels(), want: []controlHint{{"F", "Folders"}, {"Esc", "Back"}, {"Enter", "Select"}}},
			{name: "root list", root: true, list: true, want: []controlHint{{"Select", "Carousel"}, {"Start", "About"}, {"A", "Exit"}, {"B", "Select"}}},
			{name: "music browsing", musicRoot: true, listShortcut: control.MusicBrowse, listShortcutLabel: "Artists", genreShortcut: control.Options, want: []controlHint{{"X", "Genres"}, {"Y", "Artists"}, {"A", "Back"}, {"B", "Select"}}},
			{name: "wrapped music genres", musicRoot: true, listShortcut: control.MusicBrowse, listShortcutLabel: "Artists", genreShortcut: control.Options, secondRow: 2, labels: control.Labels{control.Open: "Confirm selection button", control.Back: "Return to previous list button", control.Options: "X", control.MusicBrowse: "Y"}, want: []controlHint{{"X", "Genres"}, {"Y", "Artists"}, {"Return to previous list button", "Back"}, {"Confirm selection button", "Select"}}},
			{name: "clear active genre from picker", clearGenreLabel: "Show all albums", genreShortcut: control.Options, want: []controlHint{{"X", "Show all albums"}, {"A", "Back"}, {"B", "Select"}}},
			{name: "clear empty genre list", clearGenreLabel: "Show all artists", empty: true, labels: control.KeyboardLabels(), genreShortcut: control.MusicGenres, want: []controlHint{{"G", "Show all artists"}, {"Esc", "Back"}}},
			{name: "empty library", empty: true, want: []controlHint{{"A", "Back"}}},
			{name: "custom retry", failed: true, labels: control.Labels{"open": "Cross", "back": "Circle", "retry": "Triangle"}, want: []controlHint{{"Triangle", "Retry"}, {"Circle", "Back"}, {"Cross", "Select"}}},
			{name: "unbound actions", root: true, labels: control.Labels{"next": "Right", "back": "Esc"}, want: []controlHint{{"Esc", "Exit"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				total := 1234
				v := Content{Title: "Library", Page: media.Page{TotalRecordCount: &total}}
				if !tc.empty {
					for i := 0; i < VisibleRows(640, height); i++ {
						v.Page.Items = append(v.Page.Items, media.Item{Name: "Selected item", Type: "MusicArtist"})
					}
				}
				if tc.failed {
					v.Error = "Could not load library"
				}
				s := Scene{Content: v, Root: tc.root, ListMode: tc.list, Controls: tc.labels, LibraryViewRoot: tc.musicRoot, ListShortcutLabel: tc.listShortcutLabel, ListShortcut: tc.listShortcut, GenreShortcut: tc.genreShortcut, GenresAvailable: tc.genreShortcut != "", ClearGenreLabel: tc.clearGenreLabel, Now: time.Unix(100, 0)}
				got := renderScene(ui.New(640, height), nil, s, Animation{})
				want := ui.New(640, height)
				widths := s.footerControlWidths()
				rows := widths.rows(640, tc.want)
				if tc.secondRow != 0 {
					rows = [][]controlHint{tc.want[:tc.secondRow], tc.want[tc.secondRow:]}
				}
				bottom := height - 8 - safeY(640, height)
				widths.draw(want, bottom, rows)
				start := controlsTop(bottom, rows) * 640 * 4
				if !bytes.Equal(got[start:], want.Pixels[start:]) {
					t.Fatal("browsing badges differ or overlap list content, count, or error")
				}
			})
		}
	}
}

func TestGenreArrivalDoesNotResizeMusicList(t *testing.T) {
	for _, height := range []int{240, 288} {
		const width = 640
		total := 100
		scene := Scene{
			Content:           Content{Title: "Music / Artists", Page: media.Page{TotalRecordCount: &total}},
			LibraryViewRoot:   true,
			ListShortcut:      control.MusicBrowse,
			ListShortcutLabel: "Albums",
			GenreShortcut:     control.Options,
			Controls:          control.Labels{control.Open: "Confirm selection button", control.Back: "Return to previous list button", control.Options: "X", control.MusicBrowse: "Y"},
			Now:               time.Unix(100, 0),
		}
		for i := 0; i < VisibleRows(width, height); i++ {
			scene.Content.Page.Items = append(scene.Content.Page.Items, media.Item{Name: "Artist", Type: "MusicArtist"})
		}
		pending := renderScene(ui.New(width, height), nil, scene, Animation{})
		scene.GenresAvailable = true
		ready := renderScene(ui.New(width, height), nil, scene, Animation{})
		bottom := height - 8 - safeY(width, height)
		genre := controlHint{"X", "Genres"}
		browse := controlHint{"Y", "Albums"}
		controls := [][]controlHint{
			{genre, browse},
			{{"Return to previous list button", "Back"}, {"Confirm selection button", "Select"}},
		}
		start := controlsTop(bottom, controls) * width * 4
		if !bytes.Equal(pending[:start], ready[:start]) {
			t.Fatalf("genres resized the list at %d lines", height)
		}
		before := ui.New(width, height)
		drawControls(before, bottom, controls[1:])
		x := (width-genre.width()-20-scene.footerControlWidths().hintWidth(browse))/2 + genre.width() + 20
		drawControlHint(before, x, controlsTop(bottom, controls)+3, browse)
		if !bytes.Equal(pending[start:], before.Pixels[start:]) || bytes.Equal(pending[start:], ready[start:]) {
			t.Fatalf("genre hint did not appear in its reserved place at %d lines", height)
		}
	}
}

func TestTrackMenuAndSubtitlesUseSharedOverlay(t *testing.T) {
	now := time.Unix(100, 0)
	p := PlaybackPresentation{Tracks: &TrackMenu{Rows: []TrackRow{{Index: -1, Label: "Off", Active: true}, {Index: 1, Label: "English"}}}}
	for _, height := range []int{240, 288} {
		s := Scene{Video: true, Playback: p, Controls: control.KeyboardLabels(), Now: now}
		renderer := NewRenderer()
		frame := renderer.Render(640, height, s)
		if !bytes.Equal(frame.Overlay, renderVideoOverlayOn(ui.NewOverlay(640, height), p, now, s.Controls, &caption.Renderer{}, 0)) {
			t.Fatal("track picker bypassed shared renderer")
		}
		if bytes.Equal(frame.Overlay, make([]byte, len(frame.Overlay))) {
			t.Fatal("track picker is invisible")
		}
		s.Playback.Tracks = nil
		s.Playback.Subtitle = "A shared subtitle"
		s.Playback.ControlsVisible = false
		subtitle := append([]byte(nil), renderer.Render(640, height, s).Overlay...)
		if bytes.Equal(subtitle, make([]byte, len(subtitle))) {
			t.Fatal("hidden controls hid subtitles")
		}
		s.Playback.Subtitle = ""
		if !bytes.Equal(renderer.Render(640, height, s).Overlay, make([]byte, len(subtitle))) {
			t.Fatal("expired cue left stale pixels")
		}
	}
}

func TestTrackMenuPreviewShowsArtworkWithoutPreviewText(t *testing.T) {
	r := NewRenderer()
	art := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for i := range art.Pix {
		art.Pix[i] = 255
	}
	item := media.Item{Name: "First title", Overview: "First description", Type: "Movie"}
	s := Scene{
		Content:       Content{Detail: &item},
		Artwork:       Artwork{Backdrop: art},
		PreviewTracks: &TrackMenu{Tabs: []string{"Audio"}, Rows: []TrackRow{{Label: "English", Active: true}}},
	}
	before := bytes.Clone(r.Render(640, 240, s).UI)
	item.Name, item.Overview = "Second title", "Second description"
	if !bytes.Equal(before, r.Render(640, 240, s).UI) {
		t.Fatal("preview text showed through the track picker")
	}
	s.Artwork.Backdrop = nil
	if bytes.Equal(before, r.Render(640, 240, s).UI) {
		t.Fatal("track picker hid the preview artwork")
	}
}

func TestTrackMenuKeepsSharedFooter(t *testing.T) {
	const width = 640
	for _, height := range []int{240, 288} {
		for _, delay := range []string{"", "Subtitle delay: +0.5s"} {
			menu := &TrackMenu{Rows: []TrackRow{{Label: "English", Active: true}}, Delay: delay}
			actual := renderVideoOverlay(width, height, PlaybackPresentation{Tracks: menu}, time.Time{})
			expected := ui.NewOverlay(width, height)
			hints := []controlHint{{"Left/Right", "Tabs"}}
			if delay != "" {
				hints = append(hints, controlHint{"LB", "Earlier"}, controlHint{"RB", "Later"})
			}
			hints = append(hints, controlHint{"A", "Back"}, controlHint{"B", "Apply"})
			sy := safeY(width, height)
			bottom := height - 8 - sy
			controls := controlRows(width, hints)
			top := controlsTop(bottom, controls)
			expected.Shade(12, top, width-24, height-sy+8-top, 225)
			drawControls(expected, bottom, controls)
			if offset := top * width * 4; !bytes.Equal(actual[offset:], expected.Pixels[offset:]) {
				t.Fatalf("footer moved or changed at %d lines, delay %q", height, delay)
			}
		}
	}
}

func TestViewTabsSharePanelBoundsAndOpacity(t *testing.T) {
	now := time.Unix(100, 0)
	p := PlaybackPresentation{Tracks: &TrackMenu{Rows: []TrackRow{{Index: -1, Label: "Off", Active: true}, {Index: 1, Label: "English"}}}}
	for _, height := range []int{240, 288} {
		var want []byte
		for tab := 0; tab < 3; tab++ {
			p.Tracks.Tab = tab
			frame := renderVideoOverlayOn(ui.NewOverlay(640, height), p, now, control.KeyboardLabels(), &caption.Renderer{}, 0)
			// At the panel's left edge, the alpha channel captures its
			// extent and opacity independently of the rows and tabs.
			column := make([]byte, height)
			for y := 0; y < height; y++ {
				column[y] = frame[(y*640+60)*4+3]
			}
			if tab == 0 {
				want = column
			} else if !bytes.Equal(column, want) {
				t.Fatal("View tabs use different panel bounds or opacity")
			}
			if column[height/2] != 225 || frame[((height/2)*640+24)*4+3] != 0 {
				t.Fatal("track picker did not leave space around its translucent panel")
			}
		}
	}
}

func TestUnicodeSubtitlesUseFallbackOnBothOutputSizes(t *testing.T) {
	for _, height := range []int{240, 480} {
		s := Scene{Video: true, Playback: PlaybackPresentation{Subtitle: "††† ♪ Don’t go — please…"}}
		renderer := NewRenderer()
		frame := append([]byte(nil), renderer.Render(640, height, s).Overlay...)
		s.Playback.Subtitle = "??? ? Don?t go ? please?"
		replaced := renderer.Render(640, height, s).Overlay
		if bytes.Equal(frame, replaced) {
			t.Fatalf("Unicode subtitles replaced at height %d", height)
		}
	}
}

func TestCaptionSurvivesControlsAndClears(t *testing.T) {
	for _, height := range []int{240, 480} {
		r := NewRenderer()
		s := Scene{Video: true, Playback: PlaybackPresentation{Subtitle: "日本語の字幕 مرحبا"}}
		initial := bytes.Clone(r.Render(640, height, s).Overlay)
		s.Playback.ControlsVisible = true
		controls := bytes.Clone(r.Render(640, height, s).Overlay)
		if bytes.Equal(initial, controls) {
			t.Fatal("controls did not move caption")
		}
		s.Playback.ControlsVisible = false
		if !bytes.Equal(initial, r.Render(640, height, s).Overlay) {
			t.Fatal("hiding controls altered caption")
		}
		s.Playback.Subtitle = ""
		for _, value := range r.Render(640, height, s).Overlay {
			if value != 0 {
				t.Fatal("caption left stale pixels after clearing")
			}
		}
	}
}

func TestSubtitleVerticalOffsetRespectsSafeMarginAndControls(t *testing.T) {
	const w = 640
	const text = "First line\nSecond line\nThird line"
	for _, h := range []int{240, 480} {
		r := NewRenderer()
		r.SafeMargin = ui.Insets{Top: 6, Bottom: 8}
		s := Scene{Video: true}
		rows := func(offset int, controls bool) (top, bottom int) {
			r.SubtitleVerticalOffset = offset
			s.Playback.ControlsVisible = controls
			s.Playback.Subtitle = ""
			clearFrame := bytes.Clone(r.Render(w, h, s).Overlay)
			s.Playback.Subtitle = text
			frame := r.Render(w, h, s).Overlay
			top = h
			for y := range h {
				start, end := y*w*4, (y+1)*w*4
				if !bytes.Equal(frame[start:end], clearFrame[start:end]) {
					top = min(top, y)
					bottom = y + 1
				}
			}
			if bottom <= top {
				t.Fatalf("subtitle missing at height %d with offset %d and controls %v", h, offset, controls)
			}
			return top, bottom
		}
		top, bottom := rows(0, false)
		for _, offset := range []int{-8, 8} {
			a, b := rows(offset, false)
			if a != top+offset || b != bottom+offset {
				t.Fatalf("offset %d at height %d moved rows %d..%d to %d..%d", offset, h, top, bottom, a, b)
			}
		}
		a, b := rows(-1000, false)
		if a < r.SafeMargin.Top || b-a != bottom-top {
			t.Fatalf("large negative offset clipped the caption at height %d", h)
		}
		a, b = rows(1000, false)
		if b > h-r.SafeMargin.Bottom-8 || b-a != bottom-top {
			t.Fatalf("large positive offset clipped the caption at height %d", h)
		}
		a, b = rows(1000, true)
		viewportHeight := h - r.SafeMargin.Top - r.SafeMargin.Bottom
		menuTop := h - r.SafeMargin.Bottom - safeY(w, viewportHeight) - 8 - 46
		if b > menuTop-2 || b-a != bottom-top {
			t.Fatalf("caption overlapped the controls at height %d", h)
		}
	}
}

func BenchmarkVideoCaption(b *testing.B) {
	r := NewRenderer()
	s := Scene{Video: true, Playback: PlaybackPresentation{Subtitle: "The quick brown fox jumps over the lazy dog."}}
	r.Render(640, 240, s)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Render(640, 240, s)
	}
}

func TestTransportIndicatorOnMusicAndVideo(t *testing.T) {
	for _, audio := range []bool{true, false} {
		r := NewRenderer()
		s := Scene{Audio: audio, Video: !audio, Content: Content{Detail: &media.Item{Name: "Track"}}}
		render := func(icon TransportIndicator) []byte {
			s.Playback.Transport = icon
			s.Playback.TransportOpacity = 255
			frame := r.Render(640, 240, s)
			if s.Video {
				return bytes.Clone(frame.Overlay)
			}
			return bytes.Clone(frame.UI)
		}
		base := render(TransportHidden)
		pause, play := render(TransportPause), render(TransportPlay)
		if bytes.Equal(pause, play) {
			t.Fatal("pause and play must have distinct glyphs")
		}
		for _, shown := range [][]byte{pause, play} {
			if bytes.Equal(shown, base) {
				t.Fatal("missing indicator")
			}
			for y := range 240 {
				for x := range 640 {
					if x >= 550 && x < 610 && y >= 12 && y < 45 {
						continue
					}
					at := (y*640 + x) * 4
					if !bytes.Equal(shown[at:at+4], base[at:at+4]) {
						t.Fatalf("changed pixel outside badge at %d,%d", x, y)
					}
				}
			}
		}
		if !bytes.Equal(base, render(TransportHidden)) {
			t.Fatal("expired indicator left pixels behind")
		}
	}
}

func TestTransportGlyphCenteredOnTranslucentTile(t *testing.T) {
	for _, icon := range []TransportIndicator{TransportPlay, TransportPause} {
		c := ui.NewOverlay(320, 240)
		drawTransportIndicator(c, icon, 255, 0)
		var tile, glyph image.Rectangle
		for y := range c.Height {
			for x := range c.Width {
				i := (y*c.Width + x) * 4
				pixel := image.Rect(x, y, x+1, y+1)
				switch c.Pixels[i+3] {
				case 0:
					continue
				case 255:
					if c.Pixels[i+2] != 0xf7 {
						t.Fatalf("unexpected opaque border at %v", pixel.Min)
					}
					glyph = glyph.Union(pixel)
				case 210:
					if c.Pixels[i]|c.Pixels[i+1]|c.Pixels[i+2] != 0 {
						t.Fatal("tile must shade the background black")
					}
				default:
					t.Fatal("unexpected tile opacity")
				}
				tile = tile.Union(pixel)
			}
		}
		if glyph.Empty() || glyph.Min.Sub(tile.Min) != tile.Max.Sub(glyph.Max) {
			t.Fatalf("indicator %d: unequal padding around %v in %v", icon, glyph, tile)
		}
	}
}

func TestTransportFadesTileAndGlyphTogether(t *testing.T) {
	for _, c := range []*ui.Canvas{ui.NewOverlay(320, 240), ui.New(320, 240), ui.NewRaster(320, 240, 640, 480)} {
		// A white backdrop makes any dark fringe under the white glyph visible.
		c.Rect(0, 0, 320, 240, 0xffffff)
		original := bytes.Clone(c.Pixels)
		drawTransportIndicator(c, TransportPause, 255, 0)
		full := bytes.Clone(c.Pixels)
		for _, opacity := range []uint8{192, 128, 64, 0} {
			copy(c.Pixels, original)
			drawTransportIndicator(c, TransportPause, opacity, 0)
			for i, v := range c.Pixels {
				want := (int(original[i])*(255-int(opacity)) + int(full[i])*int(opacity) + 127) / 255
				if int(v) != want {
					t.Fatalf("opacity %d: byte %d = %d, want %d", opacity, i, v, want)
				}
			}
		}
	}
	c := ui.NewOverlay(320, 240)
	drawTransportIndicator(c, TransportPlay, 128, 0)
	for _, p := range []struct {
		x, y int
		want byte
	}{{280, 26, 105}, {287, 27, 128}} {
		if got := c.Pixels[(p.y*320+p.x)*4+3]; got != p.want {
			t.Fatalf("half-faded overlay alpha at %d,%d = %d, want %d", p.x, p.y, got, p.want)
		}
	}
}

func TestMusicViewSwitchKeepsControlsInPlace(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		labels        control.Labels
	}{
		{640, 240, nil},
		{640, 480, control.Labels{control.Open: "Long selection badge", control.Back: "Esc", control.Options: "X", control.MusicBrowse: "Y"}},
		{960, 540, control.KeyboardLabels()},
	} {
		width, height := tc.width, tc.height
		bottom := height - 8 - safeY(width, height)
		// Long custom labels can put the row right at the wrap boundary.
		footerStart := (bottom - 2*controlRowHeight) * width * 4
		scene := Scene{
			Content:         Content{Title: "Music", Loading: true},
			LibraryViewRoot: true,
			GenreShortcut:   control.Options,
			GenresAvailable: true,
			Controls:        tc.labels,
			ListShortcut:    control.MusicBrowse,
			Now:             time.Unix(100, 0),
		}
		if tc.labels != nil && tc.labels.Name(control.MusicBrowse) == "" {
			scene.ListShortcut = control.BrowseLibrary
		}
		var positions []image.Point
		for _, shortcut := range []string{"Artists", "Albums", "Tracks", "Folders"} {
			scene.ListShortcutLabel = shortcut
			scene.Content.Loading = false
			scene.Content.Page.Items = []media.Item{{Name: "Selection", Type: "MusicArtist"}}
			loaded := renderScene(ui.New(width, height), nil, scene, Animation{})
			scene.Content.LoadingMessage = "Loading " + shortcut + "..."
			delayed := renderScene(ui.New(width, height), nil, scene, Animation{})
			badgeStart := controlsTop(bottom, scene.listControls(width)) * width * 4
			if bytes.Equal(loaded, delayed) || !bytes.Equal(loaded[badgeStart:], delayed[badgeStart:]) {
				t.Fatalf("loading %s was invisible or changed the badges at %dx%d", shortcut, width, height)
			}
			scene.Content.LoadingMessage = ""
			scene.Content.Loading = true
			scene.Content.Page.Items = nil
			waiting := renderScene(ui.New(width, height), nil, scene, Animation{})
			for _, frame := range [][]byte{loaded, waiting} {
				got := footerBadgePositions(frame, footerStart, width)
				if positions == nil {
					positions = got
				}
				if len(got) != 4 || !slices.Equal(got, positions) {
					t.Fatalf("%s moved the badges at %dx%d: got %v, want %v", shortcut, width, height, got, positions)
				}
			}
		}
	}
}

func TestEmptyFilteredMusicViewsKeepClearActionInPlace(t *testing.T) {
	const width, height = 640, 240
	bottom := height - 8 - safeY(width, height)
	footerStart := (bottom - 2*controlRowHeight) * width * 4
	scene := Scene{
		Content:           Content{Title: "Ambient / Music / Albums"},
		LibraryViewRoot:   true,
		ListShortcut:      control.MusicBrowse,
		ListShortcutLabel: "Artists",
		ClearGenreLabel:   "Show all albums",
		GenreShortcut:     control.Options,
		GenresAvailable:   true,
		Now:               time.Unix(100, 0),
	}
	albums := renderScene(ui.New(width, height), nil, scene, Animation{})
	scene.ListShortcutLabel = "Albums"
	scene.ClearGenreLabel = "Show all artists"
	artists := renderScene(ui.New(width, height), nil, scene, Animation{})
	want := footerBadgePositions(albums, footerStart, width)
	if got := footerBadgePositions(artists, footerStart, width); len(want) != 3 || !slices.Equal(got, want) {
		t.Fatalf("empty filtered views must show X, Y, and A at fixed positions: got %v, want %v", got, want)
	}
}

func TestMusicFooterCountsShareReadableBaseline(t *testing.T) {
	const width, height = 640, 240
	bottom := height - 8 - safeY(width, height)
	badgeTop := controlsTop(bottom, nil)
	scene := Scene{
		LibraryViewRoot: true,
		ListShortcut:    control.MusicBrowse,
		GenreShortcut:   control.Options,
		GenresAvailable: true,
		Content:         Content{Page: media.Page{Items: []media.Item{{Name: "Selection"}}}},
	}
	var top, end int
	for i, total := range []int{4100, 1332} {
		scene.Content.Page.TotalRecordCount = &total
		scene.ListShortcutLabel = []string{"Artists", "Albums"}[i]
		frame := renderScene(ui.New(width, height), nil, scene, Animation{})
		first, last := badgeTop, 0
		for y := badgeTop - 24; y < badgeTop; y++ {
			for x := width - 96; x < width-24; x++ {
				if frame[(y*width+x)*4] >= 128 {
					first, last = min(first, y), y+1
				}
			}
		}
		if last-first < 6 {
			t.Fatalf("count for %d items has only %d bright scanlines", total, last-first)
		}
		if i == 0 {
			top, end = first, last
		} else if first != top || last != end {
			t.Fatalf("count for %d items spans scanlines %d–%d, want %d–%d", total, first, last, top, end)
		}
	}
}

// footerBadgePositions locates each gray badge's top-left pixel independently
// of the text and the badge width.
func footerBadgePositions(frame []byte, start, width int) []image.Point {
	gray := []byte{0x60, 0x60, 0x60}
	var positions []image.Point
	for offset := start; offset < len(frame); offset += 4 {
		left, above := offset-4, offset-width*4
		if bytes.Equal(frame[offset:offset+3], gray) &&
			!bytes.Equal(frame[left:left+3], gray) && !bytes.Equal(frame[above:above+3], gray) {
			positions = append(positions, image.Pt(offset/4%width, offset/4/width))
		}
	}
	return positions
}

func TestAlbumPlaybackFooterIdentifiesPlayingOccurrenceAndKeepsItsWidth(t *testing.T) {
	playingRow := 5
	s := Scene{
		AlbumListening: true, OptionsAvailable: true, NowPlayingID: "song", NowPlayingRow: &playingRow,
		Content: Content{Start: playingRow, Page: media.Page{Items: []media.Item{
			{ID: "song", Type: "Audio", Name: "First occurrence"},
			{ID: "song", Type: "Audio", Name: "Second occurrence"},
		}}},
	}
	for _, width := range []int{640, 320} {
		s.Content.Selected = 0
		current := s.listControls(width)
		s.Content.Selected = 1
		other := s.listControls(width)
		if len(current) != len(other) {
			t.Fatal("focus changed the footer row count")
		}
		row := len(current) - 1
		last := len(current[row]) - 1
		currentHint, otherHint := current[row][last], other[row][last]
		if currentHint != (controlHint{"B", returnToPlayer}) || otherHint != (controlHint{"B", "Play"}) {
			t.Fatalf("wrong album action for repeated song: %+v / %+v", currentHint, otherHint)
		}
		widths := s.footerControlWidths()
		if widths.hintWidth(currentHint) != widths.hintWidth(otherHint) {
			t.Fatal("focus changed the footer hint width")
		}
	}
}
