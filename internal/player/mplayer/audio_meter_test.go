package mplayer

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mistervision/internal/jellyfin"
	"mistervision/internal/player"
)

func TestAudioExportStereoAndMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pcm")
	data := make([]byte, 8+16+8)
	binary.LittleEndian.PutUint32(data, 2)
	binary.LittleEndian.PutUint32(data[4:], 16)
	// Counter bytes must never contribute to either audio channel.
	binary.LittleEndian.PutUint64(data[8:], ^uint64(0))
	for i := 0; i < 8; i++ {
		v := uint16(16384)
		if i >= 4 {
			v = 8192
		}
		binary.LittleEndian.PutUint16(data[16+i*2:], v)
	}
	os.WriteFile(path, data, 0600)
	meter := &audioMeter{path: path}
	levels := meter.Levels()
	if math.Abs(levels.Stereo[0]-.5) > .001 || math.Abs(levels.Stereo[1]-.25) > .001 {
		t.Fatalf("bad RMS: %v", levels)
	}
	os.WriteFile(path, data[:10], 0600)
	if meter.Levels() != (player.AudioLevels{}) {
		t.Fatal("truncated export accepted")
	}
}

func TestUnavailableMeterReturnsNoResource(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	d, meter := (Decoder{}).WithAudioLevels()
	if meter != nil {
		meter.Close()
		t.Fatal("failed allocation returned an owned resource")
	}
	args := d.Args(jellyfin.Item{Type: "Audio"}, "")
	for _, arg := range args {
		if strings.Contains(arg, "export=") {
			t.Fatal("failed allocation enabled export")
		}
	}
}

func TestAudioExportUsesNativeSampleRate(t *testing.T) {
	const rate = 44100
	const size = 512 * 2
	var sample [512]float64
	data := make([]byte, 16+size+4)
	binary.LittleEndian.PutUint32(data, 1)
	binary.LittleEndian.PutUint32(data[4:], size)
	binary.LittleEndian.PutUint64(data[8:], 1)
	binary.LittleEndian.PutUint32(data[16+size:], rate)
	for i := range sample {
		v := int16(18000 * math.Sin(2*math.Pi*4790*float64(i)/rate))
		binary.LittleEndian.PutUint16(data[16+i*2:], uint16(v))
		sample[i] = float64(v) / 32768
	}
	path := filepath.Join(t.TempDir(), "pcm")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var want player.AudioLevels
	want.AnalyzeMono(sample[:], rate)
	meter := &audioMeter{path: path}
	if got := meter.Levels(); got.Bands != want.Bands {
		t.Fatal("meter analyzed a native-rate track at the wrong rate")
	}
}

func TestAudioMeterClearsStalledWindowAndAcceptsNextPublication(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pcm")
	meter := &audioMeter{path: path}
	data := make([]byte, 16+4)
	binary.LittleEndian.PutUint32(data, 1)
	binary.LittleEndian.PutUint32(data[4:], 4)
	binary.LittleEndian.PutUint16(data[16:], 16384)
	binary.LittleEndian.PutUint16(data[18:], 16384)
	write := func(counter uint64) {
		t.Helper()
		binary.LittleEndian.PutUint64(data[8:], counter)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(1, 0)
	write(0)
	if got := meter.levels(now); got != (player.AudioLevels{}) {
		t.Fatal("an unpublished window reached the EQ")
	}
	write(3)
	if got := meter.levels(now); got.Stereo[0] != .5 {
		t.Fatalf("first published window: %v", got)
	}
	if got := meter.levels(now.Add(50 * time.Millisecond)); got.Stereo[0] != .5 {
		t.Fatalf("current window expired early: %v", got)
	}
	if got := meter.levels(now.Add(250 * time.Millisecond)); got != (player.AudioLevels{}) {
		t.Fatal("stalled window kept the EQ active")
	}
	write(4)
	if got := meter.levels(now.Add(time.Second)); got.Stereo[0] != .5 {
		t.Fatalf("new PCM window did not restore the EQ: %v", got)
	}
}
