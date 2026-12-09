package rendering

import (
	"slices"

	"mistervision/internal/input/control"
	"mistervision/internal/ui"
)

// controlHint pairs a physical input badge with a short action description.
// The renderer receives resolved names and never reads controller configuration.
type controlHint struct{ key, description string }

func hint(labels control.Labels, action control.Action, description string) controlHint {
	return controlHint{labels.Name(action), description}
}

// pairedHint shares one badge between related directions and omits unbound keys.
func pairedHint(labels control.Labels, first, second control.Action, description string) controlHint {
	a, b := labels.Name(first), labels.Name(second)
	if a == "" {
		a = b
	} else if b != "" && b != a {
		a += "/" + b
	}
	return controlHint{a, description}
}

// homeControls sets the shared hint order for the carousel and the library list.
func (s Scene) homeControls(width int) [][]controlHint {
	view := "List"
	if s.ListMode {
		view = "Carousel"
	}
	labels := s.Controls
	var hints []controlHint
	if s.ServersAvailable {
		hints = append(hints, hint(labels, control.Down, serversLabel))
	}
	hints = append(hints, hint(labels, control.Select, view), hint(labels, control.About, "About"))
	if s.Content.Error != "" || s.SelectionError != "" {
		hints = append(hints, hint(labels, control.Retry, "Retry"))
	}
	hints = append(hints, hint(labels, control.Back, "Exit"))
	if s.Content.Item() != nil {
		hints = append(hints, hint(labels, control.Open, "Select"))
	}
	return controlRows(width, hints)
}

func playPauseHint(labels control.Labels, paused bool) controlHint {
	action := "Pause"
	if paused {
		action = "Play"
	}
	return hint(labels, control.Open, action)
}

const (
	controlRowHeight   = 20
	controlBottomInset = 5
)

// controlsTop returns the top edge of the first row's button badges.
func controlsTop(bottom int, rows [][]controlHint) int {
	return bottom - controlBottomInset - max(0, len(rows)-1)*controlRowHeight - 3
}

// controlWidths reserves the same description width for labels that share a slot.
type controlWidths map[string]int

func (widths controlWidths) descriptionWidth(description string) int {
	return max(textWidth(description, 1), widths[description])
}

func (h controlHint) width() int { return controlWidths(nil).hintWidth(h) }

func (widths controlWidths) hintWidth(h controlHint) int {
	return textWidth(h.key, 1) + 12 + 8 + widths.descriptionWidth(h.description)
}

func controlRows(width int, groups ...[]controlHint) [][]controlHint {
	return controlWidths(nil).rows(width, groups...)
}

// controlRowsWithTrailingPair moves the penultimate hint down with the last
// when a row wraps one action, as long as the paired bindings are present.
func controlRowsWithTrailingPair(width int, hints []controlHint) [][]controlHint {
	rows := controlRows(width, hints)
	if len(rows) > 1 && len(rows[len(rows)-1]) == 1 {
		start := len(hints) - 2
		pair := hints[start:]
		if pair[0].key != "" && pair[1].key != "" {
			return controlRows(width, hints[:start], pair)
		}
	}
	return rows
}

// rows keeps related actions together and wraps long custom labels. Unbound
// actions take up no space.
func (widths controlWidths) rows(width int, groups ...[]controlHint) [][]controlHint {
	var rows [][]controlHint
	for _, group := range groups {
		var row []controlHint
		used := 0
		for _, h := range group {
			if h.key == "" {
				continue
			}
			h.key = truncate(h.key, max(8, width-48-20-widths.descriptionWidth(h.description)), 1)
			size := widths.hintWidth(h)
			if len(row) > 0 && used+20+size > width-48 {
				rows = append(rows, row)
				row = nil
				used = 0
			}
			if len(row) > 0 {
				used += 20
			}
			row = append(row, h)
			used += size
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	return rows
}

// drawControls aligns badges and descriptions on each baseline. The final row
// sits above bottom by controlBottomInset for clearance at the lower screen edge.
func drawControls(c *ui.Canvas, bottom int, rows [][]controlHint) {
	controlWidths(nil).draw(c, bottom, rows)
}

// draw leaves room for hidden hints so the visible badges keep their positions.
func (widths controlWidths) draw(c *ui.Canvas, bottom int, rows [][]controlHint, hidden ...string) {
	bottom -= controlBottomInset
	for i, row := range rows {
		width := max(0, len(row)-1) * 20
		for _, h := range row {
			width += widths.hintWidth(h)
		}
		x, y := (c.Width-width)/2, bottom-(len(rows)-1-i)*controlRowHeight
		for _, h := range row {
			if !slices.Contains(hidden, h.description) {
				drawControlHint(c, x, y, h)
			}
			x += widths.hintWidth(h) + 20
		}
	}
}

// drawControlHint draws one badge and action using the same baseline everywhere.
func drawControlHint(c *ui.Canvas, x, y int, h controlHint) {
	badge := textWidth(h.key, 1) + 12
	c.Rect(x, y-3, badge, 14, 0x606060)
	c.Rect(x+1, y-2, badge-2, 12, 0x282828)
	c.BitmapText(x+6, y, h.key, titleColor, c.Width-24)
	c.BitmapText(x+badge+8, y, h.description, 0xd0d0d0, c.Width-24)
}
