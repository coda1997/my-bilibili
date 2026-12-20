package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

func (v *View) status(frame playerPresentation, width float32) {
	state := frame.State
	messageStyle := style.Of(style.TextColor(style.RGB(245, 245, 248)), style.FontSize(15))
	errorStyle := style.TextColor(style.RGB(255, 230, 238))
	gui.Column().Key("player-status").Style(style.Position(style.Absolute), style.Left(18), style.Top(18),
		style.Width(max(float32(1), width-36)), style.Gap(7)).Children(func() {
		if state.Closing {
			gui.Text(v.words("Closing…", "正在关闭播放…")).Key("closing-state").Style(messageStyle)
		} else {
			if v.actions != nil && (state.DetailPhase == app.DetailInitial || state.DetailPhase == app.DetailLoading) {
				v.actions.openingPreview(width-36, style.RGB(245, 245, 248))
			}
			switch state.DetailPhase {
			case app.DetailInitial:
				gui.Text(v.words("Preparing video…", "正在准备视频…")).Key("detail-state").Style(messageStyle)
			case app.DetailLoading:
				gui.Text(v.words("Loading video details…", "正在加载视频详情…")).Key("detail-state").Style(messageStyle)
			}
			if state.ResolvingPart != "" {
				message := v.words("Loading playback address for "+partTitle(state, state.ResolvingPart), "正在加载播放地址…")
				if v.RealContent && state.ResolvingPart == state.PlaybackPart && state.SelectedQuality != state.PlaybackQuality {
					message = "正在切换画质…"
				}
				gui.Text(message).Key("resolving-part").Style(messageStyle)
			}
			if state.Playback.State == playback.Loading {
				gui.Text(v.words("Loading…", "正在加载画面…")).Key("loading-state").Style(messageStyle)
			}
			if state.Resuming {
				gui.Text(v.words("Restoring playback position…", "正在恢复播放进度…")).Key("resume-state").Style(messageStyle)
			}
		}
		if state.DetailPhase == app.DetailFailed || state.Playback.State == playback.Failed || state.SelectionError != catalog.None || state.PlaybackRetryError != catalog.None || state.ResumeError != catalog.None || frame.actionError != playback.NoError || frame.contentError != catalog.None {
			gui.Column().Key("player-errors").Style(style.Gap(7), style.Padding(10), style.Background(style.RGB(44, 30, 38))).Children(func() {
				if state.DetailPhase == app.DetailFailed {
					message := v.words("Could not load video details · "+string(state.DetailError), "视频详情加载未完成。"+contentMessage(state.DetailError))
					gui.Text(message).Style(errorStyle)
					gui.Button(v.words("Retry details", "重试详情")).Key("retry-detail").Style(style.Height(32)).
						Disabled(closed(state)).OnClick(func() { v.action(v.Player.RetryDetail) })
				}
				if state.SelectionError != catalog.None {
					message := v.words("Could not select "+partTitle(state, state.SelectedPart), "播放选择未完成。"+contentMessage(state.SelectionError))
					gui.Text(message).Style(style.FontSize(13), errorStyle)
					gui.Button(v.words("Retry selection", "重试选择")).Key("retry-selection").Style(style.Height(32)).
						Disabled(!partsReady(state) || state.ResolvingPart != "").OnClick(func() { v.action(v.Player.RetrySelection) })
				}
				if state.Playback.State == playback.Failed || state.PlaybackRetryError != catalog.None || state.ResumeError != catalog.None {
					if state.Playback.State == playback.Failed || state.PlaybackRetryError != catalog.None {
						message := v.words("Playback failed · "+string(state.Playback.Error), playbackMessage(state.Playback.Error))
						if state.PlaybackRetryError != catalog.None {
							message = v.words("Could not reload playback · "+string(state.PlaybackRetryError), "重新加载播放未完成。"+contentMessage(state.PlaybackRetryError))
						}
						gui.Text(message).Style(errorStyle)
					}
					if state.ResumeError != catalog.None {
						gui.Text(v.words("Could not restore playback position", "播放进度恢复未完成，播放保持暂停。")).Key("resume-error").Style(errorStyle)
					}
					gui.Button(v.words("Retry playback", "重试播放")).Key("retry-playback").Style(style.Height(32)).
						Disabled(!partsReady(state) || state.ResolvingPart != "" || state.PlaybackPart == "").OnClick(func() { v.action(v.Player.RetryPlayback) })
				}
				if frame.actionError != playback.NoError {
					gui.Text(v.words("Action unavailable · "+string(frame.actionError), playbackMessage(frame.actionError))).Style(errorStyle)
				}
				if frame.contentError != catalog.None {
					gui.Text(contentMessage(frame.contentError)).Style(errorStyle)
				}
			})
		}
	})
}

func (v *View) danmakuStatus(frame playerPresentation) {
	if frame.danmakuError == catalog.None && frame.prefetchError == catalog.None {
		return
	}
	key, message, code := "client-danmaku-prefetch-error", "弹幕预加载未完成", frame.prefetchError
	if frame.danmakuError != catalog.None {
		key, message, code = "client-danmaku-error", "当前弹幕加载未完成", frame.danmakuError
	}
	if frame.danmakuActionError != catalog.None {
		key, message, code = "client-danmaku-action-error", "弹幕重试未完成", frame.danmakuActionError
	}
	switch code {
	case catalog.InvalidResponse:
		message += "，返回的数据格式异常。"
	case catalog.Unavailable:
		message += "，请稍后重试。"
	default:
		message += "。" + contentMessage(code)
	}
	gui.Column().Key("client-danmaku-status").Style(style.Width(240), style.PaddingTop(2), style.Gap(8)).Children(func() {
		gui.Divider()
		gui.Row().Style(style.Width(240), style.Gap(10), style.Align(style.Center)).Children(func() {
			gui.Text(message).Key(key).Style(style.Width(130), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			gui.Box().Style(style.Grow(1))
			retry := gui.ButtonBase().Key("client-retry-danmaku").Label("重试弹幕").Disabled(closed(frame.State) || !frame.retryDanmaku).
				Style(style.Size(68, 28), style.Radius(14), style.Gap(5), style.Background(style.RGBA(255, 255, 255, .15)),
					style.Hover(style.Background(style.RGBA(255, 255, 255, .22))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .30))))
			retry.Children(func() {
				gui.Icon(refreshIcon).Style(style.Size(14), style.TextColor(style.Palette.Text))
				gui.Text("重试").Style(style.FontSize(13), style.FontWeight(style.Medium))
			})
			retry.OnClick(func() {
				if v.RetryDanmaku != nil {
					v.lastDanmakuError = contentCode(v.RetryDanmaku())
					v.clearClick()
					v.active()
					v.Refresh()
				}
			})
		})
	})
}
