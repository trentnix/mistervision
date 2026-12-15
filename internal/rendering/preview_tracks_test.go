package rendering

import (
	"bytes"
	"strings"
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/ui"
)

func TestVersionBitrateRemainsVisibleWithLongName(t *testing.T) {
	const w, h, x, top, width = 640, 240, 72, 60, 496
	draw := func(label, bitrate string) *ui.Canvas {
		canvas := ui.New(w, h)
		menu := TrackMenu{Rows: []TrackRow{{Label: label, Detail: bitrate, Active: true}}}
		drawTrackRows(canvas, x, top, width, top+24, &menu)
		return canvas
	}
	const bitrate = "42.001 Mbps"
	short := draw("Version name", bitrate)
	long := draw(strings.Repeat("Version name ", 12), bitrate)
	without := draw("Version name", "")
	detailRight := x + width - 32 - short.MeasureText("Selected", 1) - 18
	detailLeft := detailRight - short.MeasureText(bitrate, 1)
	var detailDrawn bool
	for y := top; y < top+24; y++ {
		from, to := (y*w+detailLeft)*4, (y*w+detailRight)*4
		if !bytes.Equal(short.Pixels[from:to], long.Pixels[from:to]) {
			t.Fatal("long version name changed the bitrate pixels")
		}
		detailDrawn = detailDrawn || !bytes.Equal(short.Pixels[from:to], without.Pixels[from:to])
	}
	if !detailDrawn {
		t.Fatal("bitrate did not render in its reserved column")
	}
}

func TestPreviewShowsSelectedVersionDuration(t *testing.T) {
	const w, h = 640, 240
	const original, alternate = 90 * 600000000, 120 * 600000000
	scene := Scene{Content: Content{Detail: &media.Item{Type: "Movie", Name: "Movie", RunTimeTicks: original}}}
	before := renderScene(ui.New(w, h), nil, scene, Animation{})
	scene.PreviewDurationTicks = alternate
	selected := renderScene(ui.New(w, h), nil, scene, Animation{})
	scene.PreviewDurationTicks = 0
	scene.Content.Detail.RunTimeTicks = alternate
	want := renderScene(ui.New(w, h), nil, scene, Animation{})
	if bytes.Equal(before, selected) || !bytes.Equal(selected, want) {
		t.Fatal("the selected version's duration did not replace the library duration in the preview")
	}
}

func TestPreviewTrackHintShowsWithoutAvailableChoices(t *testing.T) {
	for _, tc := range []struct {
		labels control.Labels
		action control.Action
		want   []controlHint
	}{
		{nil, control.Options, []controlHint{{"X", "Playback Options"}, {"A", "Back"}, {"B", "Play"}}},
		{control.KeyboardLabels(), control.PreviewTracks, []controlHint{{"T", "Playback Options"}, {"Esc", "Back"}, {"Enter", "Play"}}},
	} {
		const w, h = 640, 240
		scene := Scene{
			Controls: tc.labels, PreviewTrackAction: tc.action,
			Content: Content{Detail: &media.Item{Type: "Movie", Name: "Movie", Overview: "A short synopsis"}},
		}
		got := renderScene(ui.New(w, h), nil, scene, Animation{})
		want := ui.New(w, h)
		bottom := h - 8 - safeY(w, h)
		rows := controlRows(w, tc.want)
		drawControls(want, bottom, rows)
		footer := controlsTop(bottom, rows) * w * 4
		if !bytes.Equal(got[footer:], want.Pixels[footer:]) {
			t.Fatalf("preview without tracks did not render the expected footer: %v", tc.want)
		}
	}
}

func TestPreviewTrackSummaryUsesReservedLine(t *testing.T) {
	const w = 640
	for _, h := range []int{240, 288} {
		s := Scene{
			OptionsAvailable: true, PreviewTrackAction: control.Options,
			Content: Content{Detail: &media.Item{Type: "Movie", Name: "Movie", Overview: "Synopsis with enough text to fill more than one line at the CRT width."}},
		}
		for _, overview := range []string{s.Content.Detail.Overview, ""} {
			s.Content.Detail.Overview = overview
			s.PreviewTrackSummary = TrackSummary{}
			before := renderScene(ui.New(w, h), nil, s, Animation{})
			for _, summary := range []TrackSummary{
				{Audio: "Japanese audio"},
				{Subtitles: "Subtitles off"},
				{
					Audio:     "Japanese audio — Original theatrical stereo from the restored archival master",
					Subtitles: "English SDH subtitles — Full dialogue, lyrics, and descriptive sound cues",
				},
			} {
				s.PreviewTrackSummary = summary
				after := renderScene(ui.New(w, h), nil, s, Animation{})
				left, right := false, false
				footer := controlsTop(h-8-safeY(w, h), nil)
				for y := range h {
					for x := range w {
						i := (y*w + x) * 4
						if bytes.Equal(before[i:i+4], after[i:i+4]) {
							continue
						}
						if y < footer-18 || y >= footer || x < 32 || x >= w-32 {
							t.Fatalf("summary moved preview content or escaped its line at %d,%d", x, y)
						}
						left, right = left || x < w/2, right || x >= w/2
					}
				}
				if !left || !right {
					t.Fatalf("summary did not span its centered line: %+v", summary)
				}
			}
		}
	}
}

func TestPreviewChapterHintKeepsFooterAndVideoPreviewFixed(t *testing.T) {
	const w, h = 640, 240
	scene := Scene{
		Content:              Content{CanResume: true, Detail: &media.Item{Type: "Movie", Name: "Movie", Overview: "A short synopsis"}},
		PreviewTrackAction:   control.Options,
		PreviewChapterAction: control.MusicBrowse,
		OptionsAvailable:     true,
	}
	bottom := h - 8 - safeY(w, h)
	before := renderScene(ui.New(w, h), nil, scene, Animation{})
	scene.PreviewChaptersAvailable = true
	after := renderScene(ui.New(w, h), nil, scene, Animation{})

	hints := []controlHint{
		{"Down", "Mark watched"}, {"Select", "Restart"}, {"X", "Playback Options"},
		{"Y", "Chapters"}, {"A", "Back"}, {"B", "Resume"},
	}
	rows := controlRows(w, hints[:3], hints[3:])
	footer := controlsTop(bottom, rows) * w * 4
	for _, tc := range []struct {
		name  string
		frame []byte
		rows  [][]controlHint
	}{
		{"without chapters", before, controlRows(w, hints[:3], hints[4:])},
		{"with chapters", after, rows},
	} {
		want := ui.New(w, h)
		drawControls(want, bottom, tc.rows)
		if !bytes.Equal(tc.frame[footer:], want.Pixels[footer:]) {
			t.Errorf("video preview %s did not center the expected controls", tc.name)
		}
	}
	if !bytes.Equal(before[:footer], after[:footer]) {
		t.Fatal("showing the chapter hint moved the rest of the preview")
	}
}
