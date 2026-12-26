package desktop

import (
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/design/basic"
)

// Each explicit submission should get feedback, even for the same input.
func navigationToast(err error) {
	const id = "toast-navigation"
	c := gui.Current()
	if err == nil {
		c.CloseToast(id)
		return
	}
	c.AddToast(gui.Toast{ID: id, Title: feedback.ContentMessage(feedback.ContentCode(err))})
}

// Follow state transitions once. A refresh, layout change or automatic retry
// must not restart a dismissed toast or repeat its accessibility announcement.
func (v *Client) setupToasts(c *gui.Context) {
	basic.ToastViewport(func() float32 {
		if v.presentation.Get().pane.tab == playerTab {
			return 140
		}
		return 22
	}, nil)
	type notice struct {
		text           string
		inline         bool
		delay, timeout time.Duration
	}
	watch := func(id string, message func(clientPresentation) notice) {
		gui.Watch(func() notice { return message(v.presentation.Get()) }, func(n, prev notice) {
			c.CloseToast(id)
			if n.text == "" || n.inline || n.text == prev.text {
				return
			}
			toast := gui.Toast{ID: id, Title: n.text, Timeout: n.timeout}
			if n.delay == 0 {
				c.AddToast(toast)
				return
			}
			gui.OnCleanup(c.After(n.delay, func() { c.AddToast(toast) }))
		})
	}
	watch("toast-content", func(s clientPresentation) notice {
		return notice{text: feedback.ContentMessage(s.Error)}
	})
	watch("toast-account", func(s clientPresentation) notice {
		if s.paneNotice {
			return notice{text: "账号面板已收起，但取消登录未完成，请在账号页检查。"}
		}
		if s.AccountError != account.None {
			return notice{text: accountMessage(s.AccountError), inline: s.pane.tab == accountTab}
		}
		return notice{}
	})
	watch("toast-player", func(s clientPresentation) notice {
		if s.suspendFail {
			return notice{text: "暂停尚未确认，播放器保持可见。"}
		}
		return notice{}
	})
	watch("toast-transition", func(s clientPresentation) notice {
		if s.Closing {
			if s.keep || s.AccountPhase == account.SaveFailed {
				return notice{}
			}
			return notice{text: "正在关闭应用，请等待当前操作完成。", delay: 400 * time.Millisecond, timeout: -1}
		}
		if s.Switching {
			return notice{text: "正在切换视频，请稍候。", delay: 400 * time.Millisecond, timeout: -1}
		}
		return notice{}
	})
}
