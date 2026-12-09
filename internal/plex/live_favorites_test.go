package plex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mistervision/internal/media"
	"mistervision/internal/serverstate"
)

func TestLiveLineupRefreshesFavoritesWhenReopened(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/livetv/dvrs" {
			fmt.Fprint(w, testDVRs)
			return
		}
		fmt.Fprint(w, `{"MediaContainer":{}}`)
	})
	client.Session.ServerID = "this-server"
	calls := 0
	client.accountHTTP.Transport = discoveryTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.Host != "epg.provider.plex.tv" ||
			req.URL.Path != "/settings/favoriteChannels" || req.URL.RawQuery != "" ||
			req.Header.Get("X-Plex-Token") != "private-token" || req.Header.Get("X-Plex-Provider-Version") != "5.1" {
			t.Error("expected authenticated read from the Plex favorites service")
		}
		body := `{"MediaContainer":{"FavoriteChannel":[
		  {"source":"server://other-server/tv.plex.providers.epg.cloud:2","id":"two-two"},
		  {"source":"server://this-server/tv.plex.providers.epg.cloud:9","id":"two-two"},
		  {"source":"server://this-server/tv.plex.providers.epg.cloud:2","id":"ten"},
		  {"source":"server://this-server/tv.plex.providers.epg.cloud:2","key":"two-ten"}
		]}}`
		if calls == 2 {
			body = `{"MediaContainer":{"FavoriteChannel":[
			  {"source":"server://this-server/tv.plex.providers.epg.cloud:2","id":"two-two"}
			]}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	first, err := client.LiveChannels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.LiveChannels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 4 || len(second) != 4 || calls != 2 {
		t.Fatalf("lineup lengths = %d, %d, favorites calls = %d", len(first), len(second), calls)
	}
	for i, want := range []string{"10.1", "2.10", "2.2", "3.1"} {
		if first[i].Number != want || first[i].UserData.IsFavorite != (i < 2) {
			t.Fatalf("first lineup row %d = %s (favorite: %t), want %s", i, first[i].Number, first[i].UserData.IsFavorite, want)
		}
	}
	if second[0].Number != "2.2" {
		t.Fatalf("reopened lineup first channel = %s, want 2.2", second[0].Number)
	}
	for i, item := range second {
		if item.UserData.IsFavorite != (i == 0) {
			t.Fatalf("reopened lineup row %d has incorrect favorite flag", i)
		}
	}
}

func TestTunerChannelsRemainAvailableWhenFavoritesFail(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/livetv/dvrs" {
			fmt.Fprint(w, testDVRs)
			return
		}
		fmt.Fprint(w, `{"MediaContainer":{}}`)
	})
	client.Session.ServerID = "server-id"
	client.accountHTTP.Transport = discoveryTransportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}, nil
	})
	items, err := client.LiveChannels(t.Context())
	if err != nil || len(items) != 4 || items[0].Number != "2.2" {
		t.Fatalf("channel order on cloud failure: %+v, %v", items, err)
	}
}

func TestFavoriteRefreshKeepsSuccessAfterConcurrentFailure(t *testing.T) {
	client := NewClient(Config{}, serverstate.Session{ServerID: "server", Token: "token"})
	key := tunerFavorite{"server://server/lineup", "favorite"}
	started := make(chan struct{})
	allowSuccess := make(chan struct{})
	var calls atomic.Int32
	client.accountHTTP.Transport = discoveryTransportFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-allowSuccess:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			body := `{"MediaContainer":{"FavoriteChannel":[{"source":"server://server/lineup","id":"favorite"}]}}`
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	done := make(chan channelFavoriteRanks, 1)
	go func() { done <- client.favoriteChannels(ctx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("favorites refresh did not start")
	}
	client.favoriteChannels(ctx)
	close(allowSuccess)
	if ranks := <-done; ranks[key] != 1 {
		t.Fatalf("successful result missing after concurrent failure: %v", ranks)
	}
	if ranks := client.favoriteChannels(ctx); ranks[key] != 1 {
		t.Fatalf("successful result not cached: %v", ranks)
	}
}

func TestPlexShowsFavoritesWithoutOfferingEdits(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/livetv/dvrs" {
			fmt.Fprint(w, strings.Replace(testDVRs, `"epgIdentifier":"tv.plex.providers.epg.cloud:2",`, "", 1))
			return
		}
		fmt.Fprint(w, `{"MediaContainer":{}}`)
	})
	client.Session.ServerID = "server"
	if _, ok := any(client).(media.LiveChannelFavorites); ok {
		t.Fatal("Plex cannot safely edit favorites")
	}
	client.accountHTTP.Transport = discoveryTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Errorf("favorite listing sent %s", req.Method)
		}
		body := `{"MediaContainer":{"FavoriteChannel":[{"source":"server://server/tv.plex.provider.epg","id":"ten"}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	items, err := client.LiveChannels(t.Context())
	if err != nil || len(items) == 0 || items[0].Number != "10.1" || !items[0].UserData.IsFavorite {
		t.Fatalf("DVR without a guide identifier lost its favorite: %+v, %v", items, err)
	}
}
