package plex

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"mistervision/internal/media"
)

const folderIDPrefix = "plex:folder:"

// folderPage translates library IDs and folder IDs into a section-scoped listing.
func (c *Client) folderPage(ctx context.Context, id string, start, limit int) (media.Page, error) {
	section, root := sectionID(id)
	q := url.Values{}
	if !root {
		key, ok := strings.CutPrefix(id, folderIDPrefix)
		var parent string
		section, parent, _ = strings.Cut(key, ":")
		if !ok || !validID(section) || !validID(parent) {
			return media.Page{}, errors.New("invalid Plex folder ID")
		}
		q.Set("parent", parent)
	}
	return c.page(ctx, "/library/sections/"+section+"/folder", q, start, limit)
}

// folderSection identifies the one page route that can return entries without rating keys.
func folderSection(path string) string {
	path, ok := strings.CutPrefix(path, "/library/sections/")
	if !ok {
		return ""
	}
	section, ok := strings.CutSuffix(path, "/folder")
	if !ok || !validID(section) {
		return ""
	}
	return section
}

// plexFolderItem accepts a child reference from the same section. Only the
// numeric parent key crosses into the navigation model.
func plexFolderItem(section string, entry metadata) (media.Item, error) {
	parent, ok := strings.CutPrefix(entry.Key, "/library/sections/"+section+"/folder?parent=")
	if !ok || !validID(parent) {
		return media.Item{}, errors.New("invalid Plex child folder reference")
	}
	return media.Item{ID: folderIDPrefix + section + ":" + parent, Name: entry.Title, Type: "Folder", IsFolder: true}, nil
}
