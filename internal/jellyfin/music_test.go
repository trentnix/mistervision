package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"

	"mistervision/internal/media"
)

func TestAudioQueueUsesServerOffsetsBeforeFiltering(t *testing.T) {
	for _, knownTotal := range []bool{false, true} {
		t.Run(strconv.FormatBool(knownTotal), func(t *testing.T) {
			var offsets []int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				start, _ := strconv.Atoi(q.Get("StartIndex"))
				offsets = append(offsets, start)
				if r.URL.Path != "/Items" || q.Get("ParentId") != "album" || q.Get("Limit") != "200" || q.Get("SortBy") != "SortName" {
					t.Error("queue changed the listing query")
				}
				var items []Item
				for i := start; i < min(start+200, 203); i++ {
					kind := "Audio"
					if i < 200 && i%2 != 0 {
						kind = "Folder"
					}
					items = append(items, Item{ID: strconv.Itoa(i), Type: kind})
				}
				page := Page{Items: items}
				if knownTotal {
					total := 203
					page.TotalRecordCount = &total
				}
				_ = json.NewEncoder(w).Encode(page)
			}))
			defer server.Close()
			client := NewClient(Config{Server: server.URL}, Session{UserID: "user"})
			items, err := client.AudioQueue(context.Background(), Location{Kind: "items", ParentID: "album", Collection: "music"})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(offsets, []int{0, 200}) || len(items) != 103 || items[99].ID != "198" || items[100].ID != "200" || items[102].ID != "202" {
				t.Fatalf("wrong filtered queue: offsets %v, tracks %d", offsets, len(items))
			}
		})
	}
}

func TestQueuePagesRejectOversizeAndPartialResults(t *testing.T) {
	for _, total := range []int{10000, 10001} {
		t.Run(strconv.Itoa(total), func(t *testing.T) {
			items, err := collectQueuePages(func(start, limit int) (Page, error) {
				return Page{Items: make([]Item, min(limit, total-start)), TotalRecordCount: &total}, nil
			})
			if total == 10000 {
				if err != nil || len(items) != total {
					t.Fatal("rejected queue at limit", err)
				}
			} else if err == nil || items != nil {
				t.Fatal("accepted oversized or partial queue")
			}
		})
	}
	sentinel := errors.New("second page failed")
	items, err := collectQueuePages(func(start, limit int) (Page, error) {
		if start > 0 {
			return Page{}, sentinel
		}
		return Page{Items: make([]Item, limit)}, nil
	})
	if !errors.Is(err, sentinel) || items != nil {
		t.Fatal("returned partial queue after failure")
	}
}

func TestMusicAlbumIndexAndDiscOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("ParentId") {
		case "library":
			if q.Get("IncludeItemTypes") != "MusicAlbum" || q.Get("Recursive") != "true" || q.Get("StartIndex") != "64" {
				t.Error(q)
			}
		case "album":
			if q.Get("IncludeItemTypes") != "Audio" || q.Get("SortBy") != "ParentIndexNumber,IndexNumber,SortName" {
				t.Error(q)
			}
		default:
			t.Error("unscoped music query", q)
		}
		json.NewEncoder(w).Encode(Page{Items: []Item{}})
	}))
	defer server.Close()
	c := NewClient(Config{Server: server.URL}, Session{UserID: "user"})
	for _, loc := range []Location{{Kind: "library-albums", ParentID: "library", Collection: "music"}, {Kind: "album-tracks", ParentID: "album", Collection: "music"}} {
		if _, err := c.List(t.Context(), loc, 64, 64); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMusicGenresAndFilteredAlbumPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("ParentId") != "library" || q.Get("userId") != "listener" || q.Get("IncludeItemTypes") != "MusicAlbum" || q.Get("Recursive") != "true" {
			t.Errorf("unscoped album genre request %s", r.URL)
		}
		switch r.URL.Path {
		case "/Genres":
			switch q.Get("StartIndex") {
			case "0":
				w.Write([]byte(`{"Items":[{"Id":"j","Name":"Jazz","AlbumCount":2},{"Id":"n","Name":"Empty","AlbumCount":0}],"TotalRecordCount":3}`))
			case "2":
				w.Write([]byte(`{"Items":[{"Id":"a","Name":"Ambient","AlbumCount":4}],"TotalRecordCount":3}`))
			default:
				t.Error("genre pagination lost the server offset")
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/Items":
			if q.Get("GenreIds") != "a" || q.Get("AlbumArtistIds") != "artist" || q.Get("StartIndex") != "64" || q.Get("Limit") != "64" {
				t.Errorf("filtered album page lost its genre or offset: %s", r.URL)
			}
			w.Write([]byte(`{"Items":[{"Id":"album","Name":"Album","Type":"MusicAlbum"}],"TotalRecordCount":65}`))
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	c := NewClient(Config{Server: server.URL}, Session{UserID: "listener"})
	genres, err := c.MusicGenres(t.Context(), "library")
	if err != nil || len(genres.Items) != 2 || genres.Items[0].ID != "a" || genres.Items[1].ID != "j" || *genres.TotalRecordCount != 2 {
		t.Fatalf("unexpected genres: %+v, %v", genres, err)
	}
	albums, err := c.List(t.Context(), Location{Kind: "library-albums", ParentID: "library", Collection: "music", GenreID: "a", AlbumArtistID: "artist"}, 64, 64)
	if err != nil || len(albums.Items) != 1 || albums.Items[0].Type != "MusicAlbum" {
		t.Fatalf("unexpected albums: %+v, %v", albums, err)
	}
}

func TestGenreArtistIndexUsesAlbumCreditsAndPagesArtwork(t *testing.T) {
	albumPages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("userId") != "user" || r.URL.Path != "/Items" {
			t.Errorf("unexpected artist request %s", r.URL)
		}
		if ids := q.Get("Ids"); ids != "" {
			if q.Get("IncludeItemTypes") != "MusicArtist" {
				t.Errorf("wrong item type for artist artwork: %s", r.URL)
			}
			// Return artwork in a different order to verify the index retains its layout.
			w.Write([]byte(`{"Items":[{"Id":"b","Name":"Björk","Type":"MusicArtist","IsFolder":true,"ChildCount":12,"ImageTags":{"Primary":"portrait"}},{"Id":"a","Name":"Alice","Type":"MusicArtist","IsFolder":true}]}`))
			return
		}
		if q.Get("ParentId") != "library" || q.Get("GenreIds") != "genre" || q.Get("IncludeItemTypes") != "MusicAlbum" || q.Get("Recursive") != "true" || q.Get("EnableImages") != "false" {
			t.Errorf("credit index did not use the scoped genre albums: %s", r.URL)
		}
		albumPages++
		switch q.Get("StartIndex") {
		case "0":
			w.Write([]byte(`{"Items":[{"AlbumArtists":[{"Id":"a","Name":"Alice"},{"Id":"b","Name":"Björk"},{"Id":"b","Name":"Björk"}]}],"TotalRecordCount":2}`))
		case "1":
			w.Write([]byte(`{"Items":[{"AlbumArtists":[{"Id":"b","Name":"Björk"}]}],"TotalRecordCount":2}`))
		default:
			t.Error("unexpected album offset")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	c := NewClient(Config{Server: server.URL}, Session{UserID: "user"})
	loc := Location{Kind: "items", ParentID: "library", Collection: "music", GenreID: "genre"}
	page, err := c.List(t.Context(), loc, 0, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != "a" || page.Items[1].ID != "b" ||
		page.Items[1].ChildCount != 2 || page.Items[1].ImageTags["Primary"] != "portrait" || *page.TotalRecordCount != 2 {
		t.Fatalf("wrong filtered artist rows: %+v, %v", page, err)
	}
	page, err = c.List(t.Context(), loc, 1, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "b" {
		t.Fatalf("artist paging used the artwork response order: %+v, %v", page, err)
	}
	index, err := c.IndexList(t.Context(), loc)
	initials := index.Initials
	if err != nil || len(initials) != 2 || initials[1].Letter != "B" || initials[1].Row != 1 {
		t.Fatalf("letter jump has a different artist order: %+v, %v", initials, err)
	}
	if albumPages != 2 {
		t.Fatalf("paging scanned the album credits again: %d queries", albumPages)
	}
}

func TestGenreArtistPageSurvivesMissingOrUnavailableDetails(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		wantErr error
	}{
		{name: "missing details", status: http.StatusNotFound},
		{name: "service unavailable", status: http.StatusServiceUnavailable},
		{name: "sign-in rejected", status: http.StatusUnauthorized, wantErr: media.ErrUnauthorized},
		{name: "canceled", wantErr: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("Ids") != "" {
					if tc.status == 0 {
						cancel()
						return
					}
					w.WriteHeader(tc.status)
					return
				}
				w.Write([]byte(`{"Items":[{"AlbumArtists":[{"Id":"artist","Name":"Artist"}]}],"TotalRecordCount":1}`))
			}))
			defer server.Close()
			client := NewClient(Config{Server: server.URL}, Session{UserID: "user"})
			loc := Location{Kind: "items", ParentID: "music", Collection: "music", GenreID: "genre"}
			page, err := client.List(ctx, loc, 0, 64)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || len(page.Items) != 0 {
					t.Fatalf("got page %+v and error %v, want %v", page, err, tc.wantErr)
				}
				return
			}
			want := []Item{{ID: "artist", Name: "Artist", Type: "MusicArtist", IsFolder: true, ChildCount: 1}}
			if err != nil || !reflect.DeepEqual(page.Items, want) || page.TotalRecordCount == nil || *page.TotalRecordCount != 1 {
				t.Fatalf("artist page was lost with the supplemental details: %+v, %v", page, err)
			}
		})
	}
}
