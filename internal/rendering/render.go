package rendering

import (
	"mistervision/internal/musicviz"
	"mistervision/internal/ui"
)

// renderScene selects exactly one screen. Browsing screens share footer and
// notice drawing. Media and connection screens supply their own chrome.
func renderScene(c *ui.Canvas, cache *sceneCache, s Scene, anim Animation) []byte {
	return renderSceneWithMusic(c, cache, s, anim, nil, nil)
}

func renderSceneWithMusic(c *ui.Canvas, cache *sceneCache, s Scene, anim Animation, music *musicviz.Renderer, background *wideBackdrop) []byte {
	if cache == nil {
		cache = &sceneCache{}
	}
	c.Typeface = cache.typeface(c.Width, c.Height)
	if s.About.Visible || s.Setup.Kind != SetupHidden {
		// Account and setup instructions need larger body text on a CRT.
		face := *cache.face
		face.bodyHeight = 9
		c.Typeface = &face
	}
	sy := safeY(c.Width, c.Height)
	p := screenPainter{
		canvas: c, cache: cache, scene: s, animation: anim, visualizer: music, background: background,
		width: c.Width, height: c.Height, safeY: sy, bottom: c.Height - 8 - sy,
	}
	switch {
	case s.About.Visible:
		p.about()
	case s.Setup.Kind != SetupHidden:
		p.setup()
	case s.PostPlay != nil:
		p.postPlay(s.PostPlay)
	case s.Content.Detail != nil && s.Content.Detail.Type == "Photo":
		p.photo()
	case s.Video && s.Content.Detail != nil:
		p.videoBackdrop()
	case s.Audio && s.Content.Detail != nil:
		p.music()
	case s.Content.Detail != nil && s.PreviewChapters != nil:
		p.previewBackdrop(p.height * 3 / 4)
		drawChapters(c, s.PreviewChapters, s.Controls)
	case s.Content.Detail != nil && s.PreviewTracks != nil:
		p.previewBackdrop(p.height * 3 / 4)
		drawTrackMenu(c, s.PreviewTracks, s.Controls)
	default:
		var controls [][]controlHint
		switch {
		case s.Content.Detail != nil:
			controls = p.details()
		case s.Root && !s.ListMode:
			controls = p.carousel()
		default:
			controls = p.list()
		}
		p.footer(controls)
	}
	if s.ListJumpLetter != "" {
		p.listJump(s.ListJumpLetter)
	}
	if s.Options != nil {
		p.options(s.Options)
	}
	if s.ExitConfirm {
		p.exitConfirmation()
	}
	return c.Pixels
}
