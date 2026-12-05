package player

import "math"

// The roughly 11 ms windows from both decoders resolve about 94 Hz at the low
// end. Space the bass centers at least that far apart, then widen toward treble.
var bandCenters = [...]float64{125, 225, 330, 435, 545, 665, 795, 940, 1100, 1280, 1480, 1710, 1970, 2260, 2590, 2950, 3350, 3800, 4280, 4790, 5300}

// AudioLevels contains stereo RMS and the frequency-band amplitudes from one PCM window.
type AudioLevels struct {
	Stereo [2]float64
	Bands  [len(bandCenters)]float64
}

// AnalyzeMono measures overlapping frequency bands in a short decoded window.
// Each band-pass filter has unity gain at its center. No averaging crosses windows.
func (a *AudioLevels) AnalyzeMono(samples []float64, rate int) {
	a.Bands = [len(bandCenters)]float64{}
	if len(samples) < 2 || rate <= 0 {
		return
	}
	for band, hz := range bandCenters {
		if hz >= float64(rate)/2 {
			break
		}
		sin, cos := math.Sincos(2 * math.Pi * hz / float64(rate))
		const q = 3.5
		alpha := sin / (2 * q)
		gain := alpha / (1 + alpha)
		a1, a2 := -2*cos/(1+alpha), (1-alpha)/(1+alpha)
		var s1, s2, sum float64
		for _, sample := range samples {
			in := gain * sample
			y := in + s1
			s1, s2 = s2-a1*y, -in-a2*y
			sum += y * y
		}
		a.Bands[band] = math.Sqrt(sum / float64(len(samples)))
	}
}
