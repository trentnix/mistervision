package plex

import (
	"context"
	"errors"
	"strconv"

	"mistervision/internal/media"
)

// MusicInitials indexes the actual row order. Plex's first-character group
// counts can disagree with the boundaries in the sorted list.
func (c *Client) MusicInitials(ctx context.Context, loc media.Location) ([]media.MusicInitial, error) {
	section, ok := sectionID(loc.ParentID)
	if !ok || loc.Collection != "music" || (loc.Kind != "items" && loc.Kind != "library-albums") {
		return nil, errors.New("invalid Plex music index location")
	}
	const limit = 1000
	q := sectionItemsQuery(loc)
	// API 1.0 supports an allowlist of attributes. Older servers can return
	// their full metadata. The decoder only reads the names used for sorting.
	q.Set("X-Plex-Pms-Api-Version", "1.0")
	q.Set("includeFields", "offset,totalSize,ratingKey,title,titleSort")
	q.Set("excludeElements", "Media,Image,UltraBlurColors,Genre,Country,Style,Mood,Guid,Rating")
	q.Set("X-Plex-Container-Size", strconv.Itoa(limit))
	return media.CollectMusicInitials(ctx, func(start int) ([]string, bool, error) {
		q.Set("X-Plex-Container-Start", strconv.Itoa(start))
		type entry struct {
			ID               identifier `json:"ratingKey"`
			Title, TitleSort string
		}
		name := func(item entry) string {
			if item.TitleSort != "" {
				return item.TitleSort
			}
			return item.Title
		}
		var response struct {
			Container *struct {
				Offset              int
				Total               *int `json:"totalSize"`
				Metadata, Directory []entry
			} `json:"MediaContainer"`
		}
		if err := c.json(ctx, "/library/sections/"+section+"/all", q, &response); err != nil {
			return nil, false, err
		}
		page := response.Container
		if page == nil || page.Offset != start || page.Total != nil && *page.Total < 0 {
			return nil, false, errors.New("invalid Plex music index page")
		}
		names := make([]string, 0, len(page.Metadata)+len(page.Directory))
		for _, item := range page.Metadata {
			names = append(names, name(item))
		}
		for _, item := range page.Directory {
			if item.ID != "" {
				names = append(names, name(item))
			}
		}
		more := len(names) >= limit
		if page.Total != nil {
			more = start+len(names) < *page.Total
		}
		return names, more, nil
	})
}
