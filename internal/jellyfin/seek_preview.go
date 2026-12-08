package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/url"
	"strconv"
	"strings"

	"mistervision/internal/media"
)

type trickplayGrid struct {
	Width, Height, TileWidth, TileHeight int
	ThumbnailCount, Interval             int64
}

func (g trickplayGrid) valid() bool {
	return g.Width > 0 && g.Width <= 640 && g.Height > 0 && g.Height <= 640 &&
		g.TileWidth > 0 && g.TileWidth <= 16 && g.TileHeight > 0 && g.TileHeight <= 16 &&
		g.Width*g.Height*g.TileWidth*g.TileHeight <= 8<<20 &&
		g.ThumbnailCount > 0 && g.Interval > 0 && g.Interval <= 60000
}

type jellyfinSeekPreview struct {
	client           *Client
	itemID, sourceID string
	grid             trickplayGrid
	sheet            image.Image
	sheetIndex       int64
	missingSheet     *int64
}

// OpenSeekPreview chooses the smallest usable trickplay grid for the active
// media source. A different encode can have a different timeline and index.
func (c *Client) OpenSeekPreview(ctx context.Context, itemID, sourceID string) (media.SeekPreview, error) {
	var item struct {
		ID        string
		Trickplay map[string]map[string]trickplayGrid
	}
	q := url.Values{"userId": {c.Session.UserID}, "Fields": {"Trickplay"}, "EnableImages": {"false"}, "EnableUserData": {"false"}}
	if err := c.json(ctx, "GET", "/Items/"+url.PathEscape(itemID), q, nil, &item); err != nil {
		return nil, err
	}
	if item.ID != itemID {
		return nil, errors.New("invalid Jellyfin trickplay item")
	}
	var selected trickplayGrid
	normalize := func(id string) string { return strings.ToLower(strings.ReplaceAll(id, "-", "")) }
	for id, grids := range item.Trickplay {
		if normalize(id) != normalize(sourceID) {
			continue
		}
		for width, grid := range grids {
			if width == strconv.Itoa(grid.Width) && grid.valid() && (selected.Width == 0 || grid.Width < selected.Width) {
				selected = grid
			}
		}
	}
	if selected.Width == 0 {
		return nil, nil
	}
	return &jellyfinSeekPreview{client: c, itemID: itemID, sourceID: sourceID, grid: selected}, nil
}

func (p *jellyfinSeekPreview) Thumbnail(ctx context.Context, ticks int64) (*image.RGBA, error) {
	g := p.grid
	frame := min(g.ThumbnailCount-1, max(0, ticks)/(g.Interval*10000))
	perSheet := int64(g.TileWidth * g.TileHeight)
	index := frame / perSheet
	if p.sheet == nil || p.sheetIndex != index {
		if p.missingSheet != nil && *p.missingSheet == index {
			return nil, nil
		}
		path := "/Videos/" + url.PathEscape(p.itemID) + "/Trickplay/" + strconv.Itoa(g.Width) + "/" + strconv.FormatInt(index, 10) + ".jpg"
		q := url.Values{"mediaSourceId": {p.sourceID}}
		data, err := p.client.request(ctx, "GET", path, q, nil)
		if errors.Is(err, media.ErrNotFound) {
			// A missing tile does not invalidate the index or other sheets.
			p.missingSheet = &index
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		sheet, err := decodeTrickplaySheet(ctx, data, g)
		if err != nil {
			return nil, err
		}
		p.sheet, p.sheetIndex = sheet, index
	}
	frameInSheet := int(frame % perSheet)
	x, y := frameInSheet%g.TileWidth*g.Width, frameInSheet/g.TileWidth*g.Height
	if !image.Rect(x, y, x+g.Width, y+g.Height).In(p.sheet.Bounds()) {
		return nil, errors.New("Jellyfin trickplay frame outside its sheet")
	}
	w, h := g.Width, g.Height
	if w > media.SeekPreviewWidth {
		w, h = media.SeekPreviewWidth, max(1, h*media.SeekPreviewWidth/w)
	}
	if h > media.SeekPreviewHeight {
		w, h = max(1, w*media.SeekPreviewHeight/h), media.SeekPreviewHeight
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sheet, ycbcr := p.sheet.(*image.YCbCr)
	for row := range h {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for col := range w {
			dx, dy := x+col*g.Width/w, y+row*g.Height/h
			if ycbcr {
				// Extract JPEG pixels without boxing a color per sample.
				sample := sheet.YCbCrAt(dx, dy)
				r, g, b := color.YCbCrToRGB(sample.Y, sample.Cb, sample.Cr)
				out.SetRGBA(col, row, color.RGBA{R: r, G: g, B: b, A: 255})
			} else {
				out.Set(col, row, p.sheet.At(dx, dy))
			}
		}
	}
	return out, nil
}

// decodeTrickplaySheet lets playback stop cancel the JPEG read without retaining a
// decompressed sheet outside the bounded tile cache for the current source.
func decodeTrickplaySheet(ctx context.Context, data []byte, g trickplayGrid) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || info.Width != g.Width*g.TileWidth || info.Height <= 0 || info.Height > g.Height*g.TileHeight || info.Height%g.Height != 0 {
		return nil, errors.New("invalid Jellyfin trickplay sheet")
	}
	return runTrickplayDecode(func() (image.Image, error) {
		return jpeg.Decode(previewJPEGReader{ctx, bytes.NewReader(data)})
	})
}

type previewJPEGReader struct {
	ctx context.Context
	src *bytes.Reader
}

func (r previewJPEGReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}
