package jellyfin

import (
	"context"
	"errors"

	"mistervision/internal/media"
)

// MusicInitials fetches only the fields needed to index the artist or album list.
func (c *Client) MusicInitials(ctx context.Context, loc media.Location) ([]media.MusicInitial, error) {
	if loc.Collection != "music" || loc.ParentID == "" || (loc.Kind != "items" && loc.Kind != "library-albums") {
		return nil, errors.New("invalid Jellyfin music index location")
	}
	if loc.Kind == "items" && loc.GenreID != "" {
		index, err := c.genreArtistIndex(ctx, loc)
		if err != nil {
			return nil, err
		}
		return media.CollectMusicInitials(ctx, func(int) ([]string, bool, error) {
			names := make([]string, len(index.items))
			for i, item := range index.items {
				names[i] = item.Name
			}
			return names, false, nil
		})
	}
	const limit = 1000
	return media.CollectMusicInitials(ctx, func(start int) ([]string, bool, error) {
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
			return nil, false, errors.New("invalid Jellyfin music index page")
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
