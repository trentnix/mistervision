package media

import (
	"context"
	"slices"
	"strings"
)

// MusicGenreCatalog lists the populated album genres of one music library.
// The same provider resolves a genre's albums through Catalog.List.
type MusicGenreCatalog interface {
	MusicGenres(context.Context, string) (Page, error)
}

// MusicGenrePage normalizes an owned slice of genre rows for browsing. Rows
// sharing an ID identify the same filter even if the provider repeats it.
func MusicGenrePage(items []Item) Page {
	seen := make(map[string]bool, len(items))
	items = slices.DeleteFunc(items, func(item Item) bool {
		if item.ID == "" || strings.TrimSpace(item.Name) == "" || seen[item.ID] {
			return true
		}
		seen[item.ID] = true
		return false
	})
	slices.SortStableFunc(items, func(a, b Item) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	total := len(items)
	return Page{Items: items, TotalRecordCount: &total}
}
