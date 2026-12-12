//go:build !linux || !cgo

package pinedra

import (
	"errors"

	"mistervision/internal/input/evdev"
	"mistervision/internal/platform"
	"mistervision/internal/videoout"
	"mistervision/internal/videoout/native"
)

type Display struct{ platform.Display }

func Open(platform.Display) (*Display, error) {
	return nil, errors.New("Pinedra GPU output requires a Linux build with cgo")
}

type Output struct{ videoout.Output }

func NewOutput(*native.Backend, *Display, string) *Output { return nil }

func (*Display) Pad() (evdev.Injected, error) {
	return evdev.Injected{}, errors.New("Pinedra GPU input requires a Linux build with cgo")
}
