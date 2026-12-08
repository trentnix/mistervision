package plex

import (
	"context"
	"image"
	"image/draw"
	"strconv"
	"strings"

	"mistervision/internal/artwork/bitmap"
	"mistervision/internal/media"
)

type plexSeekPreview struct {
	client *Client
	partID string
}

// OpenSeekPreview uses the part ID from the prepared playback source.
func (c *Client) OpenSeekPreview(_ context.Context, _, sourceID string) (media.SeekPreview, error) {
	index, part, ok := strings.Cut(sourceID, ":")
	if !ok || !validID(index) || !validID(part) {
		return nil, nil
	}
	return plexSeekPreview{client: c, partID: part}, nil
}

func (p plexSeekPreview) Thumbnail(ctx context.Context, ticks int64) (*image.RGBA, error) {
	// Plex can return one JPEG from its index without transferring the BIF file.
	path := "/library/parts/" + p.partID + "/indexes/sd/" + strconv.FormatInt(max(0, ticks)/10000, 10)
	data, err := p.client.request(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	im, err := bitmap.Decode(data, media.SeekPreviewWidth, media.SeekPreviewHeight)
	if err != nil {
		return nil, err
	}
	if rgba, ok := im.(*image.RGBA); ok {
		return rgba, nil
	}
	out := image.NewRGBA(im.Bounds())
	draw.Draw(out, out.Bounds(), im, im.Bounds().Min, draw.Src)
	return out, nil
}
