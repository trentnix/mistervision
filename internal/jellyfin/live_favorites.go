package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"mistervision/internal/media"
)

var _ media.LiveChannelFavorites = (*Client)(nil)

// RefreshLiveChannels reads the reordered lineup in bounded pages after a
// favorite changes. The browser uses ordinary paging when opening Live TV.
func (c *Client) RefreshLiveChannels(ctx context.Context) ([]media.Item, error) {
	var channels []media.Item
	seen := make(map[string]bool)
	total := -1
	for {
		page, err := c.List(ctx, Location{Kind: "livetv"}, len(channels), media.BrowsePageSize)
		if err != nil {
			return nil, err
		}
		if page.TotalRecordCount != nil {
			if total >= 0 && total != *page.TotalRecordCount {
				return nil, errors.New("Jellyfin channel lineup changed during refresh")
			}
			total = *page.TotalRecordCount
		}
		for _, channel := range page.Items {
			if seen[channel.ID] {
				return nil, errors.New("Jellyfin channel lineup changed during refresh")
			}
			seen[channel.ID] = true
		}
		channels = append(channels, page.Items...)
		if total < 0 && len(page.Items) < media.BrowsePageSize || len(channels) == total {
			return channels, nil
		}
		if len(page.Items) == 0 || total >= 0 && len(channels) > total {
			return nil, errors.New("incomplete Jellyfin channel lineup")
		}
	}
}

// SetChannelFavorite uses Jellyfin's user-scoped favorite actions.
func (c *Client) SetChannelFavorite(ctx context.Context, id string, favorite bool) error {
	if id == "" {
		return errors.New("missing Jellyfin channel ID")
	}
	method := http.MethodDelete
	if favorite {
		method = http.MethodPost
	}
	_, err := c.request(ctx, method, "/UserFavoriteItems/"+url.PathEscape(id), url.Values{"userId": {c.Session.UserID}}, nil)
	return err
}
