//go:build linux && cgo

package pinedra

/*
#include "gpu.h"
*/
import "C"

import (
	"encoding/binary"
	"syscall"
	"time"

	"mistervision/internal/input/control"
	"mistervision/internal/input/evdev"
)

// padCodes gives the pad's buttons the evdev codes of the Xbox positions the
// built-in bindings expect: A (east) opens, B (south) goes back.
var padCodes = [8]uint16{305, 304, 307, 308, 310, 311, 314, 315} // A B X Y L R Select Start

var padLabels = control.Labels{
	control.Up: "Up", control.Down: "Down", control.Previous: "Left", control.Next: "Right",
	control.About: "Start", control.Open: "A", control.Back: "B", control.Select: "Select",
	control.Options: "X", control.MusicBrowse: "Y", control.TrackPrevious: "L", control.TrackNext: "R",
}

// Pad passes the core's pad on as an injected evdev device. MiSTer's main
// program holds the real devices while a core other than the menu runs.
func (d *Display) Pad() (evdev.Injected, error) {
	var fds [2]int
	if err := syscall.Pipe2(fds[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		return evdev.Injected{}, err
	}
	d.padStop = make(chan struct{})
	d.padDone = make(chan struct{})
	go d.pollPad(fds[1])
	return evdev.Injected{Name: "Pinedra gamepad", FD: fds[0], Labels: padLabels}, nil
}

func (d *Display) pollPad(fd int) {
	defer close(d.padDone)
	defer syscall.Close(fd)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var last C.uint32_t
	var lastX, lastY int32
	write := func(kind, code uint16, value int32) {
		var e [16]byte // struct input_event on 32-bit ARM, time left zero
		binary.LittleEndian.PutUint16(e[8:], kind)
		binary.LittleEndian.PutUint16(e[10:], code)
		binary.LittleEndian.PutUint32(e[12:], uint32(value))
		_, _ = syscall.Write(fd, e[:]) // a full pipe drops input, as a busy reader would
	}
	for {
		select {
		case <-d.padStop:
			return
		case <-ticker.C:
		}
		var buttons C.uint32_t
		var hat C.int
		var code C.int
		d.call(func() { code = C.mv_pad(d.gpu, &buttons, &hat) })
		if code != 0 {
			continue
		}
		for i, c := range padCodes {
			if bit := C.uint32_t(1) << i; buttons&bit != last&bit {
				write(1, c, int32(buttons&bit>>i))
			}
		}
		last = buttons
		x, y := axis(hat&8 != 0, hat&2 != 0), axis(hat&1 != 0, hat&4 != 0)
		if x != lastX {
			write(3, 16, x) // ABS_HAT0X
		}
		if y != lastY {
			write(3, 17, y) // ABS_HAT0Y
		}
		lastX, lastY = x, y
	}
}

func axis(negative, positive bool) int32 {
	switch {
	case negative && !positive:
		return -1
	case positive && !negative:
		return 1
	}
	return 0
}
