package player

import (
	"math"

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
			page = gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(remaining), style.Padding(14, 20), style.Gap(14), reveal)
			page.Children(func() {
				layout.info(content)
				layout.panel(content, max(200, remaining-28))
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

func (v *View) realPage(width, height float32, trailing bool) {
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
	if panel := v.Panel; panel != nil && (panel.pageScroll == nil || panel.trailing != trailing) {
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
	mount := v.mount
	current := mount.current
	basic.Text(func() string {
		if mount.titleInToolbar() {
			return ""
		}
		return current.Get().Video.Title
	}).Key("video-title").Style(style.Width(width),
		basic.PageTitle, style.MaxLines(2)).TooltipTruncated()
	inline := width >= 740
	gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
		authorWidth := width
		if v.actions != nil {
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
			return author{video.CreatorID, video.Creator, video.AvatarID, inline && frame.canEngage}
		}, func(up author) {
			var images creator.Avatars
			if v.Panel != nil {
				images = v.Panel.Covers
			}
			available := authorWidth
			if up.engagement {
				available -= 440
			}
			byline(images, up.name, up.avatar, up.id, v.OpenCreator, available)
		})
		if v.actions != nil || inline {
			basic.Spacer()
		}
		if inline {
			gui.Show(func() bool { return current.Get().canEngage }, func() { v.engagementControls(420) })
		}
		if v.actions != nil {
			gui.DynamicOn(func() catalog.VideoID { return current.Get().Video.ID }, func(id catalog.VideoID) { v.actions.SaveButtons(id, current.Peek().Video.Title, false) })
		}
	})
	if !inline {
		gui.Show(func() bool { return current.Get().canEngage }, func() { v.engagementControls(width) })
	}
	v.engagementFeedback(width)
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
			if state.comments && state.result != nil && state.result.Error == catalog.None && len(state.result.Comments) > 0 {
				p.comments(state.result.Comments, width, height-50)
				return
			}
			p.list = gui.ScrollView().Style(style.Width(width), style.Height(height-50), style.Gap(14))
			// Loading placeholders must not clamp the saved reading position.
			if !state.comments && state.result != nil && state.result.Error == catalog.None {
				if p.relatedScroll == nil {
					p.relatedScroll = gui.NewScrollState()
				}
				p.list.TrackScroll(p.relatedScroll)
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

// A list remembers the first visible row and the offset inside that row.
// Pixel offsets alone jump to a different comment when text wraps again.
func (p *WatchPanel) comments(comments []catalog.Comment, width, height float32) {
	reflow := p.commentScroll != nil && p.commentWide != p.trailing
	if p.commentScroll == nil || reflow {
		p.commentScroll = gui.NewScrollState()
	}
	p.commentWide = p.trailing
	rows := make([]gui.Element, len(comments))
	indices := make([]int, len(comments))
	for i := range indices {
		indices[i] = i
	}
	list := gui.List(indices, func(i int) int { return i }, func(i int, row gui.ListRow) {
		rows[i] = row.Element()
		reply := comments[i]
		gui.Column().Style(style.Width(width), style.Gap(7), style.PaddingBottom(14)).Children(func() {
			gui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				creator.Avatar(p.Covers, reply.AvatarID, reply.Author, 25)
				basic.Text(reply.Author).Style(basic.Secondary, style.MaxWidth(width-34), style.SingleLine(true)).TooltipTruncated()
			})
			basic.Text(reply.Message).Style(style.Width(width), basic.Paragraph).Selectable()
			basic.Divider()
		})
	})
	list.Label("视频评论").Style(style.Width(width), style.Height(height)).TabStop(false)
	if reflow && p.commentAnchor > 0 {
		list.ScrollTo(min(p.commentAnchor, len(comments)-1), style.Start)
	}
	list.TrackScroll(p.commentScroll)
	gui.Watch(p.commentScroll.Y, func(_, _ float32) {
		first, last := list.Visible()
		if first >= last {
			return
		}
		p.commentAnchor = first
		// If only the bottom margin remains, keep the next reply in view.
		if first+1 < last && rows[first].Shown().H < 25 {
			p.commentAnchor++
		}
	})
}
