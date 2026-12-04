package browser

import (
	"context"
	"errors"
	"image"
	"sync"

	"mistervision/internal/media"
)

// itemImages requests each image independently and waits for all workers.
// emit may run concurrently and must return promptly.
func (l *selectionLoader) itemImages(ctx context.Context, item media.Item, detail bool, emit func(artUpdate)) {
	kinds := []string{"Primary", "Backdrop"}
	if detail {
		kinds = append(kinds, "Logo")
	}
	var wg sync.WaitGroup
	for _, kind := range kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var im image.Image
			var err error
			if detail && item.Type == "Audio" && kind == "Primary" {
				im, err = l.musicCover(ctx, item)
			} else if detail && item.Type == "Audio" && kind == "Backdrop" {
				im, err = l.musicBackdrop(ctx, item)
			} else {
				im, err = l.artwork.Fetch(ctx, item, kind)
			}
			if ctx.Err() == nil {
				emit(artUpdate{kind: kind, image: im, err: err})
			}
		}()
	}
	wg.Wait()
}

// musicCover tries the album or track sleeve before artist portraits. Tagged
// images use the normal artwork cache. Some servers return only an artist ID.
func (l *selectionLoader) musicCover(ctx context.Context, item media.Item) (image.Image, error) {
	var candidates []media.MusicArtRef
	trackTag := item.ImageTags["Primary"]
	candidates = append(candidates, media.MusicArtRef{ID: item.AlbumID, PrimaryTag: item.AlbumPrimaryImageTag})
	if trackTag != "" {
		candidates = append(candidates, media.MusicArtRef{ID: item.ID, PrimaryTag: trackTag})
	}
	candidates = append(candidates, item.AlbumArtists...)
	candidates = append(candidates, item.ArtistItems...)
	return l.musicImage(ctx, candidates, "Primary")
}

// cachedAlbumCover returns only the preferred cover when the metadata names an
// album. A cached track sleeve would otherwise flash before the album resolves.
func (l *selectionLoader) cachedAlbumCover(item media.Item) image.Image {
	if item.AlbumPrimaryImageTag == "" {
		return nil
	}
	return l.artwork.Cached(musicPrimaryItem(media.MusicArtRef{ID: item.AlbumID, PrimaryTag: item.AlbumPrimaryImageTag}), "Primary")
}

func musicPrimaryItem(ref media.MusicArtRef) media.Item {
	return media.Item{ID: ref.ID, ImageTags: map[string]string{"Primary": ref.PrimaryTag}}
}

// musicBackdrop uses the inherited backdrop first. Some servers only publish
// the landscape image on the artist record.
func (l *selectionLoader) musicBackdrop(ctx context.Context, item media.Item) (image.Image, error) {
	im, err := l.artwork.Fetch(ctx, item, "Backdrop")
	if im != nil || errors.Is(err, media.ErrUnauthorized) || ctx.Err() != nil {
		return im, err
	}
	var artists []media.MusicArtRef
	artists = append(artists, item.AlbumArtists...)
	artists = append(artists, item.ArtistItems...)
	im, artistErr := l.musicImage(ctx, artists, "Backdrop")
	if im != nil || artistErr != nil {
		return im, artistErr
	}
	return nil, err
}

func (l *selectionLoader) musicImage(ctx context.Context, candidates []media.MusicArtRef, kind string) (image.Image, error) {
	var lastErr error
	seen := make(map[string]bool)
	for _, ref := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ref.ID == "" || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		candidate := musicPrimaryItem(ref)
		var err error
		if kind == "Backdrop" || ref.PrimaryTag == "" {
			candidate, err = l.client.Details(ctx, ref.ID)
		}
		if err == nil {
			var im image.Image
			im, err = l.artwork.Fetch(ctx, candidate, kind)
			if im != nil {
				return im, nil
			}
		}
		if errors.Is(err, media.ErrUnauthorized) {
			return nil, err
		}
		if err != nil {
			lastErr = err
		}
	}
	return nil, lastErr
}

// coverImages loads a resolved sample with at most three workers. Each completed
// image can render independently. Slots retain sample order. The caller must not
// mutate items until this method returns. emit may run concurrently.
func (l *selectionLoader) coverImages(ctx context.Context, items []media.Item, emit func(artUpdate)) {
	// Workers take the next cover as soon as one completes. No goroutine per
	// library item is needed, and completed covers retain their sample order.
	var wg sync.WaitGroup
	defer wg.Wait()
	jobs := make(chan int, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)
	for worker := 0; worker < min(3, len(items)); worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				im, err := l.artwork.Fetch(ctx, items[i], "Primary")
				if ctx.Err() == nil {
					emit(artUpdate{kind: "cover", image: im, slot: i, total: len(items), err: err})
				}
			}
		}()
	}
}
