package ui

import "image"

// Insets reserves additional logical pixels around the user interface.
// Each edge is independent. Zero keeps the original layout.
type Insets struct {
	Left   int `json:"left"`
	Right  int `json:"right"`
	Top    int `json:"top"`
	Bottom int `json:"bottom"`
}

// Bounds returns the foreground viewport, keeping a drawable pixel on small canvases.
func (m Insets) Bounds(w, h int) image.Rectangle {
	x, y := min(max(0, m.Left), w-1), min(max(0, m.Top), h-1)
	return image.Rect(x, y, max(x+1, w-max(0, m.Right)), max(y+1, h-max(0, m.Bottom)))
}
