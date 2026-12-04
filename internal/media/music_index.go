package media

import (
	"context"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MusicIndexer is an optional catalog capability for jumping within a music
// library. It uses the same filters and row order as Catalog.List.
type MusicIndexer interface {
	MusicInitials(context.Context, Location) ([]MusicInitial, error)
}

// MusicInitial points to the first row for a letter in a sorted music list.
type MusicInitial struct {
	Letter string
	Row    int
}

// CollectMusicInitials reads sorted names in batches and retains their first
// letter offsets in listing order. Numerical and symbolic prefixes share '#'.
func CollectMusicInitials(ctx context.Context, page func(start int) (names []string, more bool, err error)) ([]MusicInitial, error) {
	var initials []MusicInitial
	seen := make(map[rune]bool)
	for start := 0; ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		names, more, err := page(start)
		if err != nil {
			return nil, err
		}
		for i, name := range names {
			letter, _ := utf8.DecodeRuneInString(norm.NFD.String(name))
			if unicode.IsLetter(letter) {
				letter = unicode.ToUpper(letter)
			} else {
				letter = '#'
			}
			if !seen[letter] {
				seen[letter] = true
				initials = append(initials, MusicInitial{Letter: string(letter), Row: start + i})
			}
		}
		if !more || len(names) == 0 {
			return initials, nil
		}
		start += len(names)
	}
}
