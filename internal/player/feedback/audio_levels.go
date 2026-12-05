package feedback

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"strconv"
	"strings"

	"mistervision/internal/player"
)

// parseAudioLevels accepts stereo ANS_AUDIO_LEVELS feedback only when both
// amplitudes are finite and within [0,1]. Malformed feedback returns false.
func parseAudioLevels(line string) (player.AudioLevels, bool) {
	var levels player.AudioLevels
	payload, ok := strings.CutPrefix(line, "ANS_AUDIO_LEVELS=")
	if !ok {
		return levels, false
	}
	values := strings.SplitN(payload, ",", 3)
	if len(values) < 2 {
		return levels, false
	}
	for i, value := range values[:2] {
		v, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return player.AudioLevels{}, false
		}
		levels.Stereo[i] = v
	}
	if len(values) == 3 {
		var samples [128]float64
		var raw [2 * len(samples)]byte
		size := hex.DecodedLen(len(values[2]))
		if size != len(samples) && size != len(raw) {
			return player.AudioLevels{}, false
		}
		if _, err := hex.Decode(raw[:], []byte(values[2])); err != nil {
			return player.AudioLevels{}, false
		}
		for i := range samples {
			if size == len(samples) {
				samples[i] = float64(int8(raw[i])) / 128 // Older helper sent signed 8-bit PCM.
			} else {
				samples[i] = float64(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
			}
		}
		levels.AnalyzeMono(samples[:], 12000)
	}
	return levels, true
}
