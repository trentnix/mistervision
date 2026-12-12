package jellyfin

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"

	"mistervision/internal/media"
)

// itemsQuery preserves collection-specific field costs and folder hierarchy.
func itemsQuery(user, parent, collection string, start, limit int) url.Values {
	q := url.Values{"userId": {user}, "ParentId": {parent}, "SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "Fields": {"ProductionYear,RunTimeTicks,ChildCount,RecursiveItemCount"}, "EnableUserData": {"true"}, "ImageTypeLimit": {"1"}, "EnableImageTypes": {"Primary,Backdrop"}, "StartIndex": {strconv.Itoa(max(0, start))}, "Limit": {strconv.Itoa(limit)}}
	switch collection {
	case "movies", "musicvideos":
		q.Set("Recursive", "true")
		kind := "Movie"
		if collection == "musicvideos" {
			kind = "MusicVideo"
		}
		q.Set("IncludeItemTypes", kind)
		q.Set("Fields", "ProductionYear,RunTimeTicks")
	case "music":
		q.Set("Fields", "ProductionYear,RunTimeTicks,ChildCount")
	case "homevideos", "mixed":
		q.Set("Fields", "ProductionYear,RunTimeTicks")
		// Mixed-library movies need the same watched/resume data as movie libraries.
		if collection == "homevideos" {
			// Jellyfin otherwise expands the typed query at the library root.
			q.Set("Recursive", "false")
			q.Set("EnableUserData", "false")
			q.Set("IncludeItemTypes", "Folder,PhotoAlbum,Video,Photo")
		}
		// Mixed libraries use their actual children without a type whitelist.
		// Including MusicArtist can pull unrelated artist entries into the
		// result on Jellyfin, despite ParentId. Explicit Folder filtering can
		// also expose the library's backing folder as an extra row.
	}
	return q
}

func libraryItemsQuery(user string, loc Location, start, limit int) url.Values {
	q := itemsQuery(user, loc.ParentID, loc.Collection, start, limit)
	switch loc.Kind {
	case media.FolderListing:
		q = itemsQuery(user, loc.ParentID, "", start, limit)
		q.Set("Recursive", "false")
	case media.LibraryEpisodes:
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "Episode")
	case media.LibraryTracks:
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "Audio")
	case "library-albums":
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "MusicAlbum")
		if loc.GenreID != "" {
			q.Set("GenreIds", loc.GenreID)
		}
		if loc.AlbumArtistID != "" {
			q.Set("AlbumArtistIds", loc.AlbumArtistID)
		}
	}
	return q
}

// List fetches and validates a page using the C client's endpoint-specific
// queries. It normalizes channel, season, and episode types. Views and seasons
// are returned as complete lists with totals derived from their item counts.
func (c *Client) List(ctx context.Context, loc Location, start, limit int) (Page, error) {
	if loc.Kind == "items" && loc.Collection == "music" && loc.GenreID != "" {
		return c.genreArtistPage(ctx, loc, start, limit)
	}
	path := "/Items"
	q := libraryItemsQuery(c.Session.UserID, loc, start, limit)
	switch loc.Kind {
	case "album-tracks":
		q.Set("IncludeItemTypes", "Audio")
		q.Set("SortBy", "ParentIndexNumber,IndexNumber,SortName")
	case "views":
		path = "/UserViews"
		q = url.Values{"userId": {c.Session.UserID}}
	case "collections", "playlists":
		q = itemsQuery(c.Session.UserID, "", "", start, limit)
		q.Del("ParentId")
		q.Set("Recursive", "true")
		kind := "BoxSet"
		if loc.Kind == "playlists" {
			kind = "Playlist"
		}
		q.Set("IncludeItemTypes", kind)
	case "collection", "playlist":
		q = itemsQuery(c.Session.UserID, loc.ParentID, "", start, limit)
		q.Del("SortBy")
		q.Del("SortOrder")
		if loc.Kind == "playlist" {
			path = "/Playlists/" + url.PathEscape(loc.ParentID) + "/Items"
			q.Del("ParentId")
		}
	case "seasons", "episodes":
		path = "/Shows/" + url.PathEscape(loc.SeriesID) + "/Seasons"
		q = url.Values{"userId": {c.Session.UserID}, "Fields": {"ChildCount"}, "ImageTypeLimit": {"1"}, "EnableImageTypes": {"Primary,Backdrop"}, "StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(limit)}}
		if loc.Kind == "episodes" {
			path = "/Shows/" + url.PathEscape(loc.SeriesID) + "/Episodes"
			q.Set("seasonId", loc.ParentID)
			q.Set("Fields", "RunTimeTicks")
			q.Set("EnableUserData", "true")
		} else {
			q = url.Values{"userId": {c.Session.UserID}, "Fields": {"ChildCount"}}
		}
	case "livetv":
		path = "/LiveTv/Channels"
		q = url.Values{"userId": {c.Session.UserID}, "StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(limit)}, "AddCurrentProgram": {"true"}, "EnableImages": {"true"}, "ImageTypeLimit": {"1"}, "EnableImageTypes": {"Primary"}}
		q.Set("EnableFavoriteSorting", "true")
		q.Set("EnableUserData", "true")
	}
	if listMayContainEditions(loc) {
		q.Set("Fields", q.Get("Fields")+",Path")
	}
	var response catalogPage
	if err := c.json(ctx, "GET", path, q, nil, &response); err != nil {
		return Page{}, err
	}
	p := response.page()
	if p.Items == nil || (p.TotalRecordCount != nil && *p.TotalRecordCount < 0) {
		return Page{}, errors.New("invalid Jellyfin item list")
	}
	for i := range p.Items {
		if p.Items[i].ID == "" {
			return Page{}, errors.New("Jellyfin item is missing its ID")
		}
		switch loc.Kind {
		case "livetv":
			p.Items[i].Type = "TvChannel"
		case "seasons":
			p.Items[i].Type = "Season"
		case "episodes":
			p.Items[i].Type = "Episode"
		}
		if loc.Kind == "views" && p.Items[i].CollectionType == "" {
			p.Items[i].CollectionType = "mixed"
		}
	}
	if loc.Kind == "views" || loc.Kind == "seasons" {
		total := len(p.Items)
		p.TotalRecordCount = &total
	}
	return p, nil
}

// Details fetches metadata, playback position, and image tags for one item.
// It rejects a response whose item ID does not match the requested ID.
func (c *Client) Details(ctx context.Context, id string) (Item, error) {
	return c.details(ctx, id, "")
}

func (c *Client) details(ctx context.Context, id, extraFields string) (Item, error) {
	var result catalogItem
	err := c.json(ctx, "GET", "/Items/"+url.PathEscape(id), url.Values{"userId": {c.Session.UserID}, "Fields": {"Overview,ProductionYear,RunTimeTicks,People,MediaStreams,CommunityRating,Path" + extraFields}, "EnableUserData": {"true"}, "EnableImageTypes": {"Primary,Logo,Backdrop"}}, nil, &result)
	if err == nil && result.ID != id {
		err = errors.New("invalid item details")
	}
	return result.item(), err
}

// collectionItemType selects types for library counts and mosaic sampling.
func collectionItemType(collection string) string {
	return map[string]string{"movies": "Movie", "tvshows": "Series", "music": "MusicAlbum", "musicvideos": "MusicVideo", "homevideos": "Video,Photo", "mixed": "Movie,Series,Video,MusicVideo,Audio,Photo"}[collection]
}

// LibraryCount uses jf_count_items' query, independently of the cover sample.
// Live TV uses the channel listing total instead of the general Items endpoint.
func (c *Client) LibraryCount(ctx context.Context, item Item) (*int, error) {
	if item.CollectionType == "livetv" {
		page, err := c.List(ctx, Location{Kind: "livetv"}, 0, 1)
		return page.TotalRecordCount, err
	}
	if loc, ok := organizationLocation(item); ok {
		page, err := c.List(ctx, loc, 0, 1)
		return page.TotalRecordCount, err
	}
	q := url.Values{"userId": {c.Session.UserID}, "ParentId": {item.ID}, "Recursive": {"true"}, "Limit": {"0"}}
	if kind := collectionItemType(item.CollectionType); kind != "" {
		q.Set("IncludeItemTypes", kind)
	}
	var page Page
	if err := c.json(ctx, "GET", "/Items", q, nil, &page); err != nil {
		return nil, err
	}
	if page.TotalRecordCount == nil || *page.TotalRecordCount < 0 {
		return nil, errors.New("library count unavailable")
	}
	return page.TotalRecordCount, nil
}

// Mosaic fetches at most twelve primary-artwork candidates for a library.
// It does not determine the library count. Live TV returns an empty page without
// making a request.
func (c *Client) Mosaic(ctx context.Context, item Item) (Page, error) {
	if item.CollectionType == "livetv" {
		return Page{}, nil
	}
	if loc, ok := organizationLocation(item); ok {
		return c.List(ctx, loc, 0, 12)
	}
	q := url.Values{"userId": {c.Session.UserID}, "ParentId": {item.ID}, "Recursive": {"true"}, "Limit": {"12"}, "SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "Fields": {"ProductionYear,RunTimeTicks"}, "EnableUserData": {"true"}, "ImageTypeLimit": {"1"}, "EnableImageTypes": {"Primary"}}
	if kind := collectionItemType(item.CollectionType); kind != "" {
		q.Set("IncludeItemTypes", kind)
	}
	var page Page
	err := c.json(ctx, "GET", "/Items", q, nil, &page)
	if len(page.Items) > 12 {
		page.Items = page.Items[:12]
	}
	return page, err
}

// Libraries preserves server names and order, then adds accessible collections,
// playlists, and Live TV when UserViews does not already contain those cards.
// Empty or unavailable organizational cards are omitted even when UserViews
// includes them. Optional catalog failures do not hide ordinary libraries.
func (c *Client) Libraries(ctx context.Context) (Page, error) {
	page, err := c.List(ctx, Location{Kind: "views"}, 0, 0)
	if err != nil {
		return page, err
	}
	present := make(map[string]bool)
	views := page.Items
	folders := slices.ContainsFunc(views, func(item Item) bool { return item.CollectionType == "folders" })
	page.Items = make([]Item, 0, len(views)+3)
	for _, item := range views {
		switch item.CollectionType {
		case "tvshows":
			item.LibraryViews = []string{media.LibraryEpisodes}
		case "music":
			item.LibraryViews = []string{media.LibraryTracks}
		}
		// Grouped user views can combine multiple libraries without one folder root.
		if folders && item.Type == "CollectionFolder" &&
			(item.CollectionType == "movies" || item.CollectionType == "tvshows" || item.CollectionType == "music") {
			item.LibraryViews = append(item.LibraryViews, media.FolderListing)
		}
		present[item.CollectionType] = true
		if loc, ok := organizationLocation(item); ok {
			children, err := c.List(ctx, loc, 0, 1)
			if err != nil || len(children.Items) == 0 {
				continue
			}
		}
		page.Items = append(page.Items, item)
	}
	for _, card := range []Item{
		{ID: "mistervision:collections", Name: "Collections", CollectionType: "boxsets", IsFolder: true},
		{ID: "mistervision:playlists", Name: "Playlists", CollectionType: "playlists", IsFolder: true},
		{ID: "mistervision:live-tv", Name: "Live TV", CollectionType: "livetv", IsFolder: true},
	} {
		if present[card.CollectionType] {
			continue
		}
		loc, _ := organizationLocation(card)
		if card.CollectionType == "livetv" {
			loc.Kind = "livetv"
		}
		children, err := c.List(ctx, loc, 0, 1)
		if err == nil && len(children.Items) > 0 {
			page.Items = append(page.Items, card)
		}
	}
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	total := len(page.Items)
	page.TotalRecordCount = &total
	return page, nil
}

// organizationLocation keeps synthetic card IDs out of Jellyfin parent filters.
func organizationLocation(item Item) (Location, bool) {
	switch item.CollectionType {
	case "boxsets":
		return Location{Kind: "collections"}, true
	case "playlists":
		return Location{Kind: "playlists"}, true
	}
	return Location{}, false
}
