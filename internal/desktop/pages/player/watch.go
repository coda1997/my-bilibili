package player

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

// WatchPanel is scoped to one video. The composition root observes the chosen
// tab on its regular tick and publishes a completed result for that tab.
type WatchPanel struct {
	ShowComments                 bool
	Discussion                   *catalog.Discussion
	composer                     commentComposer
	Result                       *WatchResult
	inactive                     *WatchResult
	Covers                       video.Images
	Open                         func(catalog.Entry) error
	Retry                        func(bool)
	page, list                   gui.Element
	cards                        []gui.Element
	relatedScroll, commentScroll *gui.ScrollState
	pageScroll                   *gui.ScrollState
	inlinePageY                  map[bool]float32 // keyed by ShowComments
	trailing                     bool
	commentAnchor                int
	commentWide                  bool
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
	picture  func(width, height float32)
	info     func(width float32)
	panel    func(width, height float32)
	progress func() float32
}

const watchGap = 22

func inlinePicture(width, height float32, trailing, hasPanel bool) gui.Rect {
	content := max(float32(1), width-40)
	playerWidth := content
	if trailing {
		playerWidth = content - min(float32(360), max(290, width/4)) - watchGap
	}
	playerHeight := min(playerWidth*9/16, max(float32(200), height-80))
	if !trailing && hasPanel {
		playerHeight = max(1, min(playerHeight, height*.55))
		return gui.Rect{X: 20, W: playerWidth, H: playerHeight}
	}
	return gui.Rect{X: 20, Y: 6, W: playerWidth, H: playerHeight}
}

func (layout watchLayout) render(width, height float32, trailing bool) gui.Element {
	content := max(float32(1), width-40)
	picture := inlinePicture(width, height, trailing, layout.panel != nil)
	playerWidth, playerHeight := picture.W, picture.H
	rail := content - playerWidth - watchGap
	var reveal style.Attr
	if layout.progress != nil {
		reveal = basic.RevealDetails(layout.progress)
	}
	if !trailing && layout.panel != nil {
		var page gui.Element
		gui.Column().Style(style.Width(width), style.Height(height), style.Align(style.Center)).Children(func() {
			layout.picture(content, playerHeight)
			remaining := max(1, height-playerHeight)
			page = gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(remaining), style.Padding(14, 20), style.Gap(10), reveal)
			page.Children(func() {
				layout.info(content)
				// Keep the inset above the tabs smaller than the 10 pt gap
				// so the last line of the description clears the video.
				const topInset, bottomInset = 8, 14
				layout.panel(content, max(200, remaining-topInset-bottomInset))
			})
		})
		return page
	}
	page := gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(height),
		style.Padding(6, 20, 20, 20), style.Gap(watchGap), basic.ContentBackground)
	page.Children(func() {
		gui.Row().Style(style.Width(content), style.Gap(watchGap), style.Align(style.Start)).Children(func() {
			gui.Column().Style(style.Width(playerWidth), style.Gap(14), basic.AboveDetails).Children(func() {
				layout.picture(playerWidth, playerHeight)
				gui.Column().Style(style.Width(playerWidth), style.Gap(14), reveal).Children(func() { layout.info(playerWidth) })
			})
			if trailing {
				gui.Column().Style(style.Width(rail), style.Gap(16), reveal).Children(func() {
					layout.panel(rail, max(300, height-26))
				})
			}
		})
	})
	return page
}

func (v *View) realPage(width, height float32, trailing, live bool) {
	current := v.mount.current
	layout := watchLayout{
		progress: v.mount.progress,
		picture: func(w, h float32) {
			// Reserve the inline slot while the picture covers the fading details.
			box := gui.Box().Style(style.Width(w), style.Height(h), style.Shrink(0), basic.AboveDetails)
			if !v.theater {
				box.Children(func() { v.player(w, h, false, !trailing) })
			}
		},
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
	if !live && (v.Panel != nil || trailing) {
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
	if panel := v.Panel; !live && panel != nil && (panel.pageScroll == nil || panel.trailing != trailing) {
		if panel.pageScroll != nil && !panel.trailing {
			panel.inlinePageY[panel.ShowComments] = basic.ScrollOffset(panel.pageScroll)
		}
		panel.trailing = trailing
		panel.pageScroll = gui.NewScrollState()
		if !trailing {
			if panel.inlinePageY == nil {
				panel.inlinePageY = make(map[bool]float32)
			}
			if y, ok := panel.inlinePageY[panel.ShowComments]; ok {
				panel.pageScroll.ScrollTo(0, y)
			} else if panel.ShowComments && panel.commentScroll != nil && basic.ScrollOffset(panel.commentScroll) > 0 {
				panel.pageScroll.ScrollTo(0, math.MaxFloat32)
			}
		}
	}
	page := layout.render(width, height, trailing)
	if !live && v.Panel != nil {
		v.Panel.page = page
		page.TrackScroll(v.Panel.pageScroll)
		basic.ScrollEdge(page, v.Panel.pageScroll)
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

func liveMetadata(info *catalog.LiveInfo) string {
	if info == nil {
		return ""
	}
	parts := []string{liveStatusText(info.Status)}
	area := info.AreaName
	if info.ParentAreaName != "" && info.ParentAreaName != info.AreaName {
		if area != "" {
			area = info.ParentAreaName + " · " + area
		} else {
			area = info.ParentAreaName
		}
	}
	if area != "" {
		parts = append(parts, area)
	}
	if info.RoomID > 0 {
		roomText := fmt.Sprintf("房间 %d", info.RoomID)
		if info.ShortID > 0 && info.ShortID != info.RoomID {
			roomText += fmt.Sprintf("（短号 %d）", info.ShortID)
		}
		parts = append(parts, roomText)
	}
	if info.Online > 0 {
		parts = append(parts, format.ShortCount(info.Online)+" 人气")
	}
	if info.Attention > 0 {
		parts = append(parts, format.ShortCount(info.Attention)+" 关注")
	}
	return strings.Join(parts, " · ")
}

func (v *View) videoInfo(width float32) {
	mount := v.mount
	current := mount.current
	basic.Text(func() string {
		if mount.titleInToolbar() {
			return ""
		}
		return current.Get().Video.Title
	}).Key("video-title").Style(style.Width(width),
		basic.PageTitle, style.MaxLines(2)).TooltipTruncated()
	live := current.Peek().Video.IsLive()
	if live {
		basic.Text(func() string { return liveMetadata(current.Get().Video.Live) }).Key("live-room-meta").
			Style(style.Width(width), basic.Secondary)
	}
	inline := width >= 740
	gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
		authorWidth := width
		if !live && v.actions != nil {
			authorWidth -= 190
		}
		type author struct {
			id           int64
			name, avatar string
			engagement   bool
		}
		gui.DynamicOn(func() author {
			frame := current.Get()
			video := frame.Video
			return author{video.CreatorID, video.Creator, video.AvatarID, !live && inline && frame.canEngage}
		}, func(up author) {
			var images creator.Avatars
			if v.Panel != nil {
				images = v.Panel.Covers
			} else if v.opening.Images != nil {
				images, _ = v.opening.Images.(creator.Avatars)
			}
			available := authorWidth
			if up.engagement {
				available -= 440
			}
			byline(images, up.name, up.avatar, up.id, v.OpenCreator, available)
		})
		if !live && (v.actions != nil || inline) {
			basic.Spacer()
		}
		if !live && inline {
			gui.Show(func() bool { return current.Get().canEngage }, func() { v.engagementControls(420) })
		}
		if !live && v.actions != nil {
			gui.DynamicOn(func() video.SaveControls {
				item := current.Get().Video
				return video.SaveControls{Video: item.ID, Title: item.Title, FavoriteCount: shortCount(item.Stats.Favorites)}
			}, v.actions.SaveButtons)
		}
	})
	if !live && !inline {
		gui.Show(func() bool { return current.Get().canEngage }, func() { v.engagementControls(width) })
	}
	if !live {
		v.engagementFeedback(width)
	}
	gui.Show(func() bool { return current.Get().Video.Description != "" }, func() {
		heading := "视频详情"
		if live {
			heading = "直播间公告"
		}
		basic.Text(heading).Style(basic.Headline)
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
		basic.ContentTabs("视频侧栏").Children(func() {
			for i, name := range []string{"相关推荐", "评论"} {
				comments := i == 1
				selected := func() bool { return current.Get().comments == comments }
				button := navigation.Tab(name, (width-6)/2, selected)
				v.PlaybackButton(button).OnClick(func() {
					if p.ShowComments == comments {
						return
					}
					if !p.trailing {
						p.inlinePageY[p.ShowComments] = basic.ScrollOffset(p.pageScroll)
						if y, ok := p.inlinePageY[comments]; ok {
							p.pageScroll.ScrollTo(0, y)
						}
					}
					p.ShowComments = comments
					p.Result, p.inactive = p.inactive, p.Result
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
			if state.comments && p.Discussion != nil {
				p.discussion(width, height-50)
				return
			}
			if state.comments && state.result != nil && state.result.Error == catalog.None && len(state.result.Comments) > 0 {
				p.comments(state.result.Comments, width, height-50, nil)
				return
			}
			p.list = gui.ScrollView().Style(style.Width(width), style.Height(height-50), style.Gap(14))
			// Loading placeholders must not clamp the saved reading position.
			if !state.comments && state.result != nil && state.result.Error == catalog.None {
				if p.relatedScroll == nil {
					p.relatedScroll = gui.NewScrollState()
				}
				p.list.TrackScroll(p.relatedScroll)
				basic.ScrollEdge(p.list, p.relatedScroll)
			}
			p.list.Children(func() {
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
					feedback.Inline(width, "暂无评论", nil)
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
