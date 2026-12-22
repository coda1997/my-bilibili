package player

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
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
	pageScroll                   *gui.ScrollState
	opening                      video.Opening
	panelSize                    gui.Size
	Restore                      RelatedPosition
}

// RelatedPosition belongs to the previous visit. Retain offsets and identity,
// never the retired view, result set or bitmaps.
type RelatedPosition struct {
	Focus        catalog.VideoID
	index        int
	pageY, listY float32
	size         gui.Size
}

func (p *WatchPanel) Opening() video.Opening { return p.opening }

func (p *WatchPanel) Position() RelatedPosition {
	if p.opening.Card.ID == "" || p.Result == nil || p.relatedScroll == nil || p.pageScroll == nil {
		return RelatedPosition{}
	}
	for i, item := range p.Result.Videos {
		if item.ID == p.opening.Card.ID {
			return RelatedPosition{Focus: item.ID, index: i, pageY: p.pageScroll.Y(), listY: p.relatedScroll.Y(), size: p.panelSize}
		}
	}
	return RelatedPosition{}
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

// Use the same slots before and after the playback session mounts.
type watchLayout struct {
	picture func(width, height float32)
	info    func(width float32)
	panel   func(width, height float32)
}

func (layout watchLayout) render(width, height float32, trailing bool) gui.Element {
	const gap = 22
	content := max(float32(1), width-40)
	playerWidth := content
	rail := min(float32(360), max(290, width/4))
	if trailing {
		playerWidth = content - rail - gap
	}
	playerHeight := min(playerWidth*9/16, max(float32(200), height-80))
	if !trailing && layout.panel != nil {
		playerHeight = max(1, min(playerHeight, height*.55))
		var page gui.Element
		gui.Column().Style(style.Width(width), style.Height(height), style.Align(style.Center)).Children(func() {
			layout.picture(content, playerHeight)
			remaining := max(1, height-playerHeight)
			page = gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(remaining), style.Padding(14, 20), style.Gap(14))
			page.Children(func() {
				layout.info(content)
				layout.panel(content, max(200, remaining-28))
			})
		})
		return page
	}
	page := gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(height),
		style.Padding(6, 20, 20, 20), style.Gap(gap), basic.ContentBackground)
	page.Children(func() {
		gui.Row().Style(style.Width(content), style.Gap(gap), style.Align(style.Start)).Children(func() {
			gui.Column().Style(style.Width(playerWidth), style.Gap(14)).Children(func() {
				layout.picture(playerWidth, playerHeight)
				layout.info(playerWidth)
			})
			if trailing {
				gui.Column().Style(style.Width(rail), style.Gap(16)).Children(func() {
					layout.panel(rail, max(300, height-26))
				})
			}
		})
	})
	return page
}

func (v *View) realPage(width, height float32, trailing bool) {
	current := v.mount.current
	layout := watchLayout{
		picture: func(w, h float32) { v.player(w, h, false, !trailing) },
		info: func(w float32) {
			gui.DynamicOn(func() bool { return current.Get().DetailPhase == app.DetailReady }, func(ready bool) {
				if ready {
					v.videoInfo(w)
				} else {
					openingInfo(v.opening, w)
				}
			})
		},
	}
	if v.Panel != nil || trailing {
		layout.panel = func(w, h float32) {
			gui.DynamicOn(func() int {
				frame := current.Get()
				if frame.DetailPhase != app.DetailReady {
					return -1
				}
				return len(frame.Video.Parts)
			}, func(parts int) {
				if parts < 0 {
					openingPanel(w, h)
					return
				}
				available := h
				if trailing && parts > 1 {
					partsHeight := min(float32(184), 58+float32(parts)*42)
					gui.ScrollView().Style(style.Width(w), style.Height(partsHeight)).Children(func() { v.parts(w) })
					available -= partsHeight + 16
				}
				v.watchPanel(w, available)
			})
		}
	}
	if v.Panel != nil {
		v.Panel.pageScroll = gui.NewScrollState()
	}
	page := layout.render(width, height, trailing)
	if v.Panel != nil {
		v.Panel.page = page
		page.TrackScroll(v.Panel.pageScroll)
		panel := v.Panel
		if panel.Restore.Focus != "" {
			gui.Watch(panel.pageScroll.Y, func(y, _ float32) {
				if y > 0 {
					panel.Restore = RelatedPosition{}
				}
			})
		}
	}
}

func (v *View) videoInfo(width float32) {
	current := v.mount.current
	basic.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(style.Width(width),
		basic.PageTitle, style.MaxLines(2)).TooltipTruncated()
	gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
		authorWidth := width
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
			byline(images, up.name, up.avatar, up.id, v.OpenCreator, authorWidth)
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
	p.panelSize = gui.Size{Width: width, Height: height}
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
					p.Restore = RelatedPosition{}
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
							p.Restore = RelatedPosition{}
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
					if gui.Current().FocusTakesText() || gui.Current().FocusInOverlay() {
						p.Restore = RelatedPosition{}
					}
					if len(result.Videos) == 0 {
						feedback.Inline(width, "暂无相关推荐", nil)
					}
					for i, item := range result.Videos {
						v.relatedCard(p, item, i, width)
					}
					if p.Restore.Focus != "" {
						p.Restore = RelatedPosition{}
						p.list.TabStop(false).AutoFocus()
					}
				}
			})
		})
	})
}

func (v *View) relatedCard(panel *WatchPanel, item catalog.Summary, index int, width float32) {
	thumb, height := video.CompactSize(width)
	v.actions.Wrap(item, width, height, thumb, func() {
		button, thumbnail := video.Compact(panel.Covers, item, width, panel.Open == nil, v.OpenCreator)
		panel.cards = append(panel.cards, button)
		if mark := panel.Restore; mark.Focus != "" && mark.Focus == item.ID {
			panel.Restore = RelatedPosition{}
			if index == mark.index && panel.panelSize == mark.size {
				panel.relatedScroll.ScrollTo(0, mark.listY)
				panel.pageScroll.ScrollTo(0, mark.pageY)
				basic.RestoreFocus(button)
			} else {
				button.AutoFocus()
			}
		}
		button.OnClick(func() {
			panel.opening = video.FromCard(item, panel.Covers, thumbnail)
			err := panel.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(item.ID)})
			panel.opening = video.Opening{}
			if err != nil {
				v.lastContentError = feedback.ContentCode(err)
				v.Refresh()
			}
		})
	})
}
