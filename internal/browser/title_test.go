package browser

import (
	"testing"
	"time"

	"mistervision/internal/rendering"
	"mistervision/internal/videoout"
)

func TestStartupNoticeWaitsForBrowsingAndExpires(t *testing.T) {
	s := testSession(t)
	s.startupNotices = []string{"Custom background unavailable. Using normal artwork."}
	title := "Custom CRT"
	s.config.Title = &title
	now := time.Now()
	s.setup.Kind = rendering.SetupApproval
	s.updateForFrame(now)
	s.setup.Kind = rendering.SetupHidden
	s.model.Current().Loading = true
	s.updateForFrame(now)
	if len(s.startupNotices) == 0 || s.message.Text != "" {
		t.Fatal("notice consumed during sign-in or page loading")
	}

	s.model.Current().Loading = false
	s.preview.itemID = "previous"
	s.prepareScene(now)
	if s.preview.itemID != "previous" || len(s.startupNotices) != 1 {
		t.Fatal("preparing a scene changed preview or startup state")
	}
	s.updateForFrame(now)
	scene := s.prepareScene(now)
	if s.preview.itemID != "" || len(s.startupNotices) != 0 || scene.Message.Text == "" || scene.Title == nil || *scene.Title != title {
		t.Fatal("ready screen did not clear the preview and receive the notice and title")
	}
	s.updateForFrame(now.Add(time.Second))
	if !s.message.Until.Equal(now.Add(4 * time.Second)) {
		t.Fatal("repeated frame changed the notice duration")
	}
}

type noticeTestOutput struct{ videoout.Output }

func (noticeTestOutput) FrameInterval(bool) time.Duration { return time.Second / 60 }
func (noticeTestOutput) Present(videoout.Frame) error     { return nil }

func TestSettingsNoticesQueueWithoutReplacingActiveMessage(t *testing.T) {
	s := testSession(t)
	now := time.Now()
	s.startupNotices = []string{"First settings warning", "Check music configuration and assets. Music backgrounds are off."}
	s.message = browserMessage{MessagePresentation: rendering.MessagePresentation{Text: "Active message", Until: now.Add(time.Hour)}}
	s.updateForFrame(now)
	if s.message.Text != "Active message" || len(s.startupNotices) != 2 {
		t.Fatal("warning replaced active message")
	}
	for remaining := 1; remaining >= 0; remaining-- {
		s.updateForFrame(s.message.Until)
		if len(s.startupNotices) != remaining || s.message.Header != "Settings" {
			t.Fatal("warnings were not consumed separately")
		}
	}
}
