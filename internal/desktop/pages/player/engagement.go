package player

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type EngagementState struct {
	Relation              catalog.Relation
	Guest, Busy, Verified bool
	Error                 catalog.Code
	Message               string
}

func engagementError(code catalog.Code) string {
	switch code {
	case catalog.LoginRequired:
		return "请先登录 B 站，再点赞、投币或三连。"
	case catalog.AlreadyLiked:
		return "已经点过赞了。"
	case catalog.NotLiked:
		return "尚未点赞。"
	case catalog.InsufficientCoins:
		return "硬币余额不足。"
	case catalog.OwnVideo:
		return "不能给自己的视频投币。"
	case catalog.CoinLimit:
		return "已达到投币上限。"
	case catalog.AlreadyTripled:
		return "已经三连了。"
	case catalog.Restricted:
		return "此视频暂不支持该操作。"
	default:
		return feedback.ContentMessage(code)
	}
}

func counted(label string, count catalog.Count) string {
	if !count.Known {
		return label
	}
	return label + " · " + format.ShortCount(count.Value)
}

func (v *View) submitEngagement(mount *playerMount, change catalog.EngagementChange) {
	if v.mount != mount || v.Engagement.Busy {
		return
	}
	if err := v.Engage(change); err != nil {
		v.Engagement.Error, v.Engagement.Message = catalog.FailureCode(err), ""
	}
	v.Refresh()
}

func (v *View) engagementFeedback(width float32) {
	mount := v.mount
	gui.Show(func() bool {
		s := mount.current.Get().engagement
		return s.Error != catalog.None || s.Message != ""
	}, func() {
		gui.Row().Style(style.Width(width), style.Align(style.Center), style.Gap(8)).Children(func() {
			basic.Text(func() string {
				s := mount.current.Get().engagement
				return s.Message + engagementError(s.Error)
			}).Key("engagement-feedback").Style(style.MaxWidth(width-100), basic.Body)
			gui.Show(func() bool {
				s := mount.current.Get().engagement
				return !s.Guest && !s.Busy && !s.Verified
			}, func() {
				v.PlaybackButton(basic.Button("重新核对", basic.SecondaryAction)).Style(style.MinWidth(88)).OnClick(func() {
					v.submitEngagement(mount, catalog.EngagementChange{})
				})
			})
		})
	})
}

func (v *View) engagementControls(width float32) {
	mount, dialog := v.mount, v.engagementDialog
	current := mount.current
	gui.Row().Key("video-engagement").Style(style.MaxWidth(width), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
		for _, action := range []catalog.EngagementAction{catalog.Like, catalog.Coin, catalog.Triple} {
			label := func() string {
				frame := current.Get()
				state, stats := frame.engagement, frame.Video.Stats
				switch action {
				case catalog.Like:
					if state.Verified && state.Relation.Liked {
						return counted("已点赞", stats.Likes)
					}
					return counted("点赞", stats.Likes)
				case catalog.Coin:
					if state.Verified && state.Relation.Coins > 0 {
						return counted(fmt.Sprintf("已投 %d 枚", state.Relation.Coins), stats.Coins)
					}
					return counted("投币", stats.Coins)
				default:
					if state.Verified && state.Relation.Tripled() {
						return "已三连"
					}
					return "一键三连"
				}
			}
			selected := func() bool {
				s := current.Get().engagement
				if !s.Verified {
					return false
				}
				switch action {
				case catalog.Like:
					return s.Relation.Liked
				case catalog.Coin:
					return s.Relation.Coins > 0
				default:
					return s.Relation.Tripled()
				}
			}
			button := v.PlaybackButton(basic.Button(label, basic.SecondaryAction)).AccessSelected(selected).
				Style(style.MinWidth(76), basic.Selectable(selected))
			button.Disabled(func() bool {
				s := current.Get().engagement
				return s.Busy || !s.Guest && !s.Verified || s.Verified &&
					(action == catalog.Coin && s.Relation.Coins == 2 || action == catalog.Triple && s.Relation.Tripled())
			})
			if action == catalog.Like {
				button.Tooltip(func() string {
					if current.Get().engagement.Relation.Liked {
						return "取消点赞"
					}
					return "点赞"
				})
			}
			button.OnClick(func() {
				if v.mount != mount || v.Engagement.Busy {
					return
				}
				if v.Engagement.Guest {
					v.Engagement.Error = catalog.LoginRequired
					v.Refresh()
					return
				}
				if !v.Engagement.Verified {
					return
				}
				if action == catalog.Like {
					toggle := catalog.Like
					if v.Engagement.Relation.Liked {
						toggle = catalog.Unlike
					}
					v.submitEngagement(mount, catalog.EngagementChange{Action: toggle})
					return
				}
				if v.Player.State().AwaitingNextVideo {
					v.action(v.Player.Pause)
				}
				button.Focus(gui.FocusOptions{PreventScroll: true})
				v.setMenu(nil)
				dialog.Set(action)
			})
		}
		if fav := current.Peek().Video.Stats.Favorites; fav.Known {
			basic.Text(counted("收藏", fav), basic.Caption, basic.Secondary)
		}
	})
	basic.Dialog(dialog, func(action catalog.EngagementAction, panel gui.Element) {
		remaining := 2 - v.Engagement.Relation.Coins
		heading, warning := "投币", "投币后不可撤销，请选择数量。"
		if action == catalog.Triple {
			heading = "一键三连"
			warning = fmt.Sprintf("点赞、收藏并最多投 %d 枚硬币。投币后不可撤销。", remaining)
			if remaining == 0 {
				warning = "已投满 2 枚硬币，确认点赞并收藏？"
			}
		}
		panel.Label(heading)
		basic.Text(heading).Style(basic.Title)
		basic.Text(warning).Style(style.Width(300), basic.Body)
		gui.Row().Style(style.Width(300), style.Gap(8)).Children(func() {
			basic.Button("取消", basic.SecondaryAction).Style(style.MinWidth(72)).AutoFocus().OnClick(func() { dialog.Set(0) })
			confirm := func(label string, coins int) {
				basic.Button(label, basic.Primary).Style(style.Grow(1), style.MinWidth(92)).OnClick(func() {
					if dialog.Peek() != action {
						return
					}
					dialog.Set(0)
					v.submitEngagement(mount, catalog.EngagementChange{Action: action, Coins: coins})
				})
			}
			if action == catalog.Triple {
				confirm("确认三连", 0)
			} else {
				for n := 1; n <= remaining; n++ {
					confirm(fmt.Sprintf("投 %d 枚", n), n)
				}
			}
		})
	})
}
