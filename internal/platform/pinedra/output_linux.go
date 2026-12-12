//go:build linux && cgo

package pinedra

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"mistervision/internal/videoout"
	"mistervision/internal/videoout/native"
)

// Output keeps the native backend's overlay publication and decoder handoff,
// and shows MPlayer's /dev/fb0 pictures through the GPU once it draws.
type Output struct {
	*native.Backend
	d      *Display
	device string
	lock   string
	fb     *os.File
	mapped []byte
	page   int // bytes a page
	stride int
	width  int
	height int
	shown  int // yoffset uploaded last, -1 for none
	flips  bool
}

// NewOutput wraps backend. lock is the handoff file MPlayer holds while it draws.
func NewOutput(backend *native.Backend, d *Display, device string) *Output {
	return &Output{Backend: backend, d: d, device: device, lock: native.OverlayPath + ".lock", shown: -1}
}

// Transition crossfades to the next screen.
func (o *Output) Transition() { o.d.Transition() }

// FrameInterval samples video at 60 Hz so every page MPlayer flips is shown.
func (o *Output) FrameInterval(video bool) time.Duration { return time.Second / 60 }

func (o *Output) Present(f videoout.Frame) error {
	if err := o.Backend.Present(f); err != nil || !f.Video || !o.decoderDraws() {
		return err
	}
	return o.presentVideo()
}

// decoderDraws reports whether MPlayer holds the handoff lock.
func (o *Output) decoderDraws() bool {
	file, err := os.OpenFile(o.lock, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer file.Close()
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	}
	return errors.Is(err, syscall.EWOULDBLOCK)
}

// presentVideo uploads the page MPlayer shows. With double buffering MPlayer
// pans between two pages, and only a new pan means a finished frame; without
// it every call copies the single page.
func (o *Output) presentVideo() error {
	if o.mapped == nil {
		if err := o.mapFramebuffer(); err != nil {
			return err
		}
	}
	var info [40]uint32 // struct fb_var_screeninfo
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, o.fb.Fd(), 0x4600, uintptr(unsafe.Pointer(&info[0]))); errno != 0 {
		return fmt.Errorf("read framebuffer mode: %w", errno)
	}
	yoffset := int(info[5])
	if o.shown >= 0 && yoffset != o.shown {
		o.flips = true
	}
	if o.flips && yoffset == o.shown {
		return nil
	}
	start := yoffset * o.stride
	if start+o.page > len(o.mapped) {
		start = 0
	}
	o.shown = yoffset
	return o.d.show(unsafe.Pointer(&o.mapped[start]), o.width, o.height, o.stride)
}

// mapFramebuffer maps two pages when the driver allows it, else one.
func (o *Output) mapFramebuffer() error {
	var mode [5]int
	data, err := os.ReadFile("/sys/module/MiSTer_fb/parameters/mode")
	if err != nil {
		return err
	}
	if n, _ := fmt.Sscan(string(data), &mode[0], &mode[1], &mode[2], &mode[3], &mode[4]); n != 5 || mode[2] < 1 || mode[3] < 1 || mode[4] < mode[2]*4 {
		return fmt.Errorf("unexpected framebuffer mode %q", data)
	}
	o.width, o.height, o.stride = mode[2], mode[3], mode[4]
	o.page = o.stride * o.height
	if o.fb, err = os.Open(o.device); err != nil {
		return err
	}
	for _, size := range []int{o.page * 2, o.page} {
		if o.mapped, err = syscall.Mmap(int(o.fb.Fd()), 0, size, syscall.PROT_READ, syscall.MAP_SHARED); err == nil {
			return nil
		}
	}
	o.fb.Close()
	o.fb = nil
	return fmt.Errorf("map framebuffer: %w", err)
}

func (o *Output) unmap() {
	if o.mapped != nil {
		_ = syscall.Munmap(o.mapped)
		o.mapped = nil
	}
	if o.fb != nil {
		o.fb.Close()
		o.fb = nil
	}
	o.shown, o.flips = -1, false
}

// Clear also forgets the framebuffer mapping: the next video may change its mode.
func (o *Output) Clear() {
	o.Backend.Clear()
	o.unmap()
}

func (o *Output) Close() error {
	o.unmap()
	return o.Backend.Close()
}

var _ videoout.Output = (*Output)(nil)
