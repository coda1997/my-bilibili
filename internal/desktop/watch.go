package desktop

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
)

// WatchPanel is scoped to one video. The composition root observes the chosen
// tab on its regular tick and publishes a completed result for that tab.
type WatchPanel struct {
	ShowComments                 bool
	Result                       *WatchResult
	Covers                       cardRenderer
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

func (v *View) visibleWatchCovers() []string {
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
		style.Padding(6, 20, 20, 20), style.Gap(gap), style.Background(style.Palette.Background))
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
	gui.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(style.Width(width),
		controls.PageTitle, style.MaxLines(2)).TooltipTruncated()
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
			var images cardRenderer
			if v.Panel != nil {
				images = v.Panel.Covers
			}
			creatorAction(up.name, up.id, v.OpenCreator, false, func() {
				gui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					creatorAvatar(images, up.avatar, up.name, 36)
					gui.Text(up.name).Style(style.MaxWidth(max(authorWidth, 1)), style.SingleLine(true), style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text)).TooltipTruncated()
				})
			})
		})
		if v.actions != nil {
			gui.Box().Style(style.Grow(1))
			gui.DynamicOn(func() catalog.VideoID { return current.Get().Video.ID }, func(id catalog.VideoID) { v.actions.saveButtons(id, current.Peek().Video.Title, false) })
		}
	})
	gui.Show(func() bool { return current.Get().Video.Description != "" }, func() {
		gui.Text("视频详情").Style(style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
		gui.Text(func() string { return current.Get().Video.Description }).Key("video-description").Style(style.Width(width), style.FontSize(13), style.TextColor(secondaryInk)).Selectable()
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
		controls.ToolbarGroup().FocusGroup(gui.Horizontal).Label("视频侧栏").Children(func() {
			for i, name := range []string{"相关推荐", "评论"} {
				comments := i == 1
				selected := func() bool { return current.Get().comments == comments }
				button := gui.ButtonBase().Role(gui.RoleTab).Label(name).AccessSelected(selected).Style(style.Width((width-6)/2), controls.Segment(selected))
				button.Children(func() { gui.Text(name).Style(style.FontSize(13), style.TextColor(style.Palette.Text)) })
				v.playbackButton(button).OnClick(func() {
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
				text := style.Of(style.FontSize(13), style.TextColor(secondaryInk))
				result := state.result
				switch {
				case result == nil:
					controls.LoadingLabel("正在加载…")
				case result.Error != catalog.None:
					gui.Text(contentMessage(result.Error)).Style(text, style.Width(width))
					if p.Retry != nil {
						gui.Button("重新加载").Style(style.Height(32)).OnClick(func() {
							p.Retry(state.comments)
							p.Result = nil
							v.Refresh()
						})
					}
				case state.comments:
					if len(result.Comments) == 0 {
						gui.Text("暂无评论").Style(text)
					}
					for _, reply := range result.Comments {
						gui.Column().Style(style.Width(width), style.Gap(7), style.Shrink(0)).Children(func() {
							gui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								creatorAvatar(p.Covers, reply.AvatarID, reply.Author, 25)
								gui.Text(reply.Author).Style(text, style.MaxWidth(width-34), style.SingleLine(true)).TooltipTruncated()
							})
							gui.Text(reply.Message).Style(style.Width(width), style.FixedLineHeight(21), style.FontSize(14), style.TextColor(style.Palette.Text)).Selectable()
							gui.Divider()
						})
					}
				default:
					if len(result.Videos) == 0 {
						gui.Text("暂无相关推荐").Style(text)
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
	thumb := min(float32(185), width*.43)
	height := max(74, thumb*9/16)
	caption := width - thumb - 10
	cardWithSave(v.actions, item, width, height, thumb, func() {
		button := gui.ButtonBase().Key("related-"+string(item.ID)).Label(fmt.Sprintf("%s · %s", item.Title, item.Creator)).Description(controls.Clock(item.Duration)).Disabled(panel.Open == nil).
			Style(style.Width(width), style.Height(height), style.Shrink(0), style.Gap(10), style.Radius(9), style.Align(style.Center), controls.BrowseInteraction)
		panel.cards = append(panel.cards, button)
		button.Children(func() {
			videoThumbnail(gui.Current(), panel.Covers, item, thumb, thumb*9/16, controls.Progress{})
			gui.Column().Style(style.Width(caption), style.Gap(6)).Children(func() {
				gui.Text(item.Title).Style(style.Width(caption), controls.VideoTitle, style.FontSize(13)).TooltipTruncated()
				by := item.Creator
				if item.Views > 0 {
					by += " · " + controls.ViewCount(item.Views)
				}
				gui.Text(by).Style(style.Width(caption), style.SingleLine(true), controls.Caption).TooltipTruncated()
			})
		})
		button.OnClick(func() {
			if err := panel.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(item.ID)}); err != nil {
				v.lastContentError = contentCode(err)
				v.Refresh()
			}
		})
	})
}
