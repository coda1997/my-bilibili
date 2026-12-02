package desktop

import (
	"fmt"
	"slices"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	catalogview "my-bilibili/internal/desktop/catalog"
)

const (
	maxFeedCards = 18
	feedPadding  = float32(18)
	feedGap      = float32(14)
)

type gridBookmark struct {
	anchor, focus catalog.VideoID
	offset, pitch float32
	columns       int
}

type recommendationGrid struct {
	available, live, eligible bool
	state                     catalog.RecommendationState
	notice                    string
	scope                     uint64
	refresh, retry            func(uint64, uint64) error
	focusRefresh              bool
	restoreRefresh            bool
	controlPending            bool
	cards                     []catalog.Summary
	covers                    catalogview.CoverRenderer
	open                      func(catalog.Entry) error
	scroll                    gui.ScrollState
	pitch, height             float32
	columns                   int
	visible                   bool
	opening                   catalog.VideoID
	restore                   *gridBookmark
	correctOffset             *float32
	correctReady              bool
	focusFallback             bool
	error                     catalog.Code
}

func (v *Client) SetRecommendations(cards []catalog.Summary, covers catalogview.CoverRenderer, open func(catalog.Entry) error) {
	first := v.landing() == catalogTab
	v.feed.available, v.feed.live = len(cards) > 0, false
	v.feed.cards = slices.Clone(cards[:min(maxFeedCards, len(cards))])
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
}

// SetRecommendationFeed accepts only presentation state. Controls capture both
// revisions; composition rechecks them and route eligibility before admission.
func (v *Client) SetRecommendationFeed(scope uint64, state catalog.RecommendationState, eligible bool, notice string,
	covers catalogview.CoverRenderer, open func(catalog.Entry) error, refresh, retry func(uint64, uint64) error) {
	first := !v.feed.available
	g := &v.feed
	// Successful acceptance keeps the submitted generation. Cancellation advances
	// it again while restoring the previous batch; that must not reset its view.
	accepted := state.Generation == g.state.Generation && (g.state.Refreshing || g.state.Phase == catalog.RecommendationLoading) ||
		state.Generation == g.state.Generation+1 && (g.controlPending && !g.state.Refreshing || g.state.Phase == catalog.RecommendationInitial)
	committed := state.LifecycleRevision != g.state.LifecycleRevision &&
		(state.Phase == catalog.RecommendationReady || state.Phase == catalog.RecommendationEmpty) && !state.Refreshing &&
		(accepted || !slices.Equal(state.Videos, g.cards))
	if scope != g.scope || state.LifecycleRevision != g.state.LifecycleRevision || !eligible {
		g.controlPending = false
	}
	if scope != g.scope || !eligible || committed {
		g.scroll.Y, g.restore, g.correctOffset, g.correctReady = 0, nil, nil, false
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
	g.available, g.live, g.eligible, g.scope = true, true, eligible, scope
	g.state, g.notice, g.covers, g.open, g.refresh, g.retry = state, notice, covers, open, refresh, retry
	g.cards = slices.Clone(state.Videos[:min(maxFeedCards, len(state.Videos))])
	if !eligible {
		g.cards, g.visible, g.error = nil, false, catalog.None
	}
	if first && v.tab == catalogTab {
		v.show(feedTab)
	}
}

func (v *Client) RecommendationsVisible() bool { return v.tab == feedTab && v.feed.available }

func (v *Client) ShowRecommendations() {
	if v.feed.available {
		v.browse(feedTab)
	}
}

func (v *Client) VisibleCoverIDs() []string {
	switch v.tab {
	case feedTab:
		return v.feed.visibleCoverIDs()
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
	g.correctOffset = nil
	g.correctReady = false
	g.restore = nil
	g.error = catalog.None
}

func (g *recommendationGrid) index(id catalog.VideoID) int {
	return slices.IndexFunc(g.cards, func(card catalog.Summary) bool { return card.ID == id })
}

func (g *recommendationGrid) bookmark() gridBookmark {
	mark := gridBookmark{pitch: g.pitch, columns: g.columns}
	if g.pitch > 0 && g.columns > 0 && len(g.cards) > 0 {
		row := min(max(0, int((g.scroll.Y-feedPadding)/g.pitch)), (len(g.cards)-1)/g.columns)
		if g.scroll.Y >= feedPadding+float32(row+1)*g.pitch-feedGap && (row+1)*g.columns < len(g.cards) {
			row++
		}
		mark.anchor = g.cards[row*g.columns].ID
		mark.offset = g.scroll.Y - feedPadding - float32(row)*g.pitch
	}
	return mark
}

func (g *recommendationGrid) visibleCoverIDs() []string {
	var ids []string
	if !g.visible || g.columns == 0 {
		return ids
	}
	for index, card := range g.cards {
		top := feedPadding + float32(index/g.columns)*g.pitch
		if top-g.scroll.Y < g.height && top+g.pitch-feedGap > g.scroll.Y &&
			card.CoverID != "" && !slices.Contains(ids, card.CoverID) && len(ids) < 20 {
			ids = append(ids, card.CoverID)
		}
	}
	return ids
}

func (g *recommendationGrid) render(c *gui.Context, width, height float32, closing bool) {
	theme := c.Theme()
	gui.Column(c.Key("client-feed")).Size(width, height).Children(func() {
		const headingHeight = 46
		gui.Row(c).Width(width).Height(headingHeight).PaddingX(feedPadding).AlignItems(gui.Center).Gap(12).Children(func() {
			gui.Text(c, "推荐视频").FontSize(20).TextColor(theme.Text)
			if g.live && g.eligible {
				scope, revision := g.scope, g.state.LifecycleRevision
				if g.state.Phase == catalog.RecommendationReady || g.state.Phase == catalog.RecommendationEmpty {
					button := gui.Button(c.Key(fmt.Sprintf("client-feed-refresh-%d-%d", scope, revision)), "换一换").Height(32).
						Disabled(closing || g.controlPending || g.state.Refreshing || g.state.Blocked || g.refresh == nil)
					if g.restoreRefresh && !g.state.Refreshing {
						button.Focus()
						g.restoreRefresh = false
					}
					if button.Clicked() && g.refresh != nil {
						if g.refresh(scope, revision) == nil {
							g.focusRefresh, g.controlPending = true, true
						}
						c.Invalidate()
					}
				}
				if g.state.Phase == catalog.RecommendationFailed && g.state.Retryable && !g.state.Blocked && g.retry != nil {
					if gui.Button(c.Key(fmt.Sprintf("client-feed-retry-%d-%d", scope, revision)), "重试").Height(32).Disabled(closing || g.controlPending || g.state.Refreshing).Clicked() {
						if g.retry(scope, revision) == nil {
							g.controlPending = true
						}
						c.Invalidate()
					}
				}
			}
			if g.error != catalog.None {
				gui.Text(c, contentMessage(g.error)).FontSize(12).TextColor(theme.Danger)
			}
		})
		if g.live {
			text := ""
			switch {
			case !g.eligible:
				text = g.notice
			case g.state.Phase == catalog.RecommendationInitial || g.state.Phase == catalog.RecommendationLoading:
				text = "正在加载推荐视频…"
			case g.state.Refreshing:
				text = "正在更换推荐视频…"
			case g.state.Phase == catalog.RecommendationEmpty:
				text = "暂无推荐视频"
			case g.state.Error != catalog.None:
				text = contentMessage(g.state.Error)
			}
			gui.Text(c.Key("client-feed-status"), text).Width(max(1, width-36)).PaddingX(feedPadding).Height(40).MaxLines(2).FontSize(13).TextColor(theme.TextMuted)
			height -= 40
			if !g.eligible || len(g.cards) == 0 {
				g.visible = false
				return
			}
		}
		g.grid(c, width, max(1, height-headingHeight), closing)
	})
}

func (g *recommendationGrid) grid(c *gui.Context, width, height float32, closing bool) {
	columns := 2
	if width >= 820 {
		columns = 3
	}
	cardWidth := max(1, (width-2*feedPadding-feedGap*float32(columns-1))/float32(columns))
	coverHeight := cardWidth * 9 / 16
	cardHeight := coverHeight + 54
	pitch := cardHeight + feedGap
	mark := g.restore
	g.visible, g.height, g.pitch, g.columns = true, height, pitch, columns
	g.restore = nil
	focus := -1
	if mark != nil {
		focus = g.index(mark.focus)
		g.focusFallback = mark.focus != "" && focus == -1
		if anchor := g.index(mark.anchor); anchor >= 0 {
			if mark.columns == columns && mark.pitch == pitch {
				g.scroll.Y = feedPadding + float32(anchor/columns)*pitch + mark.offset
				if focus >= 0 {
					offset := g.scroll.Y
					g.correctOffset = &offset
				}
			} else {
				target := anchor
				if focus >= 0 {
					target = focus
				}
				g.scroll.Y = float32(target/columns) * pitch
			}
		}
	} else if g.correctOffset != nil && g.correctReady {
		g.scroll.Y, g.correctOffset = *g.correctOffset, nil
		g.correctReady = false
	}
	grid := gui.Scroll(c.Key("client-recommendation-grid")).Size(width, height).Padding(feedPadding).
		Gap(feedGap).TrackScroll(&g.scroll).Label("推荐视频列表")
	if g.focusFallback {
		g.focusFallback = false
		grid.Focus()
	}
	grid.Children(func() {
		for start := 0; start < len(g.cards); start += columns {
			gui.Row(c).Gap(feedGap).Height(cardHeight).Shrink(0).Children(func() {
				for index := start; index < min(start+columns, len(g.cards)); index++ {
					g.card(c, g.cards[index], cardWidth, cardHeight, coverHeight, closing, index == focus)
				}
			})
		}
	})
	if g.correctOffset != nil {
		grid.DrawOver(func(_ *gui.Painter, _ gui.Rect) { g.correctReady = true })
		c.AnimationFrame()
	}
}

func (g *recommendationGrid) card(c *gui.Context, card catalog.Summary, width, height, coverHeight float32, closing, focus bool) {
	theme := c.Theme()
	label := fmt.Sprintf("%s · %s · %s", card.Title, card.Creator, clockText(card.Duration))
	item := gui.ButtonBase(c.Key("recommendation-"+string(card.ID))).Size(width, height).Radius(7).
		Role(gui.RoleButton).Label(label).Disabled(closing || g.open == nil).FocusRing(true).FocusRingOffset(-1)
	if focus {
		item.Focus()
	}
	background := theme.Background
	if item.Hovered() {
		background = theme.SurfaceHover
	}
	item.Background(background).Children(func() {
		gui.Column(c).Size(width, height).Gap(5).Children(func() {
			gui.Box(c).Size(width, coverHeight).Background(theme.Surface).Radius(7).Clip().Children(func() {
				if g.visible && g.covers != nil {
					g.covers.Render(c, card.CoverID, width, coverHeight)
				}
				gui.Text(c, clockText(card.Duration)).Absolute().Right(6).Bottom(6).Padding(3, 5).Radius(4).
					FontSize(11).Background(gui.RGBA(0, 0, 0, .75)).TextColor(gui.RGB(255, 255, 255))
			})
			gui.Text(c, card.Title).Width(width).PaddingX(3).SingleLine().FontSize(14).TextColor(theme.Text)
			gui.Text(c, card.Creator).Width(width).PaddingX(3).SingleLine().FontSize(12).TextColor(theme.TextMuted)
		})
	})
	if item.Clicked() && g.visible && g.open != nil {
		g.opening = card.ID
		g.error = contentCode(g.open(catalog.Entry{Kind: catalog.BVEntry, ID: string(card.ID)}))
		g.opening = ""
		c.Invalidate()
	}
}
