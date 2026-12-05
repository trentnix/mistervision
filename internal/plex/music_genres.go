package plex

import (
	"context"
	"errors"
	"net/url"

	"mistervision/internal/media"
)

// MusicGenres reads the filter choices for albums in one Plex music section.
func (c *Client) MusicGenres(ctx context.Context, libraryID string) (media.Page, error) {
	section, ok := sectionID(libraryID)
	if !ok {
		return media.Page{}, errors.New("invalid Plex music library ID")
	}
	var response struct {
		Container *struct {
			Directory []struct {
				Key   identifier
				Title string
				Size  *int
			}
		} `json:"MediaContainer"`
	}
	if err := c.json(ctx, "/library/sections/"+section+"/genre", url.Values{"type": {"9"}}, &response); err != nil {
		return media.Page{}, err
	}
	if response.Container == nil {
		return media.Page{}, errors.New("missing Plex genre container")
	}
	items := make([]media.Item, 0, len(response.Container.Directory))
	for _, genre := range response.Container.Directory {
		if id := string(genre.Key); validID(id) && (genre.Size == nil || *genre.Size > 0) {
			items = append(items, media.Item{ID: id, Name: genre.Title, Type: "MusicGenre", IsFolder: true})
		}
	}
	return media.MusicGenrePage(items), nil
}
