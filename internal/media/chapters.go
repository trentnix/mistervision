package media

import (
	"context"
	"image"
)

const (
	// ChapterThumbnailWidth and ChapterThumbnailHeight bound decoded artwork.
	ChapterThumbnailWidth  = 256
	ChapterThumbnailHeight = 192
)

// Chapter identifies a seek point in the original video timeline. Thumbnail
// is an opaque provider reference. An empty reference means no image is known.
type Chapter struct {
	Name       string
	StartTicks int64
	Thumbnail  string
}

// ChapterSource optionally supplies chapters and their server-generated images.
// Callers pass thumbnail references back to the source that supplied them.
type ChapterSource interface {
	Chapters(ctx context.Context, itemID string) ([]Chapter, error)
	ChapterThumbnail(ctx context.Context, itemID, reference string) (image.Image, error)
}
