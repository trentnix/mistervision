package main

import (
	"testing"

	"mistervision/internal/media"
	"mistervision/internal/platform"
	"mistervision/internal/playback"
)

func TestTargetsUsePlaybackRasterForTranscoding(t *testing.T) {
	for _, tc := range []struct {
		w, h            int
		aspect          float64
		want            media.VideoSize
		canUseFullWidth bool
	}{
		{640, 240, 4.0 / 3, media.VideoSize{Width: 320, Height: 240}, true},
		{640, 240, 16.0 / 9, media.VideoSize{Width: 426, Height: 240}, false},
		{360, 240, 4.0 / 3, media.VideoSize{Width: 320, Height: 240}, false},
		{640, 240, 0, media.VideoSize{Width: 320, Height: 240}, true},
		{640, 288, 0, media.VideoSize{Width: 384, Height: 288}, false},
		{640, 360, 0, media.VideoSize{Width: 640, Height: 360}, false},
		{640, 480, 0, media.VideoSize{Width: 640, Height: 480}, false},
		{960, 540, 0, media.VideoSize{Width: 960, Height: 540}, false},
		{1280, 720, 0, media.VideoSize{Width: 1280, Height: 720}, false},
		{640, 360, 4.0 / 3, media.VideoSize{Width: 480, Height: 360}, false},
	} {
		// Browsing can use a different raster. Both targets must use video output.
		g := platform.Geometry{Width: 640, Height: 288, OutputWidth: tc.w, OutputHeight: tc.h}
		for _, fullWidth := range []bool{false, true} {
			o := launchOptions{displayAspect: tc.aspect, fullWidth240pVideo: fullWidth}
			wantRecorded := tc.want
			if fullWidth && tc.canUseFullWidth {
				wantRecorded = media.VideoSize{Width: 640, Height: 480}
			}
			for _, config := range []playback.Config{misterPlayback(o, g), desktopPlayback(o, g)} {
				if config.RecordedVideoSize != wantRecorded || config.LiveVideoSize != tc.want {
					t.Errorf("%+v full width %t: recorded %+v, live %+v", tc, fullWidth, config.RecordedVideoSize, config.LiveVideoSize)
				}
			}
		}
	}
}
