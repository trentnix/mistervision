package browser

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mistervision/internal/artwork"
	"mistervision/internal/jellyfin"
	"mistervision/internal/media"
)

func TestArtworkLoaderOnlyFetchesImagesAndSharesRequestLimit(t *testing.T) {
	png := artPNG(t)
	var active, peak, calls atomic.Int32
	started := make(chan struct{}, 6)
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/Images/") {
			t.Errorf("image loader requested metadata: %s", r.URL.Path)
			http.Error(w, "unexpected metadata request", 500)
			return
		}
		calls.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		started <- struct{}{}
		<-release
		w.Write(png)
	}))
	defer server.Close()
	defer once.Do(func() { close(release) })
	loader := newSelectionLoader(jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{}), 640, 240, selectionCaches{})
	var wg sync.WaitGroup
	var completed atomic.Int32
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item := media.Item{ID: id, ImageTags: map[string]string{"Primary": "p", "Logo": "l"}, BackdropImageTags: []string{"b"}}
			loader.itemImages(context.Background(), item, true, func(update artUpdate) {
				if update.err != nil {
					t.Error(update.err)
					return
				}
				if _, ok := update.image.(*image.RGBA); !ok {
					t.Errorf("image not normalized to RGBA: %T", update.image)
				}
				completed.Add(1)
			})
		}()
	}
	for range 3 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("three image requests did not start")
		}
	}
	select {
	case <-started:
		t.Error("overlapping loads exceeded the shared three-request limit")
	case <-time.After(40 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	wg.Wait()
	if calls.Load() != 6 || completed.Load() != 6 || peak.Load() > 3 {
		t.Fatalf("calls=%d completed=%d concurrency=%d", calls.Load(), completed.Load(), peak.Load())
	}
}

func TestPlaybackCoverFallbackOrder(t *testing.T) {
	for _, tc := range []struct {
		name                string
		albumTag, artistTag string
		available           string
		want                []string
	}{
		{"album first", "a", "", "album", []string{"/Items/album/Images/Primary"}},
		{"artist by id", "", "", "artist", []string{"/Items/album", "/Items/artist", "/Items/artist/Images/Primary"}},
		{"tagged artist after broken album", "a", "p", "artist", []string{"/Items/album/Images/Primary", "/Items/artist/Images/Primary"}},
		{"artist backdrop", "", "", "landscape", []string{"/Items/artist", "/Items/artist/Images/Backdrop/0"}},
		{"missing art", "", "", "", []string{"/Items/album", "/Items/artist"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			data := artPNG(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path)
				parts := strings.Split(r.URL.Path, "/")
				id := parts[2]
				if len(parts) == 3 {
					item := media.Item{ID: id}
					if id == tc.available {
						item.ImageTags = map[string]string{"Primary": "p"}
					}
					if id == "artist" && tc.available == "landscape" {
						item.BackdropImageTags = []string{"b"}
					}
					json.NewEncoder(w).Encode(item)
				} else if id == tc.available || tc.available == "landscape" && r.URL.Path == "/Items/artist/Images/Backdrop/0" {
					w.Write(data)
				} else {
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client := jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{})
			loader := newSelectionLoader(client, 640, 240, selectionCaches{})
			artist := media.MusicArtRef{ID: "artist", PrimaryTag: tc.artistTag}
			track := media.Item{ID: "track", Type: "Audio", AlbumID: "album", AlbumPrimaryImageTag: tc.albumTag, AlbumArtists: []media.MusicArtRef{artist}, ArtistItems: []media.MusicArtRef{artist}}
			var im image.Image
			var err error
			if tc.available == "landscape" {
				im, err = loader.musicBackdrop(context.Background(), track)
			} else {
				im, err = loader.musicCover(context.Background(), track)
			}
			if err != nil || (im != nil) != (tc.available != "") || !slices.Equal(requests, tc.want) {
				t.Fatalf("got image=%t, err=%v, requests=%v", im != nil, err, requests)
			}
		})
	}
}

func TestMusicSelectionUsesCachedAlbumCoverBeforeTrackSleeve(t *testing.T) {
	s := listeningInLibrary(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.ctx = ctx
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()
	s.client = jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{})
	s.selection.loader = newSelectionLoader(s.client, 640, 240, selectionCaches{})
	track := s.model.Current().Detail
	track.AlbumID = "album"
	track.AlbumPrimaryImageTag = "album-tag"
	track.ImageTags = map[string]string{"Primary": "track-tag"}
	sleeve := image.NewRGBA(image.Rect(0, 0, 2, 1))
	cover := image.NewRGBA(image.Rect(0, 0, 1, 2))
	s.selection.loader.artwork.Restore(ctx, []artwork.Cover{{ID: track.ID, Tag: "track-tag", Image: sleeve}})
	s.loadSelection()
	if s.selection.current.artwork.Primary != nil || !s.selection.coverPending {
		t.Fatal("cached track sleeve was shown before resolving the album cover")
	}
	s.selection.loader.artwork.Restore(ctx, []artwork.Cover{{ID: track.AlbumID, Tag: "album-tag", Image: cover}})
	s.selection.key = ""
	s.loadSelection()
	if s.selection.current.artwork.Primary != cover || s.selection.coverPending {
		t.Fatal("cached album cover was not shown immediately")
	}
}
