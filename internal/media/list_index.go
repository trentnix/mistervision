package media

import (
	"context"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ListIndexer optionally fetches only the metadata needed for letter jumps.
// It uses the same filters and row order as Catalog.List.
type ListIndexer interface {
	IndexList(context.Context, Location) (ListIndex, error)
}

// ListInitial points to the first row for a letter in a catalog list.
type ListInitial struct {
	Letter string
	Row    int
}

// ListIndex maps each row to its initial and records each initial's first row.
type ListIndex struct {
	Initials []ListInitial
	choices  []int
}

// Rows returns how many list rows were indexed.
func (i ListIndex) Rows() int { return len(i.choices) }

// Choice returns the index in Initials corresponding to row, or -1 if absent.
func (i ListIndex) Choice(row int) int {
	if row < 0 || row >= len(i.choices) {
		return -1
	}
	return i.choices[row]
}

// CollectListIndex reads names in batches and keeps each row's initial.
// Numerical and symbolic prefixes share '#'.
func CollectListIndex(ctx context.Context, page func(start int) (names []string, more bool, err error)) (ListIndex, error) {
	var index ListIndex
	choices := make(map[rune]int)
	for start := 0; ; {
		if err := ctx.Err(); err != nil {
			return ListIndex{}, err
		}
		names, more, err := page(start)
		if err != nil {
			return ListIndex{}, err
		}
		for i, name := range names {
			letter, _ := utf8.DecodeRuneInString(norm.NFD.String(name))
			if unicode.IsLetter(letter) {
				letter = unicode.ToUpper(letter)
			} else {
				letter = '#'
			}
			choice, seen := choices[letter]
			if !seen {
				choice = len(index.Initials)
				choices[letter] = choice
				index.Initials = append(index.Initials, ListInitial{Letter: string(letter), Row: start + i})
			}
			index.choices = append(index.choices, choice)
		}
		if !more || len(names) == 0 {
			return index, nil
		}
		start += len(names)
	}
}

// IndexCatalogList builds a letter index with the normal paging path when the
// server does not provide a smaller metadata query for this location.
func IndexCatalogList(ctx context.Context, catalog Catalog, loc Location) (ListIndex, error) {
	return CollectListIndex(ctx, func(start int) ([]string, bool, error) {
		page, err := catalog.List(ctx, loc, start, BrowsePageSize)
		if err != nil {
			return nil, false, err
		}
		more := len(page.Items) == BrowsePageSize
		if page.TotalRecordCount != nil {
			more = start+len(page.Items) < *page.TotalRecordCount
		}
		return ListNames(page.Items), more, nil
	})
}

// ListNames copies the names needed for indexing without retaining other metadata.
func ListNames(items []Item) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.BrowseName()
	}
	return names
}
