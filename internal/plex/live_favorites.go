package plex

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

type tunerFavorite struct{ source, channel string }

type channelFavoriteRanks map[tunerFavorite]int

func (r channelFavoriteRanks) compare(a, b tunerFavorite) int {
	left, right := r[a], r[b]
	if left == 0 || right == 0 {
		return cmp.Compare(right, left) // Unranked channels follow favorites.
	}
	return cmp.Compare(left, right)
}

// A failed refresh on this authenticated client preserves the last known order.
type channelFavoriteCache struct {
	sync.Mutex
	ranks       channelFavoriteRanks
	lastSuccess time.Time
}

func (c *Client) favoriteChannels(ctx context.Context) channelFavoriteRanks {
	if c.Session.ServerID == "" || c.Session.Token == "" || c.accountHTTP == nil {
		return nil
	}
	started := time.Now()
	requestCtx, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	ranks, ok := c.fetchFavoriteChannels(requestCtx)

	cache := &c.channelFavorites
	cache.Lock()
	defer cache.Unlock()
	if ok && requestCtx.Err() == nil && !started.Before(cache.lastSuccess) {
		cache.ranks, cache.lastSuccess = ranks, started
	}
	return cache.ranks
}

func (c *Client) fetchFavoriteChannels(ctx context.Context) (channelFavoriteRanks, bool) {
	const endpoint = "https://epg.provider.plex.tv/settings/favoriteChannels"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false
	}
	c.headers(req, c.Session.Token)
	req.Header.Set("X-Plex-Provider-Version", "5.1")
	res, err := c.accountHTTP.Do(req)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	var response struct {
		Container *struct {
			Favorites []struct {
				Source  string
				ID, Key identifier
			} `json:"FavoriteChannel"`
		} `json:"MediaContainer"`
	}
	const limit = 256 << 10
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, &response) != nil || response.Container == nil {
		return nil, false
	}
	ranks := make(channelFavoriteRanks, len(response.Container.Favorites))
	for i, favorite := range response.Container.Favorites {
		id := favorite.ID
		if id == "" {
			id = favorite.Key
		}
		if id == "" || favorite.Source == "" {
			continue
		}
		key := tunerFavorite{favorite.Source, string(id)}
		if ranks[key] == 0 {
			ranks[key] = i + 1
		}
	}
	return ranks, true
}
