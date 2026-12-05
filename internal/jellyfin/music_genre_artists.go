package jellyfin

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"mistervision/internal/media"
)

// genreArtistIndex keeps the latest scoped list of album artists so paging and
// letter jumps can reuse the same ordering. Published rows are immutable.
type genreArtistIndex struct {
	location Location
	identity media.Identity
	expires  time.Time
	items    []Item
}

// genreArtistIndex reads the credits of the albums matched by Jellyfin's genre
// query. Jellyfin's artist query can omit those credits if the artists' own
// genres differ from their albums' genres.
func (c *Client) genreArtistIndex(ctx context.Context, loc Location) (*genreArtistIndex, error) {
	identity := c.Identity()
	if index := c.genreArtists.Load(); index != nil &&
		index.location == loc && index.identity == identity && time.Now().Before(index.expires) {
		return index, nil
	}
	const pageSize = 500
	byID := make(map[string]Item)
	for start := 0; ; {
		albumLoc := loc
		albumLoc.Kind = "library-albums"
		q := libraryItemsQuery(c.Session.UserID, albumLoc, start, pageSize)
		q.Set("Fields", "AlbumArtists")
		q.Set("EnableImages", "false")
		q.Set("EnableUserData", "false")
		var page struct {
			Items []struct {
				AlbumArtists []struct{ ID, Name string }
			}
			TotalRecordCount *int
		}
		if err := c.json(ctx, "GET", "/Items", q, nil, &page); err != nil {
			return nil, err
		}
		if page.Items == nil || page.TotalRecordCount != nil && *page.TotalRecordCount < 0 {
			return nil, errors.New("invalid Jellyfin album credits page")
		}
		for _, album := range page.Items {
			seen := make(map[string]bool, len(album.AlbumArtists))
			for _, credit := range album.AlbumArtists {
				if credit.ID == "" || credit.Name == "" || seen[credit.ID] {
					continue
				}
				seen[credit.ID] = true
				artist := byID[credit.ID]
				artist.ID, artist.Name, artist.Type, artist.IsFolder = credit.ID, credit.Name, "MusicArtist", true
				artist.ChildCount++
				byID[credit.ID] = artist
			}
		}
		count := len(page.Items)
		start += count
		if count == 0 || page.TotalRecordCount != nil && start >= *page.TotalRecordCount ||
			page.TotalRecordCount == nil && count < pageSize {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	index := &genreArtistIndex{location: loc, identity: identity, expires: time.Now().Add(time.Minute), items: make([]Item, 0, len(byID))}
	for _, artist := range byID {
		index.items = append(index.items, artist)
	}
	slices.SortFunc(index.items, func(a, b Item) int {
		if cmp := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	c.genreArtists.Store(index)
	return index, nil
}

// genreArtistPage adds the artwork references for the visible artist page in
// one lookup. The filtered album count comes from the index.
func (c *Client) genreArtistPage(ctx context.Context, loc Location, start, limit int) (Page, error) {
	index, err := c.genreArtistIndex(ctx, loc)
	if err != nil {
		return Page{}, err
	}
	total := len(index.items)
	start = min(max(0, start), total)
	page := Page{Items: slices.Clone(index.items[start : start+min(max(0, limit), total-start)]), TotalRecordCount: &total}
	if len(page.Items) == 0 {
		return page, nil
	}
	ids := make([]string, len(page.Items))
	for i, artist := range page.Items {
		ids[i] = artist.ID
	}
	q := itemsQuery(c.Session.UserID, "", "music", 0, len(ids))
	q.Del("ParentId")
	q.Set("Ids", strings.Join(ids, ","))
	q.Set("IncludeItemTypes", "MusicArtist")
	var details Page
	if err := c.json(ctx, "GET", "/Items", q, nil, &details); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			return Page{}, canceled
		}
		// The album credits already provide a usable, correctly ordered list.
		if errors.Is(err, media.ErrNotFound) || errors.Is(err, media.ErrUnavailable) || errors.Is(err, media.ErrServerFailure) {
			return page, nil
		}
		return Page{}, err
	}
	byID := make(map[string]Item, len(details.Items))
	for _, artist := range details.Items {
		byID[artist.ID] = artist
	}
	for i, artist := range page.Items {
		if detail, ok := byID[artist.ID]; ok && detail.Type == "MusicArtist" {
			detail.ChildCount = artist.ChildCount
			page.Items[i] = detail
		}
	}
	return page, nil
}
