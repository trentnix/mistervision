package playback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"mistervision/internal/jellyfin"
	"mistervision/internal/media"
	"mistervision/internal/player"
	"mistervision/internal/player/mplayer"
)

func TestAudioHandoffReportsTrackBoundaries(t *testing.T) {
	for _, mode := range []string{"started", "withdrawn", "unprepared", "failed-start"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MV_TEST_AUDIO_HANDOFF", mode)
			reply := filepath.Join(t.TempDir(), "reply")
			t.Setenv("MV_TEST_AUDIO_REPLY", reply)
			var mu sync.Mutex
			var reports []string
			sessions := make(map[string]string)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasPrefix(r.URL.Path, "/Items/"):
					id := strings.TrimPrefix(r.URL.Path, "/Items/")
					var duration int64
					if id == "first" && mode != "started" {
						duration = 30000000
					}
					fmt.Fprintf(w, `{"Id":%q,"Type":"Audio","RunTimeTicks":%d}`, id, duration)
				case r.URL.Path == "/Audio/next/stream":
					fmt.Fprint(w, "prefetched track")
				case r.URL.Path == "/Sessions/Playing" || r.URL.Path == "/Sessions/Playing/Stopped":
					var state jellyfin.PlayState
					if err := json.NewDecoder(r.Body).Decode(&state); err != nil {
						t.Error(err)
						return
					}
					mu.Lock()
					reports = append(reports, state.ItemID+":"+r.URL.Path)
					sessions[state.ItemID] = state.PlaySessionID
					mu.Unlock()
				}
			}))
			defer server.Close()

			// A single process consumes two tracks when Go sends a prepared URL.
			script := `#!/bin/sh
playing=first
primed=
printf 'ID_START_TIME=0\nID_LENGTH=4.25\n'
while IFS= read -r command; do
    case "$command" in
        *get_time_pos)
            printf 'ANS_TIME_POSITION=0.5\n'
            if [ "$playing" = second ]; then
                printf 'ANS_AUDIO_NEXT=1\n'
            fi
            ;;
        *'mistervision_audio_next enable')
            if [ "$MV_TEST_AUDIO_HANDOFF" = withdrawn ]; then
                printf 'ANS_AUDIO_NEXT=1\n'
            fi
            ;;
        *'mistervision_audio_prep http://127.0.0.1:'*)
            primed=${command##* }
            if [ "$MV_TEST_AUDIO_HANDOFF" != withdrawn ]; then
                printf 'ANS_AUDIO_NEXT=1\n'
            fi
            ;;
        'mistervision_audio_next end') exit 0 ;;
        'mistervision_audio_next http://127.0.0.1:'*)
            [ "$primed" = "${command##* }" ] || exit 2
            playing=second
            printf ready > "$MV_TEST_AUDIO_REPLY"
            if [ "$MV_TEST_AUDIO_HANDOFF" = unprepared ]; then
                exit 0
            fi
            printf 'ID_START_TIME=0\nID_LENGTH=6.5\nANS_AUDIO_CHANGED=1\n'
            if [ "$MV_TEST_AUDIO_HANDOFF" = failed-start ]; then
                exit 1
            fi
            ;;
    esac
done
`
			path := filepath.Join(t.TempDir(), "player")
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			client := jellyfin.NewClient(jellyfin.Config{Server: server.URL}, jellyfin.Session{Token: "private", UserID: "user"})
			if mode == "unprepared" {
				client.HTTP.Transport = delayedAudioStart{client.HTTP.Transport}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			entries := make(chan AudioEntry, 1)
			entries <- AudioEntry{Key: "occurrence-2", Item: media.Item{ID: "next", Type: "Audio"}}
			first := true
			var changes []string
			var durations []int64
			request := Request{
				Item: media.Item{ID: "first", Type: "Audio"}, NextAudio: entries,
				Callbacks: Callbacks{
					Position: func(int64) {
						if first && mode == "withdrawn" {
							entries <- AudioEntry{}
						}
						first = false
					},
					AudioDuration: func(ticks int64) { durations = append(durations, ticks) },
					AudioChanged: func(key string, item media.Item) {
						changes = append(changes, key+":"+item.ID)
						if item.RunTimeTicks != 65000000 {
							t.Errorf("handoff duration = %d, want 65000000", item.RunTimeTicks)
						}
					},
				},
			}
			if err := Run(ctx, client, Config{AudioDecoder: mplayer.Decoder{Player: path}}, request); err != nil || ctx.Err() != nil {
				t.Fatalf("playback failed: %v (%v)", err, ctx.Err())
			}
			wantDuration := int64(30000000)
			if mode == "started" {
				wantDuration = 42500000
			}
			if !slices.Equal(durations, []int64{wantDuration}) {
				t.Fatalf("initial duration = %v, want %d", durations, wantDuration)
			}
			_, statErr := os.Stat(reply)
			if mode == "withdrawn" && !os.IsNotExist(statErr) || mode != "withdrawn" && statErr != nil {
				t.Fatalf("unexpected prepared stream delivery in %s: %v", mode, statErr)
			}
			want := []string{"first:/Sessions/Playing", "first:/Sessions/Playing/Stopped"}
			if mode == "started" {
				want = append(want, "next:/Sessions/Playing", "next:/Sessions/Playing/Stopped")
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(reports, want) {
				t.Fatalf("reports = %v, want %v", reports, want)
			}
			if mode != "started" {
				if len(changes) != 0 {
					t.Fatalf("unstarted track accepted: %v", changes)
				}
			} else if !slices.Equal(changes, []string{"occurrence-2:next"}) || sessions["first"] == "" || sessions["next"] == "" || sessions["first"] == sessions["next"] {
				t.Fatalf("handoff used wrong item or session: %v, %v", changes, sessions)
			}
		})
	}
}

// delayedAudioStart keeps the initial report in flight while the decoder
// exits after accepting a successor it cannot play.
type delayedAudioStart struct{ http.RoundTripper }

func (t delayedAudioStart) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/Sessions/Playing" {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-timer.C:
		}
	}
	return t.RoundTripper.RoundTrip(r)
}

type changedMusicItem struct {
	media.Playback // Preparing any stream is unexpected.
	kind           string
}

func (c changedMusicItem) PlaybackDetails(context.Context, string) (media.Item, error) {
	return media.Item{ID: "track", Type: c.kind}, nil
}

func TestMusicPreparationRejectsChangedMediaBeforeOpeningStream(t *testing.T) {
	request := Request{Item: media.Item{ID: "track", Type: "Audio"}}
	for _, kind := range []string{"Movie", "TvChannel"} {
		session, err := preparePlayback(t.Context(), changedMusicItem{kind: kind}, Config{}, request, trackPreparation{})
		if session != nil || !errors.Is(err, ErrNotStarted) {
			t.Fatalf("changed %s item returned %v, %v", kind, session, err)
		}
	}
}

func TestAudioHandoffArmsStartupDeadlineUntilDecoderResponds(t *testing.T) {
	ctx := t.Context()
	decoder := mplayer.Decoder{}
	var commands bytes.Buffer
	process := playerProcess{decoder: decoder, control: player.Control{Stdin: &commands}}
	continuation := &audioContinuation{decoder: decoder, ready: &preparedAudio{
		source: &mediaSource{url: "http://127.0.0.1:12345/next"},
	}}
	session := &playbackSession{started: true, item: media.Item{Type: "Audio"}, reporter: &progressReporter{}}
	startup := time.NewTimer(time.Hour)
	startup.Stop() // The first position already canceled the original startup timer.
	defer startup.Stop()

	feedback := player.Feedback{Kind: player.FeedbackAudioNext}
	session.applyProgress(ctx, &process, Callbacks{}, startup, continuation, feedback, true)
	if continuation.accepted == nil || !session.audioHandoffPending || !startup.Stop() {
		t.Fatal("accepted successor has no acknowledgment deadline")
	}
	startup.Reset(time.Hour)
	session.control(&process, Callbacks{}, Control{Kind: SetPaused}, startup)
	if startup.Stop() {
		t.Fatal("paused handoff retained a deadline")
	}
	session.control(&process, Callbacks{}, Control{Kind: Resume}, startup)
	if !startup.Stop() {
		t.Fatal("resumed handoff did not restore the deadline")
	}
}
