package player

import (
	"math"
	"testing"
)

func TestAudioSignalSeparatesTonesAtBothDecoderRates(t *testing.T) {
	for _, rate := range []int{12000, 48000} {
		for band, freq := range bandCenters {
			samples := make([]float64, rate*128/12000)
			for i := range samples {
				samples[i] = .5 * math.Sin(2*math.Pi*freq*float64(i)/float64(rate))
			}
			var levels AudioLevels
			levels.AnalyzeMono(samples, rate)
			for i, v := range levels.Bands {
				if i != band && v >= levels.Bands[band] {
					t.Fatalf("rate %d, %.0f Hz: bands %v", rate, freq, levels.Bands)
				}
			}
			levels.AnalyzeMono(make([]float64, len(samples)), rate)
			if levels.Bands != ([len(bandCenters)]float64{}) {
				t.Fatal("previous note survived silence")
			}
		}
	}
}
