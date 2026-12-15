package desktop

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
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
	phase                              catalog.RecommendationPhase
	status                             string
	live, eligible, pending, hasVideos bool
	canRefresh, canRetry               bool
	openError                          catalog.Code
}

func (v *Client) SetRecommendations(cards []catalog.Summary, covers catalogview.CoverRenderer, open func(catalog.Entry) error) {
	first := v.landing() == catalogTab
	v.feed.available, v.feed.live = len(cards) > 0, false
	v.feed.batch++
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
	v.feed.publish()
}

// SetRecommendationFeed accepts only presentation state. Controls capture both
// revisions; composition rechecks them and route eligibility before admission.
func (v *Client) SetRecommendationFeed(scope uint64, state catalog.RecommendationState, eligible bool, notice string,
	covers catalogview.CoverRenderer, open func(catalog.Entry) error, refresh, retry func(uint64, uint64) error) {
	first := !v.feed.available
	g := &v.feed
	cards := state.Videos[:min(maxFeedCards, len(state.Videos))]
	if !eligible {
		cards = nil
	}
	changed := !slices.Equal(cards, g.cards)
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
		g.cards = slices.Clone(cards)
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
		row := min(max(0, int((offset-feedPadding)/g.pitch)), (len(g.cards)-1)/g.columns)
		if offset >= feedPadding+float32(row+1)*g.pitch-feedGap && (row+1)*g.columns < len(g.cards) {
			row++
		}
		mark.anchor = g.cards[row*g.columns].ID
		mark.offset = offset - feedPadding - float32(row)*g.pitch
	}
	return mark
}

func (g *recommendationGrid) visibleCoverIDs() []string {
	var ids []string
	if !g.visible || g.scroll == nil || g.columns == 0 {
		return ids
	}
	offset := g.scroll.Y()
	for index, card := range g.cards {
		top := feedPadding + float32(index/g.columns)*g.pitch
		if top-offset < g.height && top+g.pitch-feedGap > offset &&
			card.CoverID != "" && !slices.Contains(ids, card.CoverID) && len(ids) < 20 {
			ids = append(ids, card.CoverID)
		}
	}
	return ids
}

func (g *recommendationGrid) snapshot() feedPresentation {
	frame := feedPresentation{
		batch: g.batch, scope: g.scope, revision: g.state.LifecycleRevision,
		phase: g.state.Phase, live: g.live, eligible: g.eligible, openError: g.error,
		hasVideos: len(g.cards) > 0, pending: g.controlPending || g.state.Refreshing,
		canRefresh: !g.state.Blocked && g.refresh != nil,
		canRetry:   g.state.Retryable && !g.state.Blocked && g.retry != nil,
	}
	switch {
	case !g.eligible:
		frame.status = g.notice
	case g.state.Phase == catalog.RecommendationInitial || g.state.Phase == catalog.RecommendationLoading:
		frame.status = "正在加载推荐视频…"
	case g.state.Refreshing:
		frame.status = "正在更换推荐视频…"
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
	frame := gui.NewSignal(g.snapshot())
	g.frame = frame
	gui.OnCleanup(func() {
		if g.frame == frame {
			g.frame = nil
		}
	})
	gui.Column().Key("client-feed").Style(style.Width(width), style.Height(height)).Children(func() {
		const headingHeight = 46
		gui.Row().Style(style.Width(width), style.Height(headingHeight), style.PaddingX(feedPadding), style.Align(style.Center), style.Gap(12)).Children(func() {
			gui.Text("推荐视频").Style(style.FontSize(20), style.TextColor(style.Palette.Text))
			gui.DynamicOn(frame.Get, func(current feedPresentation) {
				if current.live && current.eligible {
					g.controls(current, closing)
				}
				if current.openError != catalog.None {
					gui.Text(contentMessage(current.openError)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
				}
			})
		})
		gui.Show(func() bool { return frame.Get().live }, func() {
			gui.Text(func() string { return frame.Get().status }).Key("client-feed-status").Style(style.Width(max(1, width-36)),
				style.PaddingX(feedPadding), style.Height(40), style.MaxLines(2), style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		})
		gui.DynamicOn(func() uint64 { return frame.Get().batch }, func(batch uint64) {
			current := frame.Peek()
			if !current.hasVideos || current.live && !current.eligible {
				g.visible = false
				return
			}
			available := height - headingHeight
			if current.live {
				available -= 40
			}
			g.grid(context, width, max(1, available), closing)
		})
	})
}

func (g *recommendationGrid) controls(frame feedPresentation, closing bool) {
	valid := func() bool {
		return !closing && !g.controlPending && g.eligible && g.scope == frame.scope && g.state.LifecycleRevision == frame.revision
	}
	switch frame.phase {
	case catalog.RecommendationReady, catalog.RecommendationEmpty:
		button := gui.Button("换一换").Key(fmt.Sprintf("client-feed-refresh-%d-%d", frame.scope, frame.revision)).Style(style.Height(32)).
			Disabled(closing || frame.pending || !frame.canRefresh)
		if g.restoreRefresh && !frame.pending {
			button.AutoFocus()
			g.restoreRefresh = false
		}
		button.OnClick(func() {
			if valid() && g.refresh != nil && g.refresh(frame.scope, frame.revision) == nil {
				g.focusRefresh, g.controlPending = true, true
				g.publish()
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

func (g *recommendationGrid) grid(c *gui.Context, width, height float32, closing bool) {
	columns := 2
	if width >= 820 {
		columns = 3
	}
	cardWidth := max(1, (width-2*feedPadding-feedGap*float32(columns-1))/float32(columns))
	coverHeight := cardWidth * 9 / 16
	cardHeight := coverHeight + 54
	pitch := cardHeight + feedGap
	if g.scroll == nil {
		g.scroll = gui.NewScrollState()
	}
	mark := g.restore
	g.visible, g.height, g.pitch, g.columns = true, height, pitch, columns
	g.restore = nil
	focus := -1
	if mark != nil {
		focus = g.index(mark.focus)
		g.focusFallback = mark.focus != "" && focus == -1
		if anchor := g.index(mark.anchor); anchor >= 0 {
			if mark.columns == columns && mark.pitch == pitch {
				g.scroll.ScrollTo(0, feedPadding+float32(anchor/columns)*pitch+mark.offset)
			} else {
				target := anchor
				if focus >= 0 {
					target = focus
				}
				g.scroll.ScrollTo(0, float32(target/columns)*pitch)
			}
		}
	}
	grid := gui.ScrollView().Key("client-recommendation-grid").Style(style.Width(width), style.Height(height), style.Padding(feedPadding),
		style.Gap(feedGap)).TrackScroll(g.scroll).Label("推荐视频列表")
	if g.focusFallback {
		g.focusFallback = false
		grid.AutoFocus()
	}
	grid.Children(func() {
		for start := 0; start < len(g.cards); start += columns {
			gui.Row().Style(style.Gap(feedGap), style.Height(cardHeight), style.Shrink(0)).Children(func() {
				for index := start; index < min(start+columns, len(g.cards)); index++ {
					g.card(c, g.cards[index], cardWidth, cardHeight, coverHeight, closing, index == focus)
				}
			})
		}
	})
}

func (g *recommendationGrid) card(c *gui.Context, card catalog.Summary, width, height, coverHeight float32, closing, focus bool) {
	palette := style.Palette
	batch := g.batch
	label := fmt.Sprintf("%s · %s · %s", card.Title, card.Creator, clockText(card.Duration))
	item := gui.ButtonBase().Key("recommendation-"+string(card.ID)).Style(style.Width(width), style.Height(height), style.Radius(7),
		style.Background(palette.Background), style.Hover(style.Background(palette.SurfaceHover))).
		Role(gui.RoleButton).Label(label).Disabled(closing || g.open == nil).FocusRing(true).FocusRingOffset(-1)
	if focus {
		item.AutoFocus(gui.FocusOptions{PreventScroll: true})
	}
	item.Children(func() {
		gui.Column().Style(style.Width(width), style.Height(height), style.Gap(5)).Children(func() {
			gui.Box().Style(style.Width(width), style.Height(coverHeight), style.Background(palette.Surface), style.Radius(7), style.Overflow(style.Clip)).Children(func() {
				if g.visible && g.covers != nil {
					g.covers.Render(c, card.CoverID, width, coverHeight)
				}
				gui.Text(clockText(card.Duration)).Style(style.Position(style.Absolute), style.Right(6), style.Bottom(6), style.Padding(3, 5), style.Radius(4),
					style.FontSize(11), style.Background(style.RGBA(0, 0, 0, .75)), style.TextColor(style.RGB(255, 255, 255)))
			})
			gui.Text(card.Title).Style(style.Width(width), style.PaddingX(3), style.SingleLine(true), style.FontSize(14), style.TextColor(palette.Text))
			gui.Text(card.Creator).Style(style.Width(width), style.PaddingX(3), style.SingleLine(true), style.FontSize(12), style.TextColor(palette.TextMuted))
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
