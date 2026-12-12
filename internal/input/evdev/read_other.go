//go:build !linux

package evdev

import (
	"context"
	"errors"

	"mistervision/internal/diagnostics"
	"mistervision/internal/input/control"
)

// Read reports that native input is unavailable on this platform.
func Read(context.Context, Config, MappingSource, *diagnostics.Log) (<-chan control.Event, <-chan struct{}, error) {
	return nil, nil, errors.New("hardware input requires Linux")
}

// Injected matches the Linux type so callers build on every platform.
type Injected struct {
	Name   string
	FD     int
	Labels control.Labels
}

// ReadWith reports that native input is unavailable on this platform.
func ReadWith(ctx context.Context, c Config, s MappingSource, log *diagnostics.Log, _ ...Injected) (<-chan control.Event, <-chan struct{}, error) {
	return Read(ctx, c, s, log)
}
