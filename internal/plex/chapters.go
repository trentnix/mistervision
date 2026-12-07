package plex

import (
	"context"
	"errors"
	"image"
	"math"
	"net/url"
	"strings"

	"mistervision/internal/media"
)

// Chapters reads Plex's chapter markers and converts milliseconds to ticks.
func (c *Client) Chapters(ctx context.Context, id string) ([]media.Chapter, error) {
	if !validID(id) {
		return nil, errors.New("invalid Plex item ID")
	}
	var response struct {
		Container *struct {
			Metadata []struct {
				ID       identifier `json:"ratingKey"`
				Chapters []struct {
					Name  string `json:"tag"`
					Thumb string `json:"thumb"`
					Start *int64 `json:"startTimeOffset"`
				} `json:"Chapter"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.json(ctx, "/library/metadata/"+id, url.Values{"includeChapters": {"1"}}, &response); err != nil {
		return nil, err
	}
	if response.Container == nil || len(response.Container.Metadata) != 1 || string(response.Container.Metadata[0].ID) != id {
		return nil, errors.New("invalid Plex chapter metadata")
	}
	var chapters []media.Chapter
	for _, entry := range response.Container.Metadata[0].Chapters {
		if entry.Start == nil || *entry.Start < 0 || *entry.Start > math.MaxInt64/10000 {
			continue
		}
		chapter := media.Chapter{Name: entry.Name, StartTicks: *entry.Start * 10000}
		if validChapterImage(entry.Thumb) {
			chapter.Thumbnail = entry.Thumb
		}
		chapters = append(chapters, chapter)
	}
	return chapters, nil
}

// ChapterThumbnail retrieves a bounded chapter image from the configured server.
func (c *Client) ChapterThumbnail(ctx context.Context, _ string, reference string) (image.Image, error) {
	if !validChapterImage(reference) {
		return nil, errors.New("invalid Plex chapter image reference")
	}
	return c.image(ctx, reference, media.ChapterThumbnailWidth, media.ChapterThumbnailHeight)
}

func validChapterImage(reference string) bool {
	mediaPath, ok := strings.CutPrefix(reference, "/library/media/")
	if !ok {
		return false
	}
	id, index, ok := strings.Cut(mediaPath, "/chapterImages/")
	return ok && validID(id) && validID(index)
}
