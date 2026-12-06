package rendering

import (
	"bytes"
	"testing"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/ui"
)

func TestPreviewTrackHintKeepsOtherControlsAndLayoutFixed(t *testing.T) {
	for _, tc := range []struct {
		labels control.Labels
		action control.Action
	}{
		{nil, control.MusicBrowse},
		{control.KeyboardLabels(), control.PreviewTracks},
	} {
		for _, h := range []int{240, 288} {
			s := Scene{
				Controls: tc.labels, OptionsAvailable: true, PreviewTrackAction: tc.action,
				Content: Content{CanResume: true, Detail: &media.Item{Type: "Movie", Name: "Movie", Overview: "A short synopsis"}},
			}
			const w = 640
			before := renderScene(ui.New(w, h), nil, s, Animation{})
			s.PreviewTracksAvailable = true
			after := renderScene(ui.New(w, h), nil, s, Animation{})
			if bytes.Equal(before, after) {
				t.Fatal("track hint did not appear")
			}
			bottom := h - 8 - safeY(w, h) - controlBottomInset
			for y := range h {
				for x := range w {
					i := (y*w + x) * 4
					if bytes.Equal(before[i:i+4], after[i:i+4]) {
						continue
					}
					if y < bottom-3 || y > bottom+10 || before[i] != 0 || before[i+1] != 0 || before[i+2] != 0 {
						t.Fatalf("hint changed existing content at %d,%d for height %d", x, y, h)
					}
				}
			}
		}
	}
}

func TestPreviewTrackSummaryUsesReservedLine(t *testing.T) {
	const w = 640
	for _, h := range []int{240, 288} {
		s := Scene{
			OptionsAvailable: true, PreviewTracksAvailable: true, PreviewTrackAction: control.MusicBrowse,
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
