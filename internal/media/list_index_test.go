package media

import (
	"context"
	"slices"
	"testing"
)

func TestCollectListIndexRetainsFirstRowAndEachRowChoice(t *testing.T) {
	got, err := CollectListIndex(t.Context(), func(start int) ([]string, bool, error) {
		switch start {
		case 0:
			return []string{"5:55", "À la carte", "Antes"}, true, nil
		case 3:
			return []string{"Björk", "Divenire", "Δέλτα"}, true, nil
		case 6:
			return []string{"δ", "Au Revoir"}, false, nil
		}
		t.Fatalf("requested unexpected offset %d", start)
		return nil, false, nil
	})
	want := []ListInitial{{"#", 0}, {"A", 1}, {"B", 3}, {"D", 4}, {"Δ", 5}}
	if err != nil || !slices.Equal(got.Initials, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
	wantChoices := []int{0, 1, 1, 2, 3, 4, 4, 1}
	for row, want := range wantChoices {
		if choice := got.Choice(row); choice != want {
			t.Fatalf("row %d has choice %d, want %d", row, choice, want)
		}
	}
	if got.Rows() != len(wantChoices) || got.Choice(-1) != -1 || got.Choice(got.Rows()) != -1 {
		t.Fatal("list index bounds do not match the indexed rows")
	}
}

func TestCollectListIndexRejectsCanceledRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := CollectListIndex(ctx, func(int) ([]string, bool, error) {
		t.Fatal("request started after cancellation")
		return nil, false, nil
	})
	if err != context.Canceled {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}
