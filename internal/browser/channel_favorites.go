package browser

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"mistervision/internal/diagnostics"
	"mistervision/internal/media"
	"mistervision/internal/rendering"
)

const (
	addChannelFavorite    = "Add favorite"
	removeChannelFavorite = "Remove favorite"
	savingChannelFavorite = "Saving..."
	titleChannelFavorite  = "Channel favorite"
	messageFavoriteFailed = "Could not save this favorite."
	messageLineupFailed   = "Favorite saved. Reopen Live TV to refresh the channel order."
)

type channelFavoriteChange struct {
	cancel   context.CancelFunc
	id       string
	favorite bool
}

func (s *browserSession) cancelChannelFavorite() {
	if s.channelFavorite != nil {
		s.channelFavorite.cancel()
		s.channelFavorite = nil
	}
}

func (s *browserSession) channelFavoriteAction() string {
	v := s.model.Current()
	item := v.Item()
	if _, ok := s.client.(media.LiveChannelFavorites); !ok || v.Location.Kind != "livetv" ||
		v.Detail != nil || item == nil || !media.IsLive(*item) || v.Loading || s.model.Notice != "" {
		return ""
	}
	if s.channelFavorite != nil {
		return savingChannelFavorite
	}
	if item.UserData.IsFavorite {
		return removeChannelFavorite
	}
	return addChannelFavorite
}

func (s *browserSession) toggleChannelFavorite() bool {
	if s.channelFavorite != nil {
		return false
	}
	client := s.client.(media.LiveChannelFavorites)
	item := s.model.Current().Item()
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	change := &channelFavoriteChange{cancel: cancel, id: item.ID, favorite: !item.UserData.IsFavorite}
	s.channelFavorite = change
	go func() {
		result := channelFavoriteResult{change: change}
		result.err = client.SetChannelFavorite(ctx, change.id, change.favorite)
		if result.err == nil {
			result.lineup, result.refreshErr = client.RefreshLiveChannels(ctx)
		}
		s.send(s.ctx, result)
	}()
	return true
}

type channelFavoriteResult struct {
	change     *channelFavoriteChange
	lineup     []media.Item
	err        error
	refreshErr error
}

func (r channelFavoriteResult) apply(s *browserSession) bool {
	if s.channelFavorite != r.change {
		return false
	}
	s.cancelChannelFavorite()
	v := s.model.Current()
	if v.Detail != nil && media.IsLive(*v.Detail) && len(s.model.Stack) > 1 {
		// Tuning can begin while a favorite saves. Refresh the channel list
		// underneath playback and leave the active decoder alone.
		v = &s.model.Stack[len(s.model.Stack)-2]
	}
	if v.Location.Kind != "livetv" || v.Detail != nil {
		return false
	}
	s.config.Diagnostics.Record("browser.channel-favorite", slog.Bool("favorite", r.change.favorite),
		slog.Bool("saved", r.err == nil), slog.String("error_kind", diagnostics.ErrorKind(r.err)),
		slog.String("refresh_error_kind", diagnostics.ErrorKind(r.refreshErr)))
	if r.err != nil {
		s.showChannelFavoriteMessage(requestFailure(messageFavoriteFailed, r.err))
		return true
	}

	if r.refreshErr != nil {
		// Keep the current page usable when the reordered lineup could not load.
		items := slices.Clone(v.Page.Items)
		for i := range items {
			if items[i].ID == r.change.id {
				items[i].UserData.IsFavorite = r.change.favorite
				break
			}
		}
		v.Page.Items = items
		s.showChannelFavoriteMessage(messageLineupFailed)
		return true
	}
	selectedID := r.change.id
	if item := v.Item(); item != nil {
		selectedID = item.ID
	}
	index := slices.IndexFunc(r.lineup, func(item media.Item) bool { return item.ID == selectedID })
	if index < 0 {
		index = min(v.Start+v.Selected, max(0, len(r.lineup)-1))
	}
	v.Page = media.Page{}
	v.Target = index
	start := index / PageSize * PageSize
	v.PendingStart = start
	v.Loading, v.fetching, v.prefetchFailed = false, false, false
	v.Error, v.serverUnavailable = "", false
	v.retainPage(start, channelPage(r.lineup, start), index, s.model.rowsFor(v))
	if v != s.model.Current() {
		return false
	}
	s.requests.cancel()
	s.model.Generation++
	s.listJump.reset()
	s.loadSelection()
	s.load(s.model.Prefetch())
	return true
}

func (s *browserSession) showChannelFavoriteMessage(message string) {
	s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{
		Header: titleChannelFavorite, Text: message, Until: time.Now().Add(6 * time.Second),
	}}
}

// channelPage keeps guide requests bounded while paging a full channel lineup.
func channelPage(lineup []media.Item, start int) media.Page {
	total := len(lineup)
	start = min(max(0, start), total)
	end := min(start+PageSize, total)
	return media.Page{Items: lineup[start:end:end], TotalRecordCount: &total}
}
