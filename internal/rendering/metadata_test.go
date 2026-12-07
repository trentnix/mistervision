package rendering

import (
	"testing"

	"mistervision/internal/media"
)

func TestContinueLabels(t *testing.T) {
	season, episode := 1, 4
	item := media.Item{Name: "Episode name", Type: "Episode", SeriesName: "Dungeons and Dragons", ParentIndexNumber: &season, IndexNumber: &episode, ContinueAction: "next"}
	if got := continueSubtitle(item); got != "Next · S1 E4" {
		t.Fatal(got)
	}
	if got := itemTitle(item); got != "Dungeons and Dragons - Episode name" {
		t.Fatal(got)
	}
	item.ContinueAction = "resume"
	item.UserData.PlaybackPositionTicks = 7540000000
	if got := continueSubtitle(item); got != "Resume · 12:34 · S1 E4" {
		t.Fatal(got)
	}
	item.ParentIndexNumber = nil
	item.IndexNumber = nil
	if got := continueSubtitle(item); got != "Resume · 12:34" {
		t.Fatal("unknown numbering invented", got)
	}
}

func TestEditionAppearsBeforeDurationAndContinueProgress(t *testing.T) {
	item := media.Item{Type: "Movie", Name: "Film", Edition: "Director's Cut", RunTimeTicks: 72000000000}
	item.UserData.Played = true
	got, _ := subtitle(item)
	if got != "Director's Cut · 120 min - Watched" {
		t.Fatalf("movie subtext = %q", got)
	}
	item.ContinueAction = "resume"
	item.UserData.PlaybackPositionTicks = 900000000
	if got := continueSubtitle(item); got != "Director's Cut · Resume · 1:30" {
		t.Fatalf("continue subtext = %q", got)
	}
}
