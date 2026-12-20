package desktop

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	catalogview "my-bilibili/internal/desktop/catalog"
	"my-bilibili/internal/desktop/controls"
)

const (
	maxFeedCards = 18
	gridTop      = float32(8)
	feedPadding  = float32(18)
	feedGap      = float32(18)
)

type gridBookmark struct {
	anchor, focus catalog.VideoID
	offset, pitch float32
	columns       int
}

type recommendationGrid struct {
	wake                      func()
	actions                   *Client
	openCreator               func(int64) error
	available, live, eligible bool
	list                      bool
	filter                    int
	all                       []catalog.Summary
	state                     catalog.RecommendationState
	notice                    string
	scope                     uint64
	refresh, retry            func(uint64, uint64) error
	focusRefresh              bool
	restoreRefresh            bool
	controlPending            bool
	cards                     []catalog.Summary
	progress                  map[catalog.VideoID]controls.Progress
	covers                    cardRenderer
	open                      func(catalog.Entry) error
	scroll                    *gui.ScrollState
	batch                     uint64
	frame                     *gui.Signal[feedPresentation]
	pitch, height             float32
	columns                   int
	visible                   bool
	opening                   catalog.VideoID
	restore                   *gridBookmark
	focusFallback             bool
	error                     catalog.Code
}

type feedPresentation struct {
	batch, scope, revision             uint64
	list                               bool
	filter                             int
	phase                              catalog.RecommendationPhase
	status                             string
	live, eligible, pending, hasVideos bool
	canRefresh, canRetry               bool
	openError                          catalog.Code
}

func (f feedPresentation) loading() bool {
	return f.live && f.eligible && !f.hasVideos && (f.phase == catalog.RecommendationInitial || f.phase == catalog.RecommendationLoading || f.pending)
}

func (v *Client) SetRecommendations(cards []catalog.Summary, covers cardRenderer, open func(catalog.Entry) error) {
	first := v.landing() == catalogTab
	v.feed.available, v.feed.live = len(cards) > 0, false
	v.feed.batch++
	v.feed.all = slices.Clone(cards[:min(maxFeedCards, len(cards))])
	v.feed.filter = 0
	v.feed.cards = v.feed.all
	v.feed.covers, v.feed.open = covers, open
	if v.tab == catalogTab && first && len(v.feed.cards) > 0 {
		v.show(feedTab)
	}
	if v.tab == feedTab && len(v.feed.cards) == 0 {
		v.show(catalogTab)
	}
	if v.accountOrigin == feedTab && len(v.feed.cards) == 0 {
		v.accountOrigin = catalogTab
	}
	v.feed.publish()
}

// SetRecommendationFeed accepts only presentation state. Controls capture both
// revisions; composition rechecks them and route eligibility before admission.
func (v *Client) SetRecommendationFeed(scope uint64, state catalog.RecommendationState, eligible bool, notice string,
	covers cardRenderer, open func(catalog.Entry) error, refresh, retry func(uint64, uint64) error) {
	first := !v.feed.available
	g := &v.feed
	cards := state.Videos[:min(maxFeedCards, len(state.Videos))]
	if !eligible {
		cards = nil
	}
	changed := !slices.Equal(cards, g.all)
	// Successful acceptance keeps the submitted generation. Cancellation advances
	// it again while restoring the previous batch; that must not reset its view.
	accepted := state.Generation == g.state.Generation && (g.state.Refreshing || g.state.Phase == catalog.RecommendationLoading) ||
		state.Generation == g.state.Generation+1 && (g.controlPending && !g.state.Refreshing || g.state.Phase == catalog.RecommendationInitial)
	committed := state.LifecycleRevision != g.state.LifecycleRevision &&
		(state.Phase == catalog.RecommendationReady || state.Phase == catalog.RecommendationEmpty) && !state.Refreshing &&
		(accepted || changed)
	if scope != g.scope || state.LifecycleRevision != g.state.LifecycleRevision || !eligible {
		g.controlPending = false
	}
	if scope != g.scope || !eligible || committed {
		if scope != g.scope || g.eligible || committed {
			g.scroll = gui.NewScrollState()
		}
		g.restore = nil
		g.error = catalog.None
		g.focusFallback = committed && !g.focusRefresh
		g.restoreRefresh = committed && (g.focusRefresh || len(state.Videos) == 0)
		if committed {
			g.focusRefresh = false
		}
	}
	if scope != g.scope || !eligible {
		g.focusRefresh, g.restoreRefresh = false, false
	}
	if scope != g.scope || !g.live || committed || g.eligible != eligible || changed {
		g.batch++
		g.all = slices.Clone(cards)
		if scope != g.scope || !g.live {
			g.filter = 0
		}
		g.cards = controls.FilterDuration(g.all, g.filter)
	}
	g.available, g.live, g.eligible, g.scope = true, true, eligible, scope
	g.state, g.notice, g.covers, g.open, g.refresh, g.retry = state, notice, covers, open, refresh, retry
	if !eligible {
		g.visible, g.error = false, catalog.None
	}
	if first && v.tab == catalogTab {
		v.show(feedTab)
	}
	g.publish()
}

func (v *Client) RecommendationsVisible() bool { return v.tab == feedTab && v.feed.available }

func (v *Client) ShowRecommendations() {
	if v.feed.available {
		v.browse(feedTab)
	}
}

func (v *Client) VisibleCoverIDs() []string {
	switch v.tab {
	case historyTab:
		if v.History != nil {
			return v.History.VisibleCoverIDs()
		}
	case feedTab:
		return v.feed.visibleCoverIDs()
	case followingTab, cloudTab, laterTab, favoritesTab:
		if v.LibrarySection() == v.library.state.Section {
			return v.library.grid.visibleCoverIDs()
		}
	case playerTab:
		if v.PlayerVisible() {
			return v.player.visibleWatchCovers()
		}
	case catalogTab:
		if v.Catalog != nil {
			return v.Catalog.VisibleCoverIDs()
		}
	}
	return nil
}

func (g *recommendationGrid) hide() {
	g.visible, g.focusFallback = false, false
	g.focusRefresh, g.restoreRefresh = false, false
	g.restore = nil
	g.error = catalog.None
}

func (g *recommendationGrid) index(id catalog.VideoID) int {
	return slices.IndexFunc(g.cards, func(card catalog.Summary) bool { return card.ID == id })
}

func (g *recommendationGrid) bookmark() gridBookmark {
	mark := gridBookmark{pitch: g.pitch, columns: g.columns}
	if g.scroll != nil && g.pitch > 0 && g.columns > 0 && len(g.cards) > 0 {
		offset := g.scroll.Y()
		row := min(max(0, int((offset-gridTop)/g.pitch)), (len(g.cards)-1)/g.columns)
		if offset >= gridTop+float32(row+1)*g.pitch-feedGap && (row+1)*g.columns < len(g.cards) {
			row++
		}
		mark.anchor = g.cards[row*g.columns].ID
		mark.offset = offset - gridTop - float32(row)*g.pitch
	}
	return mark
}

// NearbyCoverIDs returns at most the next row in the current grid.
func (v *Client) NearbyCoverIDs() []string {
	var g *recommendationGrid
	switch v.tab {
	case feedTab:
		g = &v.feed
	case followingTab, cloudTab, laterTab, favoritesTab:
		if v.LibrarySection() == v.library.state.Section {
			g = &v.library.grid
		}
	}
	if g == nil || !g.visible || g.scroll == nil || g.columns <= 0 || g.pitch <= 0 {
		return nil
	}
	bottom := g.scroll.Y() + g.height
	for i := 0; i < len(g.cards); i += g.columns {
		if gridTop+float32(i/g.columns)*g.pitch < bottom {
			continue
		}
		var ids []string
		for _, card := range g.cards[i:min(i+g.columns, len(g.cards))] {
			if card.CoverID != "" {
				ids = append(ids, card.CoverID)
			}
		}
		return ids
	}
	return nil
}

func (g *recommendationGrid) visibleCoverIDs() []string {
	var ids []string
	if !g.visible || g.scroll == nil || g.columns == 0 {
		return ids
	}
	offset := g.scroll.Y()
	for index, card := range g.cards {
		top := gridTop + float32(index/g.columns)*g.pitch
		if top-offset < g.height && top+g.pitch-feedGap > offset &&
			card.CoverID != "" && !slices.Contains(ids, card.CoverID) && len(ids) < 20 {
			ids = append(ids, card.CoverID)
		}
	}
	return ids
}

func (g *recommendationGrid) snapshot() feedPresentation {
	frame := feedPresentation{
		list: g.list, filter: g.filter, batch: g.batch, scope: g.scope, revision: g.state.LifecycleRevision,
		phase: g.state.Phase, live: g.live, eligible: g.eligible, openError: g.error,
		hasVideos: len(g.cards) > 0, pending: g.controlPending || g.state.Refreshing,
		canRefresh: !g.state.Blocked && g.refresh != nil,
		canRetry:   g.state.Retryable && !g.state.Blocked && g.retry != nil,
	}
	switch {
	case frame.loading():
		frame.status = "正在加载推荐视频…"
	case g.filter != 0 && (!g.live || g.eligible) && !frame.hasVideos && g.state.Error == catalog.None:
		frame.status = "本批暂无「" + controls.DurationLabel(g.filter) + "」的视频"
	case !g.eligible:
		frame.status = g.notice
	case g.state.Phase == catalog.RecommendationEmpty:
		frame.status = "暂无推荐视频"
	case g.state.Error != catalog.None:
		frame.status = contentMessage(g.state.Error)
	}
	return frame
}

func (g *recommendationGrid) publish() {
	if g.frame != nil {
		g.frame.Set(g.snapshot())
	}
}

func (g *recommendationGrid) render(context *gui.Context, width, height float32, closing bool) {
	frame := g.frame
	gui.Column().Key("client-feed").Style(style.Width(width), style.Height(height)).Children(func() {
		available := height
		gui.DynamicOn(frame.Get, func(current feedPresentation) {
			message := current.status
			if current.openError != catalog.None {
				message = contentMessage(current.openError)
			}
			if message == "" {
				return
			}
			if !current.hasVideos {
				if current.loading() {
					feedSkeleton(width, available, current.list)
				} else if !current.eligible && current.canRetry {
					gui.Column().Style(style.Width(width), style.Height(available), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
						gui.Text(message).Style(style.FontSize(15), style.TextColor(style.Palette.Text))
						gui.Button("重新检查登录").Key("home-retry-verify").Style(style.Height(32)).Disabled(closing).OnClick(func() {
							if !g.eligible && g.retry != nil && current.revision == g.state.LifecycleRevision {
								g.retry(current.scope, current.revision)
							}
						})
					})
				} else if current.filter != 0 && (!current.live || current.eligible) && g.state.Error == catalog.None {
					gui.Column().Style(style.Width(width), style.Height(available), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
						gui.Text(message).Style(style.FontSize(15), style.TextColor(style.Palette.Text))
						gui.Button("查看全部").Style(style.Width(112), style.Height(32)).Disabled(closing).OnClick(func() { g.selectDuration(current, 0) })
					})
				} else {
					browseMessage(width, available, homeIcon, message)
				}
				return
			}
			gui.Text(message).Key("client-feed-status").Style(style.Width(width), style.PaddingX(feedPadding),
				style.Height(40), style.MaxLines(2), style.FontSize(13), style.TextColor(secondaryInk))
		})
		type viewport struct {
			batch  uint64
			notice bool
		}
		gui.DynamicOn(func() viewport {
			f := frame.Get()
			return viewport{f.batch, f.status != "" || f.openError != catalog.None}
		}, func(view viewport) {
			current := frame.Peek()
			if !current.hasVideos || current.live && !current.eligible {
				g.visible = false
				return
			}
			gridHeight := available
			if view.notice {
				gridHeight -= 40
			}
			g.grid(context, width, max(1, gridHeight), closing)
		})
	})
}

func (g *recommendationGrid) requestRefresh(frame feedPresentation) {
	if g.controlPending || !g.eligible || g.scope != frame.scope || g.state.LifecycleRevision != frame.revision || g.refresh == nil {
		return
	}
	if g.refresh(frame.scope, frame.revision) == nil {
		g.focusRefresh, g.controlPending = true, true
		g.publish()
	}
}

func (g *recommendationGrid) controls(frame feedPresentation, closing bool) {
	valid := func() bool {
		return !closing && !g.controlPending && g.eligible && g.scope == frame.scope && g.state.LifecycleRevision == frame.revision
	}
	switch frame.phase {
	case catalog.RecommendationReady, catalog.RecommendationEmpty:
		caption := "换一换"
		if frame.filter != 0 && !frame.hasVideos {
			caption = "换一批看看"
		}
		button := gui.ButtonBase().Label(caption).Key(fmt.Sprintf("client-feed-refresh-%d-%d", frame.scope, frame.revision)).
			Style(style.Size(34), style.Justify(style.Center), style.Align(style.Center), style.Background(style.Palette.Surface),
				style.Radius(17), controls.BrowseInteraction).Tooltip(caption).Disabled(closing || frame.pending || !frame.canRefresh)
		button.Children(func() {
			if frame.pending && frame.hasVideos {
				gui.Spinner().Label("正在更换推荐视频").Style(style.Size(14))
			} else {
				gui.Icon(refreshIcon).Style(style.Size(17), style.TextColor(style.Palette.Text))
			}

		})
		if g.restoreRefresh && !frame.pending {
			button.AutoFocus()
			g.restoreRefresh = false
		}
		button.OnClick(func() {
			if !closing {
				g.requestRefresh(frame)
			}
		})
	case catalog.RecommendationFailed:
		if frame.canRetry {
			gui.Button("重试").Key(fmt.Sprintf("client-feed-retry-%d-%d", frame.scope, frame.revision)).Style(style.Height(32)).
				Disabled(closing || frame.pending).OnClick(func() {
				if valid() && g.retry != nil && g.retry(frame.scope, frame.revision) == nil {
					g.controlPending = true
					g.publish()
				}
			})
		}
	}
}

func feedDimensions(width float32, list bool) (columns int, cardWidth, cardHeight, coverHeight float32) {
	columns = 2
	if width >= 1020 {
		columns = 4
	} else if width >= 800 {
		columns = 3
	}
	if list {
		columns = 1
	}
	cardWidth = max(1, (width-2*feedPadding-feedGap*float32(columns-1))/float32(columns))
	if list {
		return columns, cardWidth, 108, 108
	}
	coverHeight = cardWidth * 9 / 16
	return columns, cardWidth, coverHeight + 72, coverHeight
}

func (g *recommendationGrid) grid(c *gui.Context, width, height float32, closing bool) {
	columns, cardWidth, cardHeight, coverHeight := feedDimensions(width, g.list)
	pitch := cardHeight + feedGap
	if g.scroll == nil {
		g.scroll = gui.NewScrollState()
	}
	controls.WakeOnScroll(g.scroll, g.wake)
	mark := g.restore
	if mark == nil && g.columns != 0 && (columns != g.columns || pitch != g.pitch) {
		previous := g.bookmark()
		mark = &previous
	}
	g.visible, g.height, g.pitch, g.columns = true, height, pitch, columns
	g.restore = nil
	focus := -1
	if mark != nil {
		focus = g.index(mark.focus)
		g.focusFallback = mark.focus != "" && focus == -1
		if anchor := g.index(mark.anchor); anchor >= 0 {
			if mark.columns == columns && (mark.pitch == pitch || focus < 0) {
				offset := mark.offset
				if offset > 0 && pitch != mark.pitch {
					offset *= (pitch - feedGap) / (mark.pitch - feedGap)
				}
				g.scroll.ScrollTo(0, gridTop+float32(anchor/columns)*pitch+offset)
			} else {
				target := anchor
				if focus >= 0 {
					target = focus
				}
				g.scroll.ScrollTo(0, float32(target/columns)*pitch)
			}
		}
	}
	grid := gui.ScrollView().Key("client-recommendation-grid").Style(style.Width(width), style.Height(height), style.Padding(gridTop, feedPadding, feedPadding, feedPadding),
		style.Gap(feedGap)).TrackScroll(g.scroll).Label("推荐视频列表")
	if g.focusFallback {
		g.focusFallback = false
		grid.AutoFocus()
	}
	grid.Children(func() {
		for start := 0; start < len(g.cards); start += columns {
			gui.Row().Style(style.Gap(feedGap), style.Height(cardHeight), style.Shrink(0)).Children(func() {
				for index := start; index < min(start+columns, len(g.cards)); index++ {
					card := g.cards[index]
					thumb := cardWidth
					if g.list {
						thumb = 192
					}
					cardWithSave(g.actions, card, cardWidth, cardHeight, thumb, func() {
						g.card(c, card, cardWidth, cardHeight, coverHeight, closing, index == focus)
					})
				}
			})
		}
	})
}

func (g *recommendationGrid) card(c *gui.Context, card catalog.Summary, width, height, coverHeight float32, closing, focus bool) {
	palette := style.Palette
	batch := g.batch
	label := fmt.Sprintf("%s · %s · %s", card.Title, card.Creator, controls.Clock(card.Duration))
	item := gui.ButtonBase().Key("recommendation-"+string(card.ID)).Style(style.Width(width), style.Height(height), style.Radius(7),
		style.Background(palette.Background), controls.BrowseInteraction).
		Role(gui.RoleButton).Label(label).Disabled(closing || g.open == nil).FocusRing(true).FocusRingOffset(-1)
	if progress := g.progress[card.ID].Label; progress != "" {
		item.Description(progress).Tooltip(progress)
	}
	if focus {
		item.AutoFocus(gui.FocusOptions{PreventScroll: true})
	}
	item.Children(func() {
		if g.list {
			gui.Row().Style(style.Width(width), style.Gap(16), style.Align(style.Center)).Children(func() {
				videoThumbnail(c, g.covers, card, 192, coverHeight, g.progress[card.ID])
				gui.Column().Style(style.Gap(8)).Children(func() {
					g.cardCaption(card, width-208)
					if progress := g.progress[card.ID].Label; progress != "" {
						gui.Text(progress).Style(style.MaxWidth(width-208), style.SingleLine(true), style.PaddingLeft(37), style.FontSize(12), style.TextColor(selectedInk)).TooltipTruncated()
					}
				})
			})
			return
		}
		gui.Column().Style(style.Width(width), style.Height(height), style.Gap(9)).Children(func() {
			videoThumbnail(c, g.covers, card, width, coverHeight, g.progress[card.ID])
			labelWidth := width - 12
			if g.actions != nil {
				labelWidth -= 102
			}
			if progress := g.progress[card.ID].Label; progress != "" {
				gui.Text(progress).Style(style.Position(style.Absolute), style.Top(6), style.Left(6), style.MaxWidth(labelWidth), style.SingleLine(true), style.Padding(3, 6), style.FontSize(12), style.TextColor(style.Hex("#ffffff")), style.Background(style.RGBA(10, 10, 14, .78)), style.Radius(5)).TooltipTruncated()
			}
			g.cardCaption(card, width)
		})
	})
	item.OnClick(func() {
		if !g.visible || g.batch != batch || g.open == nil {
			return
		}
		g.opening = card.ID
		err := g.open(catalog.Entry{Kind: catalog.BVEntry, ID: string(card.ID)})
		g.opening = ""
		// Opening a card can retire its batch when the session has expired.
		if g.batch == batch {
			g.error = contentCode(err)
			g.publish()
		}
	})
}

func (g *recommendationGrid) selectDuration(frame feedPresentation, index int) {
	if frame.batch != g.batch || index == g.filter {
		return
	}
	g.filter = index
	g.cards = controls.FilterDuration(g.all, index)
	g.changeLayout()
}

func (g *recommendationGrid) filters(frame feedPresentation, closing, compact bool) {
	choose := func(index int) { g.selectDuration(frame, index) }
	if compact {
		controls.DurationMenu(frame.filter, closing, choose)
	} else {
		controls.DurationFilters(frame.filter, closing, choose)
		gui.Box().Style(style.Grow(1))
	}
	controls.ToolbarGroup().Children(func() {
		for i, option := range []struct {
			label string
			icon  *gui.SVG
		}{{"网格视图", gridIcon}, {"列表视图", listIcon}} {
			list := i == 1
			selected := func() bool { return frame.list == list }
			button := gui.ButtonBase().Key(fmt.Sprintf("feed-layout-%d", i)).Label(option.label).Tooltip(option.label).AccessSelected(selected).Disabled(closing).Style(style.Width(34), controls.Segment(selected))
			button.Children(func() { gui.Icon(option.icon).Style(style.Size(16), style.TextColor(style.Palette.Text)) })
			button.OnClick(func() {
				if frame.batch == g.batch {
					g.setList(list)
				}
			})
		}
	})
}

func (g *recommendationGrid) setList(list bool) {
	if g.list == list {
		return
	}
	g.list = list
	g.batch++
	g.error = catalog.None
	g.publish()
}

func (g *recommendationGrid) changeLayout() {
	g.batch++
	g.scroll = gui.NewScrollState()
	g.restore = nil
	g.error = catalog.None
	g.publish()
}

func videoThumbnail(c *gui.Context, covers catalogview.CoverRenderer, card catalog.Summary, width, height float32, progress controls.Progress) {
	gui.Box().Style(style.Width(width), style.Height(height), style.Background(style.Palette.Surface), style.Radius(10), style.Overflow(style.Clip)).Children(func() {
		if covers != nil {
			covers.Render(c, card.CoverID, width, height)
		}
		label := style.Of(style.Position(style.Absolute), style.Bottom(6), style.Padding(2, 5), style.Radius(4),
			style.FontSize(11), style.Background(style.RGBA(0, 0, 0, .65)), style.TextColor(style.Hex("#ffffff")))
		gui.Text(controls.Clock(card.Duration)).Style(label, style.Right(6))
		if width >= 180 && (card.Views > 0 || card.Danmaku > 0) {
			gui.Row().Style(label, style.Left(6), style.Align(style.Center), style.Gap(4), style.MaxWidth(width-76), style.Overflow(style.Clip)).Children(func() {
				count := func(icon *gui.SVG, n int64, unit string) {
					if n <= 0 {
						return
					}
					gui.Icon(icon).Style(style.Size(13), style.TextColor(style.Hex("#ffffff")))
					gui.Text(controls.ShortCount(n)).Label(fmt.Sprintf("%d %s", n, unit)).Style(style.FontSize(11), style.TextColor(style.Hex("#ffffff")), style.SingleLine(true))
				}
				count(playIcon, card.Views, "播放")
				count(commentIcon, card.Danmaku, "弹幕")
			})
		}
		progress.Draw(width)
	})
}

func (g *recommendationGrid) cardCaption(card catalog.Summary, width float32) {
	gui.Row().Style(style.Width(width), style.Gap(9), style.Align(style.Start)).Children(func() {
		creatorAction(card.Creator, card.CreatorID, g.openCreator, true, func() { creatorAvatar(g.covers, card.AvatarID, card.Creator, 28) })
		textWidth := max(width-38, 1)
		gui.Column().Style(style.Width(textWidth), style.Gap(4)).Children(func() {
			gui.Text(card.Title).TooltipTruncated().Style(style.Width(textWidth), controls.VideoTitle)
			date, exact := controls.PublicationDate(card.Published, time.Now())
			gui.Row().Style(style.Width(textWidth), style.Align(style.Center), style.Gap(5)).Children(func() {
				creatorAction(card.Creator, card.CreatorID, g.openCreator, false, func() {
					limit := textWidth
					if date != "" {
						limit -= min(textWidth*.52, float32(len([]rune(date)))*10+10)
					}
					gui.Text(card.Creator).Style(style.MaxWidth(max(1, limit)), style.SingleLine(true), controls.Caption).TooltipTruncated()
				})
				if date != "" {
					gui.Text("· "+date).Style(controls.Caption, style.SingleLine(true), style.Shrink(1)).Tooltip(exact)
				}
			})
		})
	})
}

func (v *Client) localProgress() map[catalog.VideoID]controls.Progress {
	progress := make(map[catalog.VideoID]controls.Progress)
	if v.LocalHistory == nil {
		return progress
	}
	for _, record := range v.LocalHistory() {
		id := record.Ref.Video
		if _, found := progress[id]; found {
			continue
		}
		label := "看到 " + controls.Clock(record.Position)
		if record.Completed {
			label = "已看完"
		} else if record.Position < time.Second {
			label = "刚开始看"
		}
		if record.PartTitle != "" && record.PartTitle != record.Title {
			label += " · " + record.PartTitle
		}
		progress[id] = controls.Progress{Label: label, Position: record.Position, Duration: record.Duration, Completed: record.Completed}
	}
	return progress
}
