package main

import (
	"context"
	"errors"
	"log/slog"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
	"mistervision/internal/input/evdev"
	"mistervision/internal/mister/bgm"
	"mistervision/internal/mister/inputmap"
	"mistervision/internal/platform"
	"mistervision/internal/platform/pinedra"
	"mistervision/internal/playback"
	"mistervision/internal/player/mplayer"
	"mistervision/internal/sound/alsa"
	"mistervision/internal/videoout"
	"mistervision/internal/videoout/native"
)

// misterTarget combines evdev input, the patched MPlayer, and native output.
// Shared browsing and rendering receive only semantic input and finished frames.
func misterTarget(d platform.Presenter, o launchOptions, bindings evdev.Config) browserTarget {
	backend := native.New(d, native.OverlayPath)
	backend.DisplayAspect = o.displayAspect
	var output videoout.Output = backend
	gpu, _ := d.(*pinedra.Display)
	if gpu != nil {
		output = pinedra.NewOutput(backend, gpu, o.device)
	}
	return browserTarget{openSound: alsa.Open,
		activate: bgm.Suspend,
		player:   misterPlayback(o, d.Geometry()),
		output:   output,
		readInput: func(ctx context.Context, log *diagnostics.Log) (<-chan control.Event, <-chan struct{}, error) {
			var extra []evdev.Injected
			if gpu != nil {
				pad, err := gpu.Pad()
				if err != nil {
					return nil, nil, err
				}
				extra = append(extra, pad)
			}
			source, err := inputmap.New()
			if err != nil {
				kind := diagnostics.ErrorKind(err)
				if errors.Is(err, inputmap.ErrVideoMapping) {
					kind = "video-dependent-mapping"
				}
				log.Record("input.mapping_source", slog.String("status", "fallback"), slog.String("error_kind", kind))
				return evdev.ReadWith(ctx, bindings, nil, log, extra...)
			}
			return evdev.ReadWith(ctx, bindings, source, log, extra...)
		},
	}
}

// misterPlayback selects the patched MPlayer for audio and video using the
// physical framebuffer dimensions supplied by the presenter.
func misterPlayback(o launchOptions, g platform.Geometry) playback.Config {
	decoder := mplayer.Decoder{Player: o.player, Device: o.device, Width: g.OutputWidth, Height: g.OutputHeight, DisplayAspect: o.displayAspect}
	return targetPlayback(o, g, decoder)
}
