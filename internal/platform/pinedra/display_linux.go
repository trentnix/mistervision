//go:build linux && cgo

// Package pinedra presents MiSTerVision through the Pinedra GPU core: frames
// become textures that the GPU scales, crossfades and scans out. MPlayer keeps
// drawing video into /dev/fb0, which this core does not show; the video source
// copies its finished pages into a texture instead.
package pinedra

/*
#cgo CFLAGS: -std=c11 -D_GNU_SOURCE -Wall -Wextra
#cgo LDFLAGS: -ldl
#include "gpu.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"mistervision/internal/platform"
)

// Fade is the crossfade length after a screen change.
const Fade = 180 * time.Millisecond

// Display implements platform.Display, RasterPresenter and FullRasterPresenter.
// Geometry and raster sizes come from the framebuffer it wraps, so MPlayer and
// the overlay keep the dimensions they have on the normal output.
type Display struct {
	fb        platform.Display
	calls     chan func()
	done      chan struct{}
	gpu       *C.mv_gpu
	fadeStart time.Time
	fadeNext  bool
	padStop   chan struct{}
	padDone   chan struct{}
}

// Open starts the GPU on a locked render thread: GL contexts belong to the
// thread that made them, and Go moves goroutines between threads.
func Open(fb platform.Display) (*Display, error) {
	d := &Display{fb: fb, calls: make(chan func()), done: make(chan struct{})}
	opened := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer close(d.done)
		var message [256]C.char
		if C.mv_open(&d.gpu, 640, 480, &message[0], C.int(len(message))) != 0 {
			opened <- errors.New(C.GoString(&message[0]))
			return
		}
		opened <- nil
		for call := range d.calls {
			call()
		}
		C.mv_close(d.gpu)
	}()
	if err := <-opened; err != nil {
		return nil, err
	}
	return d, nil
}

// Transition crossfades from the picture on screen to the next one presented.
func (d *Display) Transition() { d.fadeNext = true }

// show uploads rows and draws them, blocking until the GPU has the picture.
func (d *Display) show(pixels unsafe.Pointer, width, height, pitch int) error {
	var code C.int
	d.call(func() {
		keep := 0
		if d.fadeNext {
			keep, d.fadeNext, d.fadeStart = 1, false, time.Now()
		}
		if code = C.mv_upload(d.gpu, (*C.uint8_t)(pixels), C.int(width), C.int(height), C.int(pitch), C.int(keep)); code == 0 {
			C.mv_draw(d.gpu, C.int(d.fade()))
		}
	})
	if code != 0 {
		return errors.New("upload frame to Pinedra GPU")
	}
	return nil
}

// fade returns the previous picture's weight, 255 to 0 over Fade.
func (d *Display) fade() int {
	elapsed := time.Since(d.fadeStart)
	if d.fadeStart.IsZero() || elapsed >= Fade {
		return 0
	}
	return 255 - int(255*elapsed/Fade)
}

func (d *Display) call(f func()) {
	finished := make(chan struct{})
	d.calls <- func() { f(); close(finished) }
	<-finished
}

func (d *Display) present(pixels []byte, width, height int) error {
	if len(pixels) != width*height*4 || width < 1 || height < 1 {
		return errors.New("frame must contain exactly width * height * 4 BGRX bytes")
	}
	return d.show(unsafe.Pointer(&pixels[0]), width, height, width*4)
}

func (d *Display) Geometry() platform.Geometry { return d.fb.Geometry() }

func (d *Display) Present(pixels []byte) error {
	g := d.fb.Geometry()
	return d.present(pixels, g.Width, g.Height)
}

// PresentVideo fills the screen like Present; the GPU scales either to fit.
func (d *Display) PresentVideo(pixels []byte) error { return d.Present(pixels) }

func (d *Display) RasterSize() (int, int) { return platform.RasterSize(d.fb) }

func (d *Display) PresentRaster(pixels []byte, width, height int) error {
	return d.present(pixels, width, height)
}

func (d *Display) PresentFullRaster(pixels []byte, width, height int) error {
	return d.present(pixels, width, height)
}

// Close stops the GPU, then closes the wrapped framebuffer.
func (d *Display) Close() error {
	if d.calls == nil {
		return nil
	}
	if d.padStop != nil {
		close(d.padStop)
		<-d.padDone
	}
	close(d.calls)
	<-d.done
	d.calls = nil
	return d.fb.Close()
}
