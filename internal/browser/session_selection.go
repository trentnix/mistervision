package browser

import (
	"context"
	"errors"
	"log/slog"

	"mistervision/internal/media"
	"mistervision/internal/playback"
)

// selectionState owns the selected metadata, images, and request lifetime.
type selectionState struct {
	cancel          context.CancelFunc
	generation      int
	key, err        string
	current         selectionData
	loader          *selectionLoader
	coverPending    bool
	backdropPending bool // Audio detail backdrop has not returned, including a missing-image result.
}

// visible returns the artwork ready to display. A music backdrop can become
// either the background or the cover fallback. Wait for the cover lookup to
// settle before showing the backdrop in either position.
func (s *selectionState) visible() selectionData {
	data := s.current
	if s.coverPending {
		data.artwork.Backdrop = nil
	}
	return data
}

// loadSelection follows the selected item and view type. An unchanged selection
// reuses current work. A new selection publishes cached metadata and images immediately
// and rejects later updates from the previous selection by generation.
func (s *browserSession) loadSelection() {
	s.prepareMusicGenres()
	s.loadLibraryCounts()
	item := s.model.Current().Item()
	key := ""
	root := len(s.model.Stack) == 1
	detail := s.model.Current().Detail != nil
	postPlay := s.postPlay.visible && s.postPlay.sequence.next != nil
	if !s.controller.running && !s.postPlay.visible {
		s.loadChapters(s.model.Current().Detail, nil)
	}
	if postPlay {
		item = &s.postPlay.sequence.next.item
		root, detail = false, true
	}
	if item != nil {
		key = item.ID
		if root {
			key = "root:" + key
		}
		if detail {
			key = "detail:" + key
		}
		if postPlay {
			key = "post-play:" + key
		}
	}
	if key == s.selection.key {
		return
	}
	s.selection.key = key
	s.selection.cancel()
	s.selection.generation++
	s.selection.current = selectionData{}
	s.selection.backdropPending = false
	s.selection.coverPending = false
	s.selection.err = ""
	if item == nil || item.Type == "MusicGenre" || s.client == nil {
		return
	}
	if item.ID == continueID {
		s.seedHomeArtwork()
	}
	s.selection.current = s.selection.loader.snapshot(*item, root)
	musicDetail := !root && detail && item.Type == "Audio"
	if musicDetail && item.AlbumID != "" {
		s.selection.current.artwork.Primary = s.selection.loader.cachedAlbumCover(*item)
	}
	s.selection.coverPending = musicDetail && s.selection.current.artwork.Primary == nil
	s.selection.backdropPending = musicDetail && s.selection.current.artwork.Backdrop == nil
	if item.ID == continueID && s.home.err != nil {
		s.selection.err = messageContinueIncomplete
	}
	s.startSelectionLoad(*item, root, detail, postPlay, "")
}

func (s *browserSession) startSelectionLoad(selected media.Item, root, detail, postPlay bool, versionSourceID string) {
	generation := s.selection.generation
	work, stop := context.WithCancel(s.ctx)
	s.selection.cancel = stop
	loader, client := s.selection.loader, s.client
	player := s.driver.config
	go loader.load(work, selected, root, detail, func(update selectionUpdate) {
		result := selectionResult{generation: generation, update: update}
		if update.kind == selectionDetails {
			result.versionSourceID = versionSourceID
		}
		if !postPlay && update.kind == selectionDetails && update.err == nil &&
			update.detail.ID == selected.ID && isVideoPreview(update.detail) {
			if tracks, versions, err := playback.ResolvePreviewOptions(client, player, *update.detail); err == nil {
				result.tracks = &tracks
				result.versions = versions
			}
		}
		s.send(work, result)
	})
}

func (s *browserSession) handleSelection(r selectionResult) bool {
	if r.generation != s.selection.generation {
		return false
	}
	if errors.Is(r.update.err, media.ErrUnauthorized) {
		s.requireSignIn(r.update.err)
		return true
	}
	if r.versionSourceID != "" {
		return s.applyPreviewVersion(r)
	}
	if r.update.kind == selectionDetails && r.update.err == nil {
		target := s.model.Current().Detail
		if s.postPlay.visible && s.postPlay.sequence.next != nil {
			target = &s.postPlay.sequence.next.item
		}
		if target == nil || r.update.detail == nil || target.ID != r.update.detail.ID {
			return false
		}
	}
	backdropResolved := r.update.kind == selectionArtwork && r.update.art.kind == "Backdrop" && s.selection.backdropPending
	coverResolved := r.update.kind == selectionArtwork && r.update.art.kind == "Primary" && s.selection.coverPending
	if coverResolved {
		s.selection.coverPending = false
	}
	if backdropResolved {
		s.selection.backdropPending = false
	}
	if r.update.err != nil && r.update.kind == selectionArtwork {
		// Covers and backdrops are optional. A carousel can request the same
		// missing image as a child screen, so surfacing every failure makes the
		// error appear to follow navigation. Keep diagnostics without a banner.
		s.config.Diagnostics.Record("browser.artwork", slog.String("kind", r.update.art.kind), slog.Bool("failed", true))
		if r.update.art.kind != "Photo" {
			return backdropResolved || coverResolved
		}
	}
	if r.update.err != nil {
		switch r.update.kind {
		case selectionDetails:
			s.selection.err = messageDetailsFailed
			if isVideoPreview(s.model.Current().Detail) {
				s.previewTracks().message = messagePreviewTracksUnavailable
			}
		default:
			s.selection.err = messagePhotoFailed
		}
	} else {
		switch r.update.kind {
		case selectionArtwork:
			applyArtwork(&s.selection.current.artwork, r.update.art)
		case selectionDetails:
			if s.postPlay.visible && s.postPlay.sequence.next != nil {
				s.postPlay.sequence.next.item = *r.update.detail
			} else {
				s.model.Current().Detail = r.update.detail
				if isVideoPreview(r.update.detail) {
					preview := s.previewTracks()
					if r.tracks == nil {
						preview.message = messagePreviewTracksUnavailable
					} else {
						preview.setTracks(*r.tracks, r.versions...)
					}
				}
			}
		}
	}

	return true
}
