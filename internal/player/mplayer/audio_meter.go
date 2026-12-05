package mplayer

import (
	"encoding/binary"
	"io"
	"math"
	"os"
	"time"

	"mistervision/internal/player"
)

// audioMeter owns one MPlayer export file. The playback loop samples it while
// running. The caller removes it only after reaping the process that writes it.
type audioMeter struct {
	path    string
	counter uint64
	updated time.Time
	last    player.AudioLevels
}

// newAudioMeter allocates an export file for one launch. A nil result means
// sampling is unavailable. The caller must close a returned meter.
func newAudioMeter() *audioMeter {
	file, err := os.CreateTemp("", "mistervision-audio-*")
	if err != nil {
		return nil // Missing meters must not prevent music playback.
	}
	file.Close()
	return &audioMeter{path: file.Name()}
}

// Levels reads stereo RMS and frequency-band energy. Missing or invalid
// data returns zero. Mono samples are repeated in both channels.
func (m *audioMeter) Levels() player.AudioLevels { return m.levels(time.Now()) }

// Close removes the export file after the decoder stops writing it.
// Calling Close again, or on a nil meter, is safe.
func (m *audioMeter) Close() {
	if m != nil {
		_ = os.Remove(m.path)
	}
}

// levels reads MPlayer's planar signed-16-bit export. The publication counter
// changes when MPlayer writes a new window. Let a stalled window expire.
func (m *audioMeter) levels(now time.Time) player.AudioLevels {
	var levels player.AudioLevels
	f, err := os.Open(m.path)
	if err != nil {
		return levels
	}
	defer f.Close()
	var data [8212]byte
	n, _ := io.ReadFull(f, data[:])
	const headerSize = 16 // Two uint32 fields followed by the uint64 publication counter.
	if n < headerSize {
		m.counter = 0
		return levels
	}
	channels := int(binary.LittleEndian.Uint32(data[:4]))
	size := int(binary.LittleEndian.Uint32(data[4:8]))
	if channels < 1 || channels > 8 || size < 2 || size > n-headerSize || size%(2*channels) != 0 {
		return levels
	}
	counter := binary.LittleEndian.Uint64(data[8:headerSize])
	if counter == 0 {
		m.counter = 0
		return levels
	}
	if counter == m.counter {
		if now.Sub(m.updated) >= 250*time.Millisecond {
			return levels
		}
		return m.last
	}
	samples := size / 2 / channels
	for ch := 0; ch < 2; ch++ {
		src := min(ch, channels-1)
		sum := 0.
		for i := 0; i < samples; i++ {
			offset := headerSize + (src*samples+i)*2
			v := float64(int16(binary.LittleEndian.Uint16(data[offset:offset+2]))) / 32768
			sum += v * v
		}
		levels.Stereo[ch] = math.Sqrt(sum / float64(samples))
	}
	// Use the stronger channel so out-of-phase stereo cannot cancel the trace.
	channel := 0
	if levels.Stereo[1] > levels.Stereo[0] {
		channel = 1
	}
	var window [512]float64
	count := min(samples, len(window))
	for i := range count {
		offset := headerSize + 2*(channel*samples+i)
		window[i] = float64(int16(binary.LittleEndian.Uint16(data[offset:]))) / 32768
	}
	// New players append the export rate. The earlier format used a fixed
	// 48 kHz filter and ended at the last PCM sample.
	rate := 48000
	end := headerSize + size
	if n >= end+4 {
		value := binary.LittleEndian.Uint32(data[end : end+4])
		if value >= 8000 && value <= 384000 {
			rate = int(value)
		}
	}
	levels.AnalyzeMono(window[:count], rate)
	m.counter, m.updated, m.last = counter, now, levels
	return levels
}
