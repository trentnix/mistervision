//go:build linux && arm

package jellyfin

import (
	"image"
	"runtime"

	"golang.org/x/sys/unix"
)

// runTrickplayDecode leaves CPU time for the native video decoder on MiSTer.
// Linux nice values are per-thread. Go retires the locked thread when its
// goroutine returns, keeping the changed priority out of the runtime pool.
func runTrickplayDecode(decode func() (image.Image, error)) (image.Image, error) {
	var im image.Image
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		if err = unix.Setpriority(unix.PRIO_PROCESS, 0, 15); err != nil {
			runtime.UnlockOSThread()
			return
		}
		im, err = decode()
	}()
	<-done
	return im, err
}
