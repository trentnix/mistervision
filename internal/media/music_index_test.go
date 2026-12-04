package media

import (
	"context"
	"slices"
	"testing"
)

func TestCollectMusicInitialsRetainsSortedRowOffsets(t *testing.T) {
	got, err := CollectMusicInitials(t.Context(), func(start int) ([]string, bool, error) {
		switch start {
		case 0:
			return []string{"5:55", "À la carte", "Antes"}, true, nil
		case 3:
			return []string{"Björk", "Divenire", "Δέλτα"}, true, nil
		case 6:
			return []string{"δ"}, false, nil
		}
		t.Fatalf("requested unexpected offset %d", start)
		return nil, false, nil
	})
	want := []MusicInitial{{"#", 0}, {"A", 1}, {"B", 3}, {"D", 4}, {"Δ", 5}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func TestCollectMusicInitialsRejectsCanceledRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := CollectMusicInitials(ctx, func(int) ([]string, bool, error) {
		t.Fatal("request started after cancellation")
		return nil, false, nil
	})
	if err != context.Canceled {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}
