package rendering

import (
	"image"

	"mistervision/internal/input/control"
	"mistervision/internal/ui"
)

// ChapterCard is one entry in the strip. An empty name leaves the slot vacant.
type ChapterCard struct {
	Name       string
	StartTicks int64
	Current    bool
	Thumbnail  *image.RGBA
	Loading    bool
}

// ChapterStrip presents the focused chapter between its two neighbors.
type ChapterStrip struct {
	Cards [3]ChapterCard
}

// drawChapters returns the top of the strip so video status can sit above it.
func drawChapters(c *ui.Canvas, strip *ChapterStrip, labels control.Labels) int {
	w, h := c.Width, c.Height
	bottom := h - 8 - safeY(w, h)
	rows := controlRows(w, []controlHint{hint(labels, control.Back, "Back"), hint(labels, control.Open, "Select")})
	labelY := controlsTop(bottom, rows) - 24
	imageHeight := min(h/4, max(1, labelY-31))
	imageY := labelY - imageHeight - 6
	top := max(0, imageY-27)
	c.Shade(0, top, w, h-top, 224)

	body, heading, detail := *c, *c, *c
	if face, ok := c.Typeface.(*browsingTypeface); ok {
		regular, bold, smaller := *face, *face, *face
		regular.bodyHeight, bold.bodyHeight, smaller.bodyHeight = 10, 11, 9
		bold.bold = true
		body.Typeface, heading.Typeface, detail.Typeface = &regular, &bold, &smaller
	}
	center(&heading, top+7, "Chapters", titleColor, 1)
	width := min(576, w-64)
	gap := 10
	side := (width - 2*gap) * 31 / 100
	focused := width - 2*(side+gap)
	left := (w - width) / 2
	for slot, card := range strip.Cards {
		cardWidth := side
		if slot == 1 {
			cardWidth = focused
		}
		if card.Name != "" {
			drawChapterCard(c, &body, &detail, card, left, imageY, cardWidth, imageHeight, labelY, slot == 1)
		}
		left += cardWidth + gap
	}
	drawControls(c, bottom, rows)
	return top
}

func drawChapterCard(c, body, detail *ui.Canvas, card ChapterCard, x, y, w, h, labelY int, focused bool) {
	color := uint32(0xffffff)
	if focused {
		c.Rect(x-3, y-2, w+6, h+4, titleColor)
		color = titleColor
	}
	// Blit retains the destination alpha. An opaque matte makes the image
	// readable over video and preserves letterboxing inside the card.
	c.Rect(x, y, w, h, 0x131a25)
	if card.Thumbnail != nil {
		c.Image(card.Thumbnail, x, y, w, h)
	} else {
		message := "No preview"
		if card.Loading {
			message = "Loading..."
		}
		centerChapterText(detail, x, y+h/2-4, w, message, dimColor)
	}
	centerChapterText(body, x, labelY, w, card.Name, color)
	position := runtime(card.StartTicks)
	if card.Current {
		position += " · Current"
	}
	centerChapterText(detail, x, labelY+12, w, position, dimColor)
}

func centerChapterText(c *ui.Canvas, left, y, width int, text string, color uint32) {
	x := left + max(0, width-c.MeasureText(text, 1))/2
	c.Text(x, y, text, color, left+width)
}
