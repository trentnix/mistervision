// Package mplayer implements the patched MPlayer slave protocol for CRT output.
package mplayer

import (
	"fmt"
	"io"

	"mistervision/internal/media"
	"mistervision/internal/player"
)

// Decoder owns MiSTer's slave commands and CRT scaling policy. It holds
// configuration only. The caller owns the running child and pipes.
type Decoder struct {
	// Player overrides the executable. Empty uses the MiSTer installation path.
	Player string
	// Device names the framebuffer, normally /dev/fb0.
	Device string
	// Width and Height are physical output dimensions. Validate checks supported modes.
	Width, Height int
	// DisplayAspect is the screen width/height ratio. Zero retains the legacy 4:3 fit.
	DisplayAspect float64
	// Picture selects the initial video fit.
	Picture player.PictureMode

	export string
}

// Executable returns the configured executable or the implementation default.
func (d Decoder) Executable() string {
	if d.Player != "" {
		return d.Player
	}
	return "/media/fat/mistervision/mplayer-arm"
}

// Input selects the local proxy for seekable audio and descriptor 3 for video.
func (d Decoder) Input(item media.Item) player.Input {
	if item.Type == "Audio" {
		return player.URL
	}
	return player.Pipe
}

// Args builds audio filters or CRT video settings without opening resources.
// An empty source reads media from descriptor 3. Validate must succeed first.
func (d Decoder) Args(item media.Item, source string) []string {
	if source == "" {
		source = "/dev/fd/3"
	}
	if item.Type == "Audio" {
		// Keep music output and resampling open across natural track changes.
		filter := "volume=-3"
		if d.export != "" {
			filter += ",export=" + d.export + ":512"
		}
		return []string{"-slave", "-quiet", "-nojoystick", "-noconsolecontrols", "-novideo", "-ao", "mistervision,alsa", "-identify", "-demuxer", "lavf", "-af", filter, source}
	}
	dar := player.DisplayAspectRatio(item)
	filter := fmt.Sprintf("mistervision=%d:%d:%.9f:%d", d.Width, d.Height, dar, d.Picture)
	if d.DisplayAspect > 0 {
		filter += fmt.Sprintf(":%.9f", d.DisplayAspect)
	}

	// Match the C player's audio-clock correction. Recorded video smooths ALSA
	// delay measurements. Live TV reacts sooner to broadcast timing changes.
	autosync := "30"
	cacheMinimum := "20"
	decodeOptions := "threads=2:fast"
	if media.IsLive(item) {
		// Live sources can fill the cache too slowly to meet the startup deadline.
		// Let demuxing begin with available bytes, retaining the cache for read-ahead.
		cacheMinimum = "0"
		autosync = "1"
		decodeOptions += ":mistervision-captions"
	}
	return []string{"-slave", "-quiet", "-identify", "-nojoystick", "-noconsolecontrols", "-vo", "fbdev:" + d.Device, "-ao", "alsa", "-osdlevel", "0", "-framedrop", "-autosync", autosync, "-demuxer", "lavf", "-cache", "8192", "-cache-min", cacheMinimum, "-sws", "0", "-vf", filter, "-lavdopts", decodeOptions, "-af", "volume=-3", source}
}

// Pause sends MPlayer's toggle command. The paused argument is not encoded.
// The caller must invoke Pause only when its desired pause state changes.
func (d Decoder) Pause(c player.Control, paused bool) error {
	_, err := io.WriteString(c.Stdin, "pause\n")
	return err
}

// Poll requests position feedback without changing the player's pause state.
func (d Decoder) Poll(c player.Control) {
	_, _ = io.WriteString(c.Stdin, "pausing_keep_force get_time_pos\n")
}

// Refresh requests a paused-frame redraw so MPlayer picks up overlay changes.
func (d Decoder) Refresh(c player.Control) {
	_, _ = io.WriteString(c.Stdin, "pausing_keep_force osd_show_text \" \" 1\n")
}

var _ player.Decoder = Decoder{}

// EnableAudioContinuation opts in once the decoder has begun playing audio.
func (d Decoder) EnableAudioContinuation(c player.Control) error {
	_, err := io.WriteString(c.Stdin, "pausing_keep_force mistervision_audio_next enable\n")
	return err
}

// PrepareAudio asks MPlayer to decode the start of the upcoming loopback source.
func (d Decoder) PrepareAudio(c player.Control, source string) error {
	_, err := fmt.Fprintf(c.Stdin, "pausing_keep_force mistervision_audio_prep %s\n", source)
	return err
}

// ContinueAudio replies to the EOF request with an opaque loopback URL or a stop.
func (d Decoder) ContinueAudio(c player.Control, source string) error {
	if source == "" {
		source = "end"
	}
	_, err := fmt.Fprintf(c.Stdin, "mistervision_audio_next %s\n", source)
	return err
}

// Seek moves audio by a signed offset in seconds while preserving pause state.
func (d Decoder) Seek(c player.Control, seconds int) error {
	_, err := fmt.Fprintf(c.Stdin, "pausing_keep seek %d 0\n", seconds)
	return err
}

// ClientSubtitles returns true because native output publishes shared overlays
// for the patched MPlayer to composite over video.
func (d Decoder) ClientSubtitles() bool { return true }

// WithAudioLevels gives this launch its own export file without changing the
// caller's decoder settings. Failure keeps playback available without meters.
func (d Decoder) WithAudioLevels() (player.Decoder, player.Meter) {
	meter := newAudioMeter()
	if meter == nil {
		return d, nil
	}
	d.export = meter.path
	return d, meter
}

// SetPicture requests a fit change and redraw of the current source frame.
// Position and pause state are preserved. MPlayer reports the result later
// through ANS_PICTURE_MODE, echoing request to identify the command.
func (d Decoder) SetPicture(c player.Control, mode player.PictureMode, request int) error {
	_, err := fmt.Fprintf(c.Stdin, "pausing_keep_force mistervision_picture %d %d\n", mode, request)
	return err
}

// Validate bounds native video allocations. Startup applies the configured
// framebuffer ceiling before launch. Audio does not use fbdev.
// It does not open the framebuffer or verify the installed player.
func (d Decoder) Validate(item media.Item) error {
	if item.Type == "Audio" {
		return nil
	}
	if d.Width < 120 || d.Width > 1920 || d.Height < 120 || d.Height > 1080 || d.Width%2 != 0 || d.Height%2 != 0 {
		return &player.UnsupportedDisplayError{Width: d.Width, Height: d.Height}
	}
	return nil
}

var (
	_ player.AudioSeeker     = Decoder{}
	_ player.PictureSetter   = Decoder{}
	_ player.LevelConfigurer = Decoder{}
)

// Name identifies the protocol in diagnostics without exposing paths or arguments.
func (d Decoder) Name() string { return "mplayer" }

// WithPicture returns launch settings for one request without changing the receiver.
func (d Decoder) WithPicture(mode player.PictureMode) player.Decoder { d.Picture = mode; return d }
