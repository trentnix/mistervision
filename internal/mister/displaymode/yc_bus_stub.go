//go:build !linux || !arm || !cgo

package displaymode

import "errors"

func readVideoInfo() (videoInfo, error) {
	return videoInfo{}, errors.New("Y/C programming requires Linux with cgo")
}

func sendYC(ycParams) error { return errors.New("Y/C programming requires Linux with cgo") }
