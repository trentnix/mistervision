package jellyfin

import (
	"context"
	"errors"
	"image"
	"net/url"
	"strconv"

	"mistervision/internal/artwork/bitmap"
	"mistervision/internal/media"
)

// Chapters reads original-video offsets and image indexes from item metadata.
func (c *Client) Chapters(ctx context.Context, id string) ([]media.Chapter, error) {
	if id == "" {
		return nil, errors.New("missing Jellyfin item ID")
	}
	var item struct {
		ID       string
		Chapters []struct {
			Name, ImageTag     string
			StartPositionTicks *int64
		}
	}
	query := url.Values{"userId": {c.Session.UserID}, "Fields": {"Chapters"}, "EnableUserData": {"false"}}
	if err := c.json(ctx, "GET", "/Items/"+url.PathEscape(id), query, nil, &item); err != nil {
		return nil, err
	}
	if item.ID != id {
		return nil, errors.New("invalid Jellyfin chapter metadata")
	}
	var chapters []media.Chapter
	for i, entry := range item.Chapters {
		if entry.StartPositionTicks == nil || *entry.StartPositionTicks < 0 {
			continue
		}
		chapter := media.Chapter{Name: entry.Name, StartTicks: *entry.StartPositionTicks}
		if entry.ImageTag != "" {
			chapter.Thumbnail = strconv.Itoa(i)
		}
		chapters = append(chapters, chapter)
	}
	return chapters, nil
}

// ChapterThumbnail fetches one image by its original chapter index.
func (c *Client) ChapterThumbnail(ctx context.Context, id, reference string) (image.Image, error) {
	index, err := strconv.Atoi(reference)
	if id == "" || err != nil || index < 0 {
		return nil, errors.New("invalid Jellyfin chapter image reference")
	}
	path := "/Items/" + url.PathEscape(id) + "/Images/Chapter/" + strconv.Itoa(index)
	query := url.Values{
		"maxWidth": {strconv.Itoa(media.ChapterThumbnailWidth)}, "maxHeight": {strconv.Itoa(media.ChapterThumbnailHeight)},
		"quality": {"80"}, "format": {"Jpg"},
	}
	data, err := c.request(ctx, "GET", path, query, nil)
	if err != nil {
		return nil, err
	}
	return bitmap.Decode(data, media.ChapterThumbnailWidth, media.ChapterThumbnailHeight)
}
