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

func shortCount(count catalog.Count) string {
	if count.Known {
		return format.ShortCount(count.Value)
	}
	return ""
}

func counted(label, count string) string {
	if count == "" {
		return label
	}
	return label + " · " + count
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

func (v *View) copyVideoLink(mount *playerMount) {
	if v.mount != mount {
		return
	}
	state := v.Player.State()
	if !partsReady(state) {
		return
	}
	// A pending or failed selection can leave the previous part playing.
	part := state.PlaybackPart
	if part == "" {
		part = state.SelectedPart
	}
	page := 0
	for i, p := range state.Video.Parts {
		if p.ID == part {
			page = i + 1
			break
		}
	}
	notify := func(err error) {
		if v.mount != mount || Closed(v.Player.State()) {
			return
		}
		message := "已复制视频链接"
		if err != nil {
			message = "复制视频链接失败，请重试"
		}
		mount.window.AddToast(gui.Toast{ID: "toast-video-link", Title: message})
	}
	link, err := catalog.VideoURL(state.Video.ID, page)
	if err != nil {
		notify(err)
		return
	}
	mount.window.WriteClipboardThen(link, notify)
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
		bind := func(action catalog.EngagementAction, button gui.Element) {
			v.PlaybackButton(button).Disabled(func() bool {
				s := current.Get().engagement
				return s.Busy || !s.Guest && !s.Verified || s.Verified &&
					(action == catalog.Coin && s.Relation.Coins == 2 || action == catalog.Triple && s.Relation.Tripled())
			})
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
		relation := func() catalog.Relation {
			if s := current.Get().engagement; s.Verified {
				return s.Relation
			}
			return catalog.Relation{}
		}
		likes := func() string { return shortCount(current.Get().Video.Stats.Likes) }
		liked := func() bool { return relation().Liked }
		bind(catalog.Like, basic.ReactionButton(basic.LikeIcon, likes, liked).Label(func() string {
			if liked() {
				return counted("已点赞", likes())
			}
			return counted("点赞", likes())
		}).Tooltip(func() string {
			if liked() {
				return "取消点赞"
			}
			return "点赞"
		}))
		coins := func() string { return shortCount(current.Get().Video.Stats.Coins) }
		coinLabel := func() string {
			switch relation().Coins {
			case 1:
				return "已投 1 枚"
			case 2:
				return "已投满 2 枚"
			default:
				return "投币"
			}
		}
		bind(catalog.Coin, basic.ReactionButton(basic.CoinIcon, coins, func() bool { return relation().Coins > 0 }).
			Label(func() string { return counted(coinLabel(), coins()) }).Tooltip(coinLabel))
		tripled := func() bool { return relation().Tripled() }
		tripleLabel := func() string {
			if tripled() {
				return "已三连"
			}
			return "一键三连"
		}
		bind(catalog.Triple, basic.ReactionButton(basic.TripleIcon, nil, tripled).Label(tripleLabel).Tooltip(tripleLabel))
		v.PlaybackButton(basic.ReactionButton(basic.ShareIcon, nil, nil)).Label("复制视频链接").Tooltip("复制视频链接").
			Disabled(func() bool { return Closed(current.Get().State) }).OnClick(func() { v.copyVideoLink(mount) })
		if fav := current.Peek().Video.Stats.Favorites; fav.Known {
			basic.Text(counted("收藏", shortCount(fav)), basic.Caption, basic.Secondary)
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
