package desktop

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/desktop/controls"
	"my-bilibili/internal/history"
)

var dismissToastIcon = glyph("M6 6 18 18 M6 18 18 6")

func (v *Client) toastRow(t gui.ToastParts) {
	ink := style.Palette.Text
	t.Root.Key(t.ID).Material(glass.Glass{Tint: style.Palette.Surface.Alpha(.78)}).Style(controls.Fade, controls.Panel, style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(12),
		style.MaxWidth(520), style.Padding(10, 10, 10, 16), style.Radius(14),
		style.TextColor(ink),
		style.Shadow(style.BoxShadow{Y: 4, Blur: 16, Color: style.RGBA(0, 0, 0, .18)}))
	gui.Column().Style(style.Gap(3)).Children(func() {
		gui.Text(t.Title).Style(style.FontSize(14), style.FontWeight(style.Medium))
		if t.Description != "" {
			gui.Text(t.Description).Style(style.FontSize(13), style.TextColor(secondaryInk))
		}
	})
	button := style.Of(style.Height(30), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(9),
		style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if t.Action != "" {
		action := t.ActionButton().Key(t.ID + "-action")
		if t.ID == "toast-history" {
			action.Disabled(func() bool { return v.presentation.Get().HistoryBusy })
		}
		action.Style(button, style.PaddingX(10), style.Background(controls.Selection)).Children(func() {
			gui.Text(t.Action).Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
		})
	}
	t.CloseButton().Label("关闭提示").Key(t.ID+"-dismiss").Style(button, style.Width(30)).Children(func() {
		gui.Icon(dismissToastIcon).Style(style.Size(16), style.TextColor(ink))
	})
}

// Each explicit submission should get feedback, even for the same input.
func navigationToast(err error) {
	const id = "toast-navigation"
	c := gui.Current()
	if err == nil {
		c.CloseToast(id)
		return
	}
	c.AddToast(gui.Toast{ID: id, Title: contentMessage(contentCode(err))})
}

// Follow state transitions once. A refresh, layout change or automatic retry
// must not restart a dismissed toast or repeat its accessibility announcement.
func (v *Client) setupToasts(c *gui.Context) {
	gui.ToastViewportBase(func(column gui.Element) {
		column.Style(style.AlignSelf(style.Center), style.Align(style.Center), style.MarginTop(style.AutoMargin), style.Dynamic(func() style.Attr {
			if v.presentation.Get().pane.tab == playerTab {
				return style.MarginBottom(140)
			}
			return style.MarginBottom(22)
		}), style.Gap(8))
	}, v.toastRow)
	type notice struct {
		text, description string
		inline, retry     bool
		delay, timeout    time.Duration
	}
	watch := func(id string, message func(clientPresentation) notice) {
		gui.Watch(func() notice { return message(v.presentation.Get()) }, func(n, prev notice) {
			c.CloseToast(id)
			if n.text == "" || n.inline || n.text == prev.text {
				return
			}
			toast := gui.Toast{ID: id, Title: n.text, Description: n.description, Timeout: n.timeout}
			if n.retry {
				toast.Action, toast.OnAction = "立即重试", v.retryHistory
			}
			if n.delay == 0 {
				c.AddToast(toast)
				return
			}
			gui.OnCleanup(c.After(n.delay, func() { c.AddToast(toast) }))
		})
	}
	watch("toast-content", func(s clientPresentation) notice {
		return notice{text: contentMessage(s.Error)}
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
			if s.keep || s.HistoryPhase == history.Failed || s.AccountPhase == account.SaveFailed {
				return notice{}
			}
			return notice{text: "正在关闭应用，请等待当前操作完成。", delay: 400 * time.Millisecond, timeout: -1}
		}
		if s.Switching {
			return notice{text: "正在切换视频，请稍候。", delay: 400 * time.Millisecond, timeout: -1}
		}
		return notice{}
	})
	watch("toast-history", func(s clientPresentation) notice {
		n := notice{text: historyMessage(s.ClientStatus), inline: s.pane.tab == historyTab, timeout: 8 * time.Second}
		if s.HistoryError == history.InUse && !s.HistoryDirty {
			// Let the first automatic retry resolve short overlaps silently.
			n.delay = 1500 * time.Millisecond
			n.description = "播放进度暂时无法保存，正在自动重试"
			n.retry = v.History != nil
		}
		return n
	})
}

func (v *Client) retryHistory() {
	if !v.status().Closing && v.History != nil {
		v.History.RetryInUse()
		// Publish Loading before the next tick can report the same failure.
		v.Refresh()
	}
}
