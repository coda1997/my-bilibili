package player

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/playback"
)

func (v *View) status(frame playerPresentation, width float32) {
	state := frame.State
	live := state.Video.IsLive()
	messageStyle := style.Of(basic.OnMedia, basic.Status)
	errorStyle := basic.MediaError
	gui.Column().Key("player-status").Style(style.Position(style.Absolute), style.Left(18), style.Top(18),
		style.Width(max(float32(1), width-36)), style.Gap(7), style.Align(style.Start)).Children(func() {
		if state.Closing {
			basic.Text(v.words("Closing…", "正在关闭播放…")).Key("closing-state").Style(messageStyle)
		} else {
			if frame.real && !frame.presented {
				messageStyle = style.Of(basic.Hint, basic.Status)
			}
			switch state.DetailPhase {
			case app.DetailInitial:
				msg := v.words("Preparing video…", "正在准备视频…")
				if live {
					msg = "正在准备直播间…"
				}
				basic.Text(msg).Key("detail-state").Style(messageStyle)
			case app.DetailLoading:
				msg := v.words("Loading video details…", "正在加载视频详情…")
				if live {
					msg = "正在加载直播间…"
				}
				basic.Text(msg).Key("detail-state").Style(messageStyle)
			}
			if state.ResolvingPart != "" {
				message := v.words("Loading playback address for "+partTitle(state, state.ResolvingPart), "正在加载播放地址…")
				if live {
					message = "正在获取直播流…"
					switch {
					case state.SelectedLine != "" && state.SelectedLine != state.PlaybackLine:
						message = "正在切换线路…"
					case state.SelectedQuality != "" && state.SelectedQuality != state.PlaybackQuality:
						message = "正在切换画质…"
					case state.Reconnecting:
						message = fmt.Sprintf("正在重新连接直播（第 %d/3 次）…", state.ReconnectAttempt)
					}
				} else if v.RealContent && state.ResolvingPart == state.PlaybackPart && state.SelectedQuality != state.PlaybackQuality {
					message = "正在切换画质…"
				}
				basic.Text(message).Key("resolving-part").Style(messageStyle)
			} else if live && state.Reconnecting {
				basic.Text(fmt.Sprintf("直播连接断开，正在重连（第 %d/3 次）…", state.ReconnectAttempt)).Key("live-reconnecting").Style(messageStyle)
			}
			if state.Playback.State == playback.Loading || frame.real && !frame.presented && state.Playback.State == playback.Playing {
				basic.Text(v.words("Loading…", "正在加载画面…")).Key("loading-state").Style(messageStyle)
			}
			if state.Resuming {
				basic.Text(v.words("Restoring playback position…", "正在恢复播放进度…")).Key("resume-state").Style(messageStyle)
			}
			if state.AwaitingNextVideo {
				basic.Text("即将播放推荐视频 · 按空格取消").Key("next-video").Style(basic.Hint, basic.Status)
			}
			if live && state.DetailPhase == app.DetailReady && state.Video.Live != nil && state.Video.Live.Status != catalog.LiveStreaming {
				bannerText := "主播暂未开播"
				if state.Video.Live.Status == catalog.LiveRound {
					bannerText = "当前为轮播状态，暂不支持轮播流"
				}
				gui.Column().Key("live-state-banner").Style(style.Gap(8), style.Padding(12), basic.MediaErrorBackground).Children(func() {
					basic.Text(bannerText).Style(basic.OnMedia, basic.Headline)
					basic.Button("刷新状态", basic.SecondaryAction).Key("live-refresh-status").
						Disabled(Closed(state) || state.ResolvingPart != "").OnClick(v.RefreshLive)
				})
			}
		}
		liveStopped := live && state.DetailPhase == app.DetailReady && state.Video.Live != nil && state.Video.Live.Status != catalog.LiveStreaming
		hasPlaybackError := state.Playback.State == playback.Failed || state.PlaybackRetryError != catalog.None || state.ResumeError != catalog.None || state.ReconnectExhausted
		if live && state.Reconnecting {
			hasPlaybackError = false
		}
		if state.DetailPhase == app.DetailFailed || hasPlaybackError || state.SelectionError != catalog.None && !liveStopped || frame.actionError != playback.NoError || frame.contentError != catalog.None {
			gui.Column().Key("player-errors").Style(style.Gap(7), style.Padding(10), basic.MediaErrorBackground).Children(func() {
				if state.DetailPhase == app.DetailFailed {
					message := v.words("Could not load video details · "+string(state.DetailError), "视频详情加载未完成。"+feedback.ContentMessage(state.DetailError))
					if live {
						message = "直播间信息加载未完成。" + feedback.ContentMessage(state.DetailError)
					}
					basic.Text(message).Style(errorStyle)
					basic.Button(v.words("Retry details", "重试详情"), basic.SecondaryAction).Key("retry-detail").
						Disabled(Closed(state)).OnClick(func() { v.action(v.Player.RetryDetail) })
				}
				if state.SelectionError != catalog.None && !liveStopped {
					message := v.words("Could not select "+partTitle(state, state.SelectedPart), "播放选择未完成。"+feedback.ContentMessage(state.SelectionError))
					basic.Text(message).Style(basic.Body, errorStyle)
					basic.Button(v.words("Retry selection", "重试选择"), basic.SecondaryAction).Key("retry-selection").
						Disabled(!partsReady(state) || state.ResolvingPart != "").OnClick(func() { v.action(v.Player.RetrySelection) })
				}
				if hasPlaybackError {
					if state.ReconnectExhausted {
						basic.Text("直播流连接已断开（已自动重连 3 次）。").Key("live-reconnect-exhausted").Style(errorStyle)
					} else if state.Playback.State == playback.Failed || state.PlaybackRetryError != catalog.None {
						message := v.words("Playback failed · "+string(state.Playback.Error), playbackMessage(state.Playback.Error))
						if state.PlaybackRetryError != catalog.None {
							message = v.words("Could not reload playback · "+string(state.PlaybackRetryError), "重新加载播放未完成。"+feedback.ContentMessage(state.PlaybackRetryError))
						}
						basic.Text(message).Style(errorStyle)
					}
					if state.ResumeError != catalog.None {
						basic.Text(v.words("Could not restore playback position", "播放进度恢复未完成，播放保持暂停。")).Key("resume-error").Style(errorStyle)
					}
					gui.Row().Style(style.Gap(8)).Children(func() {
						retryLabel := v.words("Retry playback", "重试播放")
						if live {
							retryLabel = "重新连接"
						}
						basic.Button(retryLabel, basic.SecondaryAction).Key("retry-playback").
							Disabled(!partsReady(state) || state.ResolvingPart != "" || state.PlaybackPart == "").OnClick(func() { v.action(v.Player.RetryPlayback) })
						if live {
							basic.Button("刷新直播间", basic.SecondaryAction).Key("live-refresh-error").
								Disabled(Closed(state) || state.ResolvingPart != "").OnClick(v.RefreshLive)
						}
					})
				}
				if frame.actionError != playback.NoError {
					basic.Text(v.words("Action unavailable · "+string(frame.actionError), playbackMessage(frame.actionError))).Style(errorStyle)
				}
				if frame.contentError != catalog.None {
					basic.Text(feedback.ContentMessage(frame.contentError)).Style(errorStyle)
				}
			})
		}
	})
}

func (v *View) danmakuStatus(frame playerPresentation, width float32) {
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
		message += "。" + feedback.ContentMessage(code)
	}
	gui.Column().Key("client-danmaku-status").Style(style.Width(width), style.PaddingTop(2), style.Gap(6)).Children(func() {
		basic.Divider()
		gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
			basic.Text(message).Key(key).Style(style.Width(0), style.Grow(1), basic.Caption)
			retry := basic.Action(basic.MediaRetry).Key("client-retry-danmaku").Label("重试弹幕").Disabled(Closed(frame.State) || !frame.retryDanmaku)
			retry.Children(func() {
				basic.Icon(basic.RefreshIcon, 14, basic.PrimaryInk)
				basic.Text("重试").Style(basic.Emphasis)
			})
			retry.OnClick(func() {
				if v.RetryDanmaku != nil {
					v.lastDanmakuError = feedback.ContentCode(v.RetryDanmaku())
					v.clearClick()
					v.active()
					v.Refresh()
				}
			})
		})
	})
}

func playbackMessage(code playback.ErrorCode) string {
	switch code {
	case playback.Invalid:
		return "当前无法执行此播放操作。"
	case playback.Unsupported:
		return "暂不支持当前媒体格式。"
	case playback.Canceled:
		return "播放操作已取消。"
	case playback.Timeout:
		return "播放加载超时，请重试。"
	case playback.IsClosed:
		return "播放已关闭。"
	default:
		return "播放暂时不可用，请重试。"
	}
}
