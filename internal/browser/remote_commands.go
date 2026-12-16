package browser

import (
	"time"

	"mistervision/internal/media"
	"mistervision/internal/remote"
	"mistervision/internal/rendering"
)

// handleRemote operates on media state directly. It never synthesizes a select
// button, so About, track pickers, and hidden overlays cannot consume commands.
func (s *browserSession) handleRemote(cmd remote.Command) bool {
	if s.confirmExit || s.model.ExitConfirm || s.about.Updating || !s.update.exitAt.IsZero() {
		return false
	}
	now := time.Now()
	switch cmd.Kind {
	case remote.Message:
		s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: cmd.Header, Text: cmd.Text, Until: now.Add(8 * time.Second)}}
	case remote.Play:
		if s.watched.busy {
			return false // Do not race an explicit watched change with new progress reports.
		}
		s.options.close()
		s.watched.close()
		return s.requestRemotePlay(cmd)
	case remote.Stop:
		if s.postPlay.visible {
			s.leavePostPlay(false)
		}
		if s.options.visible && s.playbackOwner() != playbackIdle {
			s.options.close()
		}
		s.stopPlayback()
	case remote.Pause, remote.Resume, remote.TogglePause:
		paused := cmd.Kind == remote.Pause
		if cmd.Kind == remote.TogglePause {
			paused = !s.wantsPause()
		}
		return s.setPaused(paused, now)
	case remote.Seek:
		if !s.decoderReadyForInput() {
			return false
		}
		if cmd.Position != nil {
			s.chapters.visible = false
			s.controller.SeekTo(*cmd.Position, now)
		}
	case remote.Next, remote.Previous:
		direction := 1
		if cmd.Kind == remote.Previous {
			direction = -1
		}
		if !s.changeTrack(direction) {
			return false
		}
		s.options.close()
	case remote.Repeat, remote.Shuffle:
		if s.waitingForLocalQueue() {
			return s.deferQueueCommand(cmd, nil)
		}
		if s.options.busy {
			s.options.close()
		}
		if !s.playbackQueue.active {
			return false
		}
		if cmd.Kind == remote.Repeat {
			s.playbackQueue.queue.SetRepeat(cmd.Repeat)
		} else {
			s.playbackQueue.queue.SetShuffle(cmd.Shuffled)
		}
		s.publishRemoteQueue()
	default:
		return false
	}
	return true
}

func (s *browserSession) remoteNotice(message string) {
	s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Header: titleRemotePlayback, Text: message, Until: time.Now().Add(8 * time.Second)}}
}

// applyQueueItems installs resolved remote commands in playback order.
func (s *browserSession) applyQueueItems(cmd remote.Command, items []media.Item) bool {
	if len(items) == 0 {
		return false
	}
	q := &s.playbackQueue
	appendQueue := cmd.PlayMode == remote.PlayNext || cmd.PlayMode == remote.PlayLast
	if appendQueue && s.waitingForLocalQueue() {
		return s.deferQueueCommand(cmd, items)
	}
	// A command received after Stop starts a new queue, even if its
	// predecessor's decoder has not yet reported completion.
	appendToActive := appendQueue && q.active && (q.switching || !s.controller.stoppedByUser)
	if len(items) > queueItemLimit || appendToActive && q.queue.Len()+len(items) > queueItemLimit {
		s.remoteNotice(messageQueueLimit)
		return false
	}
	if appendToActive {
		q.queue.Append(q.remember(items), cmd.PlayMode == remote.PlayNext)
		s.publishRemoteQueue()
		return true
	}
	if q.albumList {
		s.reopenAlbumPlayer(s.controller.item)
	}
	canReuse := q.active && s.decoderReadyForInput() && cmd.PlayMode == remote.PlayNow && cmd.Position == nil && len(items) > 1
	q.replace(items, cmd.StartIndex)
	q.paused = false
	if cmd.PlayMode == remote.PlayShuffle {
		q.queue.ShuffleAll()
	}
	if canReuse && q.queue.Current().ID == s.controller.item.ID {
		s.publishRemoteQueue()
		return true
	}
	s.startSelectedQueueItem(cmd.Position)
	return true
}
