package feedback

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"mistervision/internal/player"
)

func TestParseAudioLevels(t *testing.T) {
	for _, line := range []string{"ANS_AUDIO_LEVELS=NaN,0", "ANS_AUDIO_LEVELS=Inf,0", "ANS_AUDIO_LEVELS=-1,0", "ANS_AUDIO_LEVELS=0,2", "ANS_AUDIO_LEVELS=0", "ANS_AUDIO_LEVELS=1,1,00", "ANS_AUDIO_LEVELS=0,0," + strings.Repeat("gg", 128)} {
		if _, ok := parseAudioLevels(line); ok {
			t.Fatalf("accepted %q", line)
		}
	}
	if levels, ok := parseAudioLevels("ANS_AUDIO_LEVELS=0.5,0.1"); !ok || levels != (player.AudioLevels{Stereo: [2]float64{.5, .1}}) {
		t.Fatal(levels, ok)
	}
}

func TestQuietPCMFeedback(t *testing.T) {
	var pcm [256]byte
	for i := 0; i < len(pcm)/2; i++ {
		sample := int16(math.Round(32 * math.Sin(2*math.Pi*1100*float64(i)/12000)))
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(sample))
	}
	level, ok := parseAudioLevels("ANS_AUDIO_LEVELS=0.001,0.001," + hex.EncodeToString(pcm[:]))
	if !ok || level.Bands[8] < .00025 {
		t.Fatalf("quiet 1100 Hz feedback lost: %v", level.Bands)
	}
	legacy, ok := parseAudioLevels("ANS_AUDIO_LEVELS=0,0," + strings.Repeat("00", 128))
	if !ok || legacy != (player.AudioLevels{}) {
		t.Fatal("legacy 8-bit silence failed")
	}
}
