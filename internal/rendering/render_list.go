package rendering

import (
	"image"
	"math"
	"strings"

	"mistervision/internal/input/control"
	"mistervision/internal/media"
	"mistervision/internal/ui"
)

const (
	listSideWidth     = 215
	listTitleSize     = 18
	listSecondarySize = 16
	returnToPlayer    = "Return to player"
)

// list draws a paginated item list and returns its configured button badges.
func (p *screenPainter) list() [][]controlHint {
	c := p.canvas
	cache := p.cache
	art := p.scene.Artwork
	w, h := p.width, p.height
	sy := p.safeY
	anim := p.animation
	v := &p.scene.Content
	s := p.scene
	live := v.Item() != nil && media.IsLive(*v.Item())
	if live {
		art.Primary = nil
	}
	var controls [][]controlHint
	if s.Root {
		controls = s.homeControls(w)
	} else {
		controls = s.listControls(w)
	}
	top := sy + 21
	if s.Root {
		top += 24 // Leave the shared home status and viewer row unobstructed.
	}
	artBox := image.Rect(w-24-listSideWidth, top, w-24, max(top+1, controlsTop(p.bottom, controls)-12))

	cache.backdrop(c, art, false, s.Background, artBox, func(layer *ui.Canvas) {
		if p.background != nil {
			copy(layer.Pixels, c.Pixels)
		} else if s.Background != nil {
			cache.customBackground(layer, s.Background)
		} else if art.Backdrop != nil {
			drawCRTBackdrop(layer, art.Backdrop, h*3/4, false)
		}
		layer.Image(art.Primary, artBox.Min.X, artBox.Min.Y, artBox.Dx(), artBox.Dy())
	})
	if s.Root {
		p.homeHeader()
	} else {
		p.header(s.title(), p.safeY)
	}
	width := w - 48
	if (!s.Root && !v.FullWidthList) || live || art.Primary != nil {
		width = w - 48 - listSideWidth - 10
	}
	// Borrow a vertical slice of the frame to clip moving rows without an
	// intermediate image or a full-frame copy. Header and footer stay fixed.
	rows := s.listRows(w, h)
	// Preserve the roomier library row pitch. Home shows fewer rows to leave
	// space for its status header without shrinking text or line spacing.
	rowHeight := max(20, min(30, (controlsTop(p.bottom, controls)-16-(sy+21))/VisibleRows(w, h)))
	rowHeight = min(rowHeight, max(20, (controlsTop(p.bottom, controls)-16-top)/rows))
	list := c.Rows(top, min(rows*rowHeight, h-top))
	if item := v.Item(); item != nil {
		_, line := p.listRowText(*item, width, true, live)
		geometry := p.placeListText(line != nil, rowHeight)
		list.Rect(20, int(math.Round(anim.Row*float64(rowHeight))), width+8, geometry.barHeight, 0x0d377c)
	}
	scroll := float64(v.Scroll) + anim.ScrollOffset
	for index := max(0, int(math.Floor(scroll))); index < min(len(v.Page.Items), int(math.Ceil(scroll))+rows); index++ {
		item := v.Page.Items[index]
		y := int(math.Round((float64(index) - scroll) * float64(rowHeight)))
		rowWidth := width
		var markerText string
		switch {
		case live && item.UserData.IsFavorite:
			markerText = "★"
		case s.isNowPlaying(item.ID, v.Start+index):
			markerText = "Now Playing"
		}
		var marker *ui.RasterImage
		if markerText != "" {
			marker = p.textImage(markerText, width, listSecondarySize, 1, titleColor, true)
			if marker != nil {
				rowWidth -= marker.Bounds().Dx() + 8
			}
		}
		title, line := p.listRowText(item, rowWidth, index == v.Selected, live)
		geometry := p.placeListText(line != nil, rowHeight)

		if marker != nil {
			// Use a flat-bottomed glyph to align the title and row marker.
			// The song title's descenders must not move the marker.
			titleBaseline := p.listText("H", 64, listTitleSize, 0xffffff, true).Bounds().Max.Y
			markerBaseline := p.listText("H", 64, listSecondarySize, 0xffffff, true).Bounds().Max.Y
			box := marker.Bounds()
			markerY := y + geometry.titleY + titleBaseline - markerBaseline
			list.Blit(marker, 24+width-box.Dx(), markerY, box.Dx(), box.Dy())
		}
		if title != nil {
			list.Blit(title, 24, y+geometry.titleY, title.Bounds().Dx(), title.Bounds().Dy())
		}
		if line != nil {
			list.Blit(line, 34, y+geometry.subtitleY, line.Bounds().Dx(), line.Bounds().Dy())
		}
	}
	if len(v.Page.Items) == 0 && !v.Loading && v.Error == "" {
		center(c, h/2, "Nothing here", dimColor, 1)
	}
	if live {
		p.channelGuide()
	}
	return controls
}

// isNowPlaying matches the playing occurrence when an album repeats a song.
func (s Scene) isNowPlaying(id string, row int) bool {
	return id != "" && id == s.NowPlayingID && (s.NowPlayingRow == nil || *s.NowPlayingRow == row)
}

// listControls lays out the hints for the current list and input bindings.
func (s Scene) listControls(width int) [][]controlHint {
	var selectItem controlHint
	item := s.Content.Item()
	if item != nil || s.MusicLibraryRoot {
		action := "Select"
		if s.AlbumListening && item != nil && item.Type == "Audio" {
			action = "Play"
			if s.isNowPlaying(item.ID, s.Content.Start+s.Content.Selected) {
				action = returnToPlayer
			}
		}
		selectItem = hint(s.Controls, control.Open, action)
	}
	var shortcuts []controlHint
	if s.ServersAvailable {
		shortcuts = append(shortcuts, hint(s.Controls, control.Down, serversLabel))
	}
	if s.ChannelFavoriteAction != "" {
		shortcuts = append(shortcuts, hint(s.Controls, control.Options, s.ChannelFavoriteAction))
	}
	if s.AlbumListening && s.OptionsAvailable {
		shortcuts = append(shortcuts, hint(s.Controls, control.Select, "Playback"))
	}
	genreLabel := "Genres"
	if s.ClearGenreLabel != "" {
		genreLabel = s.ClearGenreLabel
	}
	if s.GenreShortcut != "" {
		shortcuts = append(shortcuts, hint(s.Controls, s.GenreShortcut, genreLabel))
	}
	if s.MusicShortcut != "" {
		key := control.MusicBrowse
		if s.Controls.Name(key) == "" {
			key = control.Options
		}
		shortcuts = append(shortcuts, hint(s.Controls, key, s.MusicShortcut))
	}
	back := "Back"
	if s.AlbumListening {
		back = "Stop & back"
	}
	if s.Content.Error != "" || s.SelectionError != "" {
		shortcuts = append(shortcuts, hint(s.Controls, control.Retry, "Retry"))
	}
	backHint := hint(s.Controls, control.Back, back)
	navigation := []controlHint{backHint, selectItem}
	widths := s.footerControlWidths()
	rows := widths.rows(width, append(shortcuts, navigation...))
	if len(rows) > 1 && selectItem.key != "" && backHint.key != "" {
		// Keep Back and Select together below the contextual shortcuts.
		return widths.rows(width, shortcuts, navigation)
	}
	return rows
}

// listTextPlacement fixes each line's baseline independently of a row's letters.
type listTextPlacement struct{ titleY, subtitleY, barHeight int }

// placeListText uses a capital and descender as the shared font band. Titles
// without descenders retain that space instead of moving their subtitle upward.
// Full label images preserve accents and glyph bottoms at every raster density.
func (p *screenPainter) placeListText(hasSubtitle bool, rowHeight int) listTextPlacement {
	title := p.listText("Ag", 64, listTitleSize, 0xffffff, true).Bounds()
	line := p.listText("Ag", 64, listSecondarySize, 0xffffff, false).Bounds()
	if !hasSubtitle {
		return listTextPlacement{titleY: 3 - title.Min.Y, barHeight: rowHeight - 2}
	}
	const gap = 2
	content := title.Dy() + gap + line.Dy()
	padding := max(1, (rowHeight-2-content)/2)
	return listTextPlacement{
		titleY:    padding - title.Min.Y,
		subtitleY: padding + title.Dy() + gap - line.Min.Y,
		barHeight: content + 2*padding,
	}
}

// listRowText uses the same type sizes and metadata treatment in every home
// and library list. Keep font padding so placement can use stable baselines.
func (p *screenPainter) listRowText(item media.Item, width int, selected, live bool) (*ui.RasterImage, *ui.RasterImage) {
	color := uint32(dimColor)
	if selected {
		color = 0xffffff
	}
	title := p.textImage(itemTitle(item), width, listTitleSize, 1, color, true)
	s, col := subtitle(item)
	if p.scene.Content.Identity[0] == "library-albums" && item.Type == "MusicAlbum" {
		artist := item.AlbumArtist
		if artist == "" {
			artist = strings.Join(item.Artists, ", ")
		}
		if artist != "" {
			if s != "" {
				artist += " · " + s
			}
			s = artist
		}
	}
	if p.scene.Root {
		s = ""
		if item.LibraryCount != nil {
			s = libraryCountText(item, *item.LibraryCount)
		}
	}
	if live {
		current, _ := media.CurrentNext(p.scene.Guide[item.ID], p.scene.Now)
		s = "No guide information"
		if current != nil {
			s = current.Title
		}
	}
	if p.scene.Content.Continue {
		s, col = continueSubtitle(item), titleColor
	}
	const indent = 10
	line := p.textImage(s, width-indent, listSecondarySize, 1, col, false)
	return title, line
}
