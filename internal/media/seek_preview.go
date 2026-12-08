package media

import (
	"context"
	"image"
)

const (
	// SeekPreviewWidth and SeekPreviewHeight bound a decoded seek thumbnail.
	SeekPreviewWidth  = 120
	SeekPreviewHeight = 90
)

// SeekPreviewSource optionally opens server-generated preview images for the
// specific file playing. A nil preview means that file has no usable index.
type SeekPreviewSource interface {
	OpenSeekPreview(ctx context.Context, itemID, sourceID string) (SeekPreview, error)
}

// SeekPreview serves thumbnails near the requested position in playback ticks.
// Its caller serializes requests. Published images are immutable.
type SeekPreview interface {
	Thumbnail(ctx context.Context, ticks int64) (*image.RGBA, error)
}
