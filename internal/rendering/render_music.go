package rendering

import (
	"image"
	"strings"

	"mistervision/internal/input/control"
	"mistervision/internal/musicviz"
	"mistervision/internal/ui"
)

// music draws the current track, elapsed time, and optional controls.
func (p *screenPainter) music() {
	c := p.canvas
	art := p.scene.Artwork
	w, h := p.width, p.height
	sy := p.safeY
	bottom := p.bottom
	v := &p.scene.Content
	s := p.scene

	progressY := bottom - 3
	info := p.musicInfo()
	duration := s.Playback.DurationTicks
	if duration <= 0 {
		duration = v.Detail.RunTimeTicks
	}
	timingText := runtime(s.Playback.PositionTicks)
	if duration > 0 {
		timingText += " / " + runtime(duration)
	}
	timing := p.musicLabel(timingText)
	// Use the font's fixed rows and full glyph rasters. Descenders and
	// missing metadata must not move the song title or the artwork.
	band := p.listText("Ag", 64, musicInfoSize, 0xffffff, true).Bounds()
	rowPitch := band.Dy() + musicInfoGap
	timingY := progressY - 8 - band.Max.Y
	infoY := timingY - len(info)*rowPitch
	artworkBottom := infoY + band.Min.Y - 6 - musicArtworkGap
	// Only transient background feedback needs a header strip.
	labelY := sy + 10
	labelBottom := labelY + 12
	headerBottom := 0
	if s.MusicLabel || s.MusicMessage != "" {
		headerBottom = labelBottom
		if s.MusicMessage != "" {
			headerBottom += 12
		}
	}
	foreground := art.Primary
	if s.Music != nil && p.visualizer != nil {
		visualTop, visualBottom := sy+28, artworkBottom
		if s.MusicIndex >= 0 {
			switch s.Music.Config.Backgrounds[s.MusicIndex].Type {
			case "none":
				if foreground == nil {
					foreground = art.Backdrop
				}
			case "eq-bars":
				foreground = nil
				// Keep the segment grid in its initial position when the label disappears.
				visualTop = max(h/8-h/20, labelBottom)
				// Give the bars more travel while keeping the baseline clear of the caption.
				visualBottom = min(min(h*3/5, artworkBottom)+h/10, infoY+band.Min.Y-4)
			case "spinning":
				foreground = nil
			}
		}
		s.MusicFrame.VisualBounds = image.Rect(24, visualTop, w-24, max(visualTop+1, visualBottom))
		rw, rh := c.RasterSize()
		if p.background != nil {
			p.background.drawMusic(c, p.visualizer, s.Music, s.MusicIndex, s.MusicFrame, art.Backdrop, headerBottom)
		} else if rw != w || rh != h {
			if p.cache.musicCanvas == nil {
				p.cache.musicCanvas = ui.New(w, h)
			}
			clear(p.cache.musicCanvas.Pixels)
			p.visualizer.Draw(p.cache.musicCanvas, s.Music, s.MusicIndex, s.MusicFrame)
			c.CopyRows(p.cache.musicCanvas, 0, 0)
		} else {
			p.visualizer.Draw(c, s.Music, s.MusicIndex, s.MusicFrame)
		}
		if s.MusicIndex == musicviz.ArtworkBackground && art.Backdrop != nil && p.background == nil {
			p.cache.customBackground(c, art.Backdrop)
		}
		if p.background == nil {
			c.Shade(0, 0, w, headerBottom, 155)
		}
	}
	if s.MusicLabel && s.Music != nil {
		title := musicBackdropLabel(v.Detail.Artists, v.Detail.Album)
		if s.MusicIndex >= 0 {
			title = s.Music.Config.Backgrounds[s.MusicIndex].Name
		}
		c.Text(24, labelY, truncate(title, w-48, 1), titleColor, w-24)
	}
	if s.MusicMessage != "" {
		c.Text(24, labelY+12, truncate(s.MusicMessage, w-48, 1), dimColor, w-24)
	}
	if foreground != nil {
		c.Image(foreground, 24, sy+28, w-48, max(1, artworkBottom-(sy+28)))
	}
	for row, line := range info {
		if line != nil {
			box := line.Bounds()
			c.Blit(line, 24, infoY+row*rowPitch, box.Dx(), box.Dy())
		}
	}
	box := timing.Bounds()
	c.Blit(timing, w-24-box.Dx(), timingY, box.Dx(), box.Dy())
	c.Rect(24, progressY, w-48, 3, 0x303030)
	if duration > 0 {
		c.Rect(24, progressY, int(min(s.Playback.PositionTicks, duration)*int64(w-48)/duration), 3, titleColor)
	}
	if s.Playback.ControlsVisible {
		p.musicControls()
	}
	drawTransportIndicator(c, s.Playback.Transport, s.Playback.TransportOpacity, 0)
	if s.Notice != "" {
		drawNotice(c, "", s.Notice, -1, 6)
	}
}

// musicControls draws the button mappings over the completed playback frame.
func (p *screenPainter) musicControls() {
	s, c := p.scene, p.canvas
	back := "Stop"
	if s.BackToAlbum {
		back = "Album"
	}
	var actions []controlHint
	if s.OptionsAvailable {
		actions = append(actions, hint(s.Controls, control.Select, "Playback"))
	}
	if s.Music != nil {
		actions = append(actions, hint(s.Controls, control.Options, "Background"))
	}
	actions = append(actions, hint(s.Controls, control.Back, back), playPauseHint(s.Controls, s.Playback.Paused))
	rows := controlRows(p.width, []controlHint{
		hint(s.Controls, control.Previous, "-10s"), hint(s.Controls, control.Next, "+10s"),
		hint(s.Controls, control.TrackPrevious, "Previous"), hint(s.Controls, control.TrackNext, "Next"),
	}, actions)
	top := controlsTop(p.bottom, rows) - 3
	c.Shade(0, top, p.width, p.height-top, 210)
	drawControls(c, p.bottom, rows)
}

// musicBackdropLabel identifies the server artwork without exposing a preset name.
func musicBackdropLabel(artists []string, album string) string {
	if name := strings.TrimSpace(strings.Join(artists, ", ")); name != "" {
		return name
	}
	if name := strings.TrimSpace(album); name != "" {
		return name
	}
	return "Background"
}

const (
	musicInfoSize   = 16
	musicInfoGap    = 4
	musicArtworkGap = 34
)

// musicInfo keeps a fixed row for the artist, song, and album. A missing
// field has no label and does not change the other rows' positions.
func (p *screenPainter) musicInfo() [3]*ui.RasterImage {
	item := p.scene.Content.Detail
	return [3]*ui.RasterImage{
		p.musicLabel(strings.Join(item.Artists, ", ")),
		p.musicLabel(`"` + item.Name + `"`),
		p.musicLabel(item.Album),
	}
}

func (p *screenPainter) musicLabel(text string) *ui.RasterImage {
	return p.headingText(text, p.width-48, musicInfoSize, 1, 0xffffff)
}
