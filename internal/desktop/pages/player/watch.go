package player

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
)

// WatchPanel is scoped to one video. The composition root observes the chosen
// tab on its regular tick and publishes a completed result for that tab.
type WatchPanel struct {
	ShowComments                 bool
	Result                       *WatchResult
	Covers                       video.Images
	Open                         func(catalog.Entry) error
	Retry                        func(bool)
	page, list                   gui.Element
	cards                        []gui.Element
	relatedScroll, commentScroll *gui.ScrollState
}

type WatchResult struct {
	Videos   []catalog.Summary
	Comments []catalog.Comment
	Error    catalog.Code
}

func (v *View) VisibleCoverIDs() []string {
	p := v.Panel
	if p == nil || p.Result == nil || p.ShowComments || v.theater || v.Fullscreen() || len(p.cards) != len(p.Result.Videos) {
		return nil
	}
	page, list := p.page.Bounds(), p.list.Bounds()
	top, bottom := max(page.Y, list.Y), min(page.Y+page.H, list.Y+list.H)
	if top >= bottom {
		return nil
	}
	var ids []string
	for i, item := range p.Result.Videos {
		card := p.cards[i].Bounds()
		if card.Y < bottom && card.Y+card.H > top && item.CoverID != "" {
			ids = append(ids, item.CoverID)
		}
	}
	return ids
}

func (v *View) realPage(width, height float32, trailing bool) {
	const gap = 22
	content := max(float32(1), width-40)
	playerWidth := content
	rail := min(float32(360), max(290, width/4))
	if trailing {
		playerWidth = content - rail - gap
	}
	playerHeight := min(playerWidth*9/16, max(float32(200), height-80))
	if !trailing && v.Panel != nil {
		playerHeight = max(1, min(playerHeight, height*.55))
		gui.Column().Style(style.Width(width), style.Height(height), style.Align(style.Center)).Children(func() {
			v.player(content, playerHeight, false, true)
			remaining := max(1, height-playerHeight)
			page := gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(remaining), style.Padding(14, 20), style.Gap(14))
			v.Panel.page = page
			page.Children(func() { v.videoInfo(content); v.watchPanel(content, max(200, remaining-28)) })
		})
		return
	}
	page := gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(height),
		style.Padding(6, 20, 20, 20), style.Gap(gap), basic.ContentBackground)
	if v.Panel != nil {
		v.Panel.page = page
	}
	page.Children(func() {
		gui.Row().Style(style.Width(content), style.Gap(gap), style.Align(style.Start)).Children(func() {
			gui.Column().Style(style.Width(playerWidth), style.Gap(14)).Children(func() {
				v.player(playerWidth, playerHeight, false, !trailing)
				v.videoInfo(playerWidth)
			})
			if trailing {
				gui.Column().Style(style.Width(rail), style.Gap(16)).Children(func() {
					available := max(float32(300), height-26)
					gui.DynamicOn(func() bool { return len(v.mount.current.Get().Video.Parts) > 1 }, func(multi bool) {
						panelHeight := available
						if multi {
							partsHeight := min(float32(184), 58+float32(len(v.mount.current.Peek().Video.Parts))*42)
							gui.ScrollView().Style(style.Width(rail), style.Height(partsHeight)).Children(func() { v.parts(rail) })
							panelHeight -= partsHeight + 16
						}
						v.watchPanel(rail, panelHeight)
					})
				})
			}
		})
		if !trailing {
			v.watchPanel(content, max(float32(300), height-60))
		}
	})
}

func (v *View) videoInfo(width float32) {
	current := v.mount.current
	basic.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(style.Width(width),
		basic.PageTitle, style.MaxLines(2)).TooltipTruncated()
	gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
		authorWidth := width - 46
		if v.actions != nil {
			authorWidth -= 190
		}
		type author struct {
			id           int64
			name, avatar string
		}
		gui.DynamicOn(func() author {
			video := current.Get().Video
			return author{video.CreatorID, video.Creator, video.AvatarID}
		}, func(up author) {
			var images creator.Avatars
			if v.Panel != nil {
				images = v.Panel.Covers
			}
			creator.Byline(images, up.name, up.avatar, up.id, v.OpenCreator, authorWidth+46, 36, 10, basic.Headline)
		})
		if v.actions != nil {
			basic.Spacer()
			gui.DynamicOn(func() catalog.VideoID { return current.Get().Video.ID }, func(id catalog.VideoID) { v.actions.SaveButtons(id, current.Peek().Video.Title, false) })
		}
	})
	gui.Show(func() bool { return current.Get().Video.Description != "" }, func() {
		basic.Text("视频详情").Style(basic.Headline)
		basic.Text(func() string { return current.Get().Video.Description }).Key("video-description").Style(style.Width(width), basic.Secondary).Selectable()
	})
}

func (v *View) watchPanel(width, height float32) {
	p := v.Panel
	if p == nil {
		return
	}
	current := v.mount.current
	type panelState struct {
		comments bool
		result   *WatchResult
	}
	gui.Column().Style(style.Width(width), style.Height(height), style.Gap(14)).Children(func() {
		basic.ToolbarGroup().Label("视频侧栏").Children(func() {
			for i, name := range []string{"相关推荐", "评论"} {
				comments := i == 1
				selected := func() bool { return current.Get().comments == comments }
				button := navigation.Tab(name, (width-6)/2, selected)
				v.PlaybackButton(button).OnClick(func() {
					if p.ShowComments == comments {
						return
					}
					p.ShowComments, p.Result = comments, nil
					v.Refresh()
				})
			}
		})
		gui.DynamicOn(func() panelState {
			frame := current.Get()
			return panelState{frame.comments, frame.result}
		}, func(state panelState) {
			p.cards = nil
			p.list = gui.ScrollView().Style(style.Width(width), style.Height(height-50), style.Gap(14))
			// Loading placeholders must not clamp the saved reading position.
			if state.result != nil && state.result.Error == catalog.None {
				scroll := &p.relatedScroll
				if state.comments {
					scroll = &p.commentScroll
				}
				if *scroll == nil {
					*scroll = gui.NewScrollState()
				}
				p.list.TrackScroll(*scroll)
			}
			p.list.Children(func() {
				text := basic.Secondary
				result := state.result
				switch {
				case result == nil:
					basic.LoadingLabel("正在加载…")
				case result.Error != catalog.None:
					var retry func()
					if p.Retry != nil {
						retry = func() {
							if p.Result != result || p.ShowComments != state.comments {
								return
							}
							p.Result = nil
							p.Retry(state.comments)
							v.Refresh()
						}
					}
					feedback.Inline(width, feedback.ContentMessage(result.Error), retry)
				case state.comments:
					if len(result.Comments) == 0 {
						feedback.Inline(width, "暂无评论", nil)
					}
					for _, reply := range result.Comments {
						gui.Column().Style(style.Width(width), style.Gap(7), style.Shrink(0)).Children(func() {
							gui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								creator.Avatar(p.Covers, reply.AvatarID, reply.Author, 25)
								basic.Text(reply.Author).Style(text, style.MaxWidth(width-34), style.SingleLine(true)).TooltipTruncated()
							})
							basic.Text(reply.Message).Style(style.Width(width), basic.Paragraph).Selectable()
							basic.Divider()
						})
					}
				default:
					if len(result.Videos) == 0 {
						feedback.Inline(width, "暂无相关推荐", nil)
					}
					for _, item := range result.Videos {
						v.relatedCard(p, item, width)
					}
				}
			})
		})
	})
}

func (v *View) relatedCard(panel *WatchPanel, item catalog.Summary, width float32) {
	thumb, height := video.CompactSize(width)
	v.actions.Wrap(item, width, height, thumb, func() {
		button := video.Compact(panel.Covers, item, width, panel.Open == nil, v.OpenCreator)
		panel.cards = append(panel.cards, button)
		button.OnClick(func() {
			if err := panel.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(item.ID)}); err != nil {
				v.lastContentError = feedback.ContentCode(err)
				v.Refresh()
			}
		})
	})
}
