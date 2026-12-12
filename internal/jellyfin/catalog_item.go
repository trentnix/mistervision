package jellyfin

import (
	"path"
	"regexp"
	"strings"

	"mistervision/internal/media"
)

type catalogItem struct {
	Item
	Path string
}

type catalogPage struct {
	Items            []catalogItem
	TotalRecordCount *int
}

func (p catalogPage) page() Page {
	out := Page{TotalRecordCount: p.TotalRecordCount}
	if p.Items != nil {
		out.Items = make([]Item, len(p.Items))
		for i, entry := range p.Items {
			out.Items[i] = entry.item()
		}
	}
	return out
}

func listMayContainEditions(loc Location) bool {
	switch loc.Kind {
	case "", "items":
		return loc.Collection != "music"
	case media.FolderListing, media.LibraryEpisodes, "episodes", "collection", "playlist":
		return true
	default:
		return false
	}
}

var editionTag = regexp.MustCompile(`(?i)\{edition-([^{}]+)\}`)

// item projects an explicit edition tag from the file or its parent folder.
// Jellyfin's edition-tagged entries can share a title. Keep raw paths in the
// adapter and use only the label that the library owner supplied.
func (i catalogItem) item() Item {
	if i.Path == "" {
		return i.Item
	}
	file := strings.ReplaceAll(i.Path, "\\", "/")
	for _, name := range []string{path.Base(file), path.Base(path.Dir(file))} {
		if match := editionTag.FindStringSubmatch(name); match != nil {
			if tag := strings.TrimSpace(match[1]); tag != "" {
				i.Item.Edition = tag
				break
			}
		}
	}
	return i.Item
}
