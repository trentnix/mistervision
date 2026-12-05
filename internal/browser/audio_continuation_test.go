package browser

import (
	"testing"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/playback"
	"mistervision/internal/remote"
)

func TestAlbumHandoffPreservesDecoderAndQueueOccurrence(t *testing.T) {
	s := listeningInLibrary(t)
	s.adoptLocalQueue()
	c, q := s.controller, &s.playbackQueue
	c.active.nextAudio = make(chan playback.AudioEntry, 1)
	id := c.active.id
	s.stageNextAudio()
	next := <-c.active.nextAudio
	if next.Item.ID != "second" || q.queue.Index() != 0 {
		t.Fatalf("staging selected the next track: %v, %d", next, q.queue.Index())
	}
	q.queue.SetRepeat(remote.RepeatOne)
	s.stageNextAudio()
	if got := <-c.active.nextAudio; got.Key != q.queue.Current().Key {
		t.Fatal("repeat did not update the prepared occurrence")
	}
	q.queue.SetRepeat(remote.RepeatNone)
	s.dispatchKey(control.Back)
	if !q.albumList {
		t.Fatal("Back did not open the album")
	}
	event := PlaybackEvent{Kind: PlaybackAudioChanged, ID: id, Key: next.Key, Item: next.Item}
	if !s.handlePlayback(event) || !q.albumList || c.active.id != id || c.item.ID != "second" || q.queue.Current().Key != next.Key {
		t.Fatal("handoff took over the album or restarted the decoder")
	}
	s.dispatchKey(control.Down)
	s.dispatchKey(control.Open)
	if q.albumList || !s.model.MusicQueueActive() || c.active.id != id {
		t.Fatal("reopening the playing occurrence restarted it")
	}
}

func TestDecoderDurationUpdatesOnlyActiveAudioWithoutCatalogDuration(t *testing.T) {
	s := listeningInLibrary(t)
	c := s.controller
	c.item.RunTimeTicks = 0
	const duration = 3443300000
	s.handlePlayback(PlaybackEvent{Kind: PlaybackAudioDuration, ID: c.active.id + 1, Ticks: duration})
	if c.Snapshot(time.Now()).DurationTicks != 0 {
		t.Fatal("stale decoder set the duration")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackAudioDuration, ID: c.active.id, Ticks: duration})
	if c.Snapshot(time.Now()).DurationTicks != duration {
		t.Fatal("missing duration did not reach the playback display")
	}
	s.handlePlayback(PlaybackEvent{Kind: PlaybackAudioDuration, ID: c.active.id, Ticks: 10000000})
	if c.Snapshot(time.Now()).DurationTicks != duration {
		t.Fatal("known duration was overwritten")
	}
}
