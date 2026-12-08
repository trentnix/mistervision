//go:build !linux || !arm

package jellyfin

import "image"

func runTrickplayDecode(decode func() (image.Image, error)) (image.Image, error) {
	return decode()
}
