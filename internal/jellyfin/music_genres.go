package jellyfin

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"mistervision/internal/media"
)

// MusicGenres returns album genres scoped to the selected music library.
func (c *Client) MusicGenres(ctx context.Context, libraryID string) (media.Page, error) {
	if libraryID == "" {
		return media.Page{}, errors.New("missing Jellyfin music library ID")
	}
	const size = 200
	var items []media.Item
	for start := 0; ; {
		q := url.Values{
			"userId": {c.Session.UserID}, "ParentId": {libraryID},
			"IncludeItemTypes": {"MusicAlbum"}, "Recursive": {"true"},
			"SortBy": {"SortName"}, "SortOrder": {"Ascending"},
			"Fields": {"ItemCounts"}, "EnableImages": {"false"}, "EnableUserData": {"false"},
			"StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(size)},
		}
		var page struct {
			Items []struct {
				ID         string `json:"Id"`
				Name       string
				AlbumCount *int
			}
			TotalRecordCount *int
		}
		if err := c.json(ctx, "GET", "/Genres", q, nil, &page); err != nil {
			return media.Page{}, err
		}
		if page.Items == nil || page.TotalRecordCount != nil && *page.TotalRecordCount < 0 {
			return media.Page{}, errors.New("invalid Jellyfin genre list")
		}
		for _, genre := range page.Items {
			if genre.AlbumCount == nil || *genre.AlbumCount > 0 {
				items = append(items, media.Item{ID: genre.ID, Name: genre.Name, Type: "MusicGenre", IsFolder: true})
			}
		}
		count := len(page.Items)
		start += count
		if count == 0 || (page.TotalRecordCount == nil && count < size) || (page.TotalRecordCount != nil && start >= *page.TotalRecordCount) {
			return media.MusicGenrePage(items), nil
		}
	}
}
