package jellyfin

import (
	"context"
	"errors"

	"mistervision/internal/media"
)

// IndexList reads lightweight metadata for ordinary libraries. Other lists
// use their normal endpoints and ordering.
func (c *Client) IndexList(ctx context.Context, loc media.Location) (media.ListIndex, error) {
	switch loc.Kind {
	case "items", "library-albums", media.LibraryEpisodes, media.LibraryTracks, media.FolderListing:
	default:
		return media.IndexCatalogList(ctx, c, loc)
	}
	if loc.Kind == "items" && loc.Collection == "music" && loc.GenreID != "" {
		index, err := c.genreArtistIndex(ctx, loc)
		if err != nil {
			return media.ListIndex{}, err
		}
		return media.CollectListIndex(ctx, func(int) ([]string, bool, error) {
			return media.ListNames(index.items), false, nil
		})
	}
	const limit = 1000
	return media.CollectListIndex(ctx, func(start int) ([]string, bool, error) {
		q := libraryItemsQuery(c.Session.UserID, loc, start, limit)
		q.Set("Fields", "SortName")
		q.Set("EnableImages", "false")
		q.Set("EnableUserData", "false")
		q.Del("ImageTypeLimit")
		q.Del("EnableImageTypes")
		var page struct {
			Items            []struct{ Name, SortName string }
			TotalRecordCount *int
		}
		if err := c.json(ctx, "GET", "/Items", q, nil, &page); err != nil {
			return nil, false, err
		}
		if page.Items == nil || page.TotalRecordCount != nil && *page.TotalRecordCount < 0 {
			return nil, false, errors.New("invalid Jellyfin list index page")
		}
		names := make([]string, len(page.Items))
		for i, item := range page.Items {
			names[i] = item.SortName
			if names[i] == "" {
				names[i] = item.Name
			}
		}
		more := len(names) >= limit
		if page.TotalRecordCount != nil {
			more = start+len(names) < *page.TotalRecordCount
		}
		return names, more, nil
	})
}
