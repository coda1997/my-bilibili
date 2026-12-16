package desktop

import (
	"fmt"
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func liveGridCards(first int) []catalog.Summary {
	cards := []catalog.Summary{}
	for n := first; n < first+12; n++ {
		cards = append(cards, catalog.Summary{ID: catalog.VideoID(fmt.Sprintf("BV%010d", n)), Title: fmt.Sprintf("推荐 %02d", n), Creator: "作者", CoverID: fmt.Sprint(n), Duration: 30 * time.Second})
	}
	return cards
}

func TestLiveRecommendationStatesAvailabilityAndControls(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	state := catalog.RecommendationState{Phase: catalog.RecommendationLoading}
	type action struct {
		scope, revision uint64
		retry           bool
	}
	var actions []action
	refresh := func(s, r uint64) error { actions = append(actions, action{s, r, false}); return nil }
	retry := func(s, r uint64) error { actions = append(actions, action{s, r, true}); return nil }
	set := func(eligible bool, notice string) {
		h.client.SetRecommendationFeed(1, state, eligible, notice, shellCovers{}, nil, refresh, retry)
		h.ui.Frame()
	}
	set(true, "")
	if !h.client.RecommendationsVisible() || !h.ui.HasText("正在加载推荐视频") || !access(t, h.harness, "推荐").Selected {
		t.Fatal("loading not default stable destination")
	}
	state.Phase, state.LifecycleRevision = catalog.RecommendationEmpty, 1
	set(true, "")
	if !h.ui.HasText("暂无推荐视频") || access(t, h.harness, "换一换").Disabled {
		t.Fatal("legitimate empty confused with failure")
	}
	click(t, h.harness, "换一换")
	click(t, h.harness, "换一换")
	if !slices.Equal(actions, []action{{1, 1, false}}) {
		t.Fatal("duplicate controls not coalesced", actions)
	}
	state.Phase, state.LifecycleRevision, state.Error, state.Retryable = catalog.RecommendationFailed, 2, catalog.Network, true
	set(true, "")
	click(t, h.harness, "重试")
	if len(actions) != 2 || actions[1] != (action{1, 2, true}) {
		t.Fatal("retry intent missing", actions)
	}
	state.LifecycleRevision, state.Retryable, state.Blocked, state.Error = 3, false, true, catalog.VerificationRequired
	set(true, "")
	for _, label := range []string{"重试", "换一换"} {
		if _, shown := h.ui.Find(label); shown {
			t.Fatal("blocked control shown", label)
		}
	}
	set(false, "已登录账号的推荐暂未开放，请前往发现。")
	if len(h.client.VisibleCoverIDs()) != 0 || !h.ui.HasText("已登录账号的推荐暂未开放") {
		t.Fatal("ineligible notice/cover isolation")
	}
	if !access(t, h.harness, "推荐").Selected {
		t.Fatal("ineligible route disappeared")
	}
	click(t, h.harness, "发现")
	state.Phase, state.Blocked, state.Error, state.Videos, state.LifecycleRevision = catalog.RecommendationReady, false, catalog.None, liveGridCards(1), 4
	set(true, "")
	if h.client.RecommendationsVisible() {
		t.Fatal("completion stole navigation")
	}
}

func TestLiveRecommendationReplacementViewportFocusAndBack(t *testing.T) {
	for _, width := range []int{800, 1120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			h := newClientHarness(t, width, 600)
			state := catalog.RecommendationState{Phase: catalog.RecommendationReady, LifecycleRevision: 1, Videos: liveGridCards(1)}
			refreshes := 0
			open := func(catalog.Entry) error { h.client.AcceptOpen(NavigationID{1, h.client.sequence + 1}); return nil }
			set := func() {
				h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, open, func(uint64, uint64) error { refreshes++; return nil }, func(uint64, uint64) error { return nil })
				h.ui.Frame()
			}
			set()
			grid := rect(t, h.harness, "推荐视频列表")
			h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
			h.ui.Frame()
			offset := h.client.feed.scroll.Y()
			before := slices.Clone(h.client.feed.cards)
			click(t, h.harness, "换一换")
			state.Refreshing = true
			set()
			if !access(t, h.harness, "换一换").Disabled || h.client.feed.scroll.Y() != offset {
				t.Fatal("pending refresh lost viewport")
			}
			state.Refreshing, state.Phase, state.Error, state.Retryable, state.LifecycleRevision = false, catalog.RecommendationFailed, catalog.Network, true, 2
			set()
			if h.client.feed.scroll.Y() != offset || !slices.Equal(before, h.client.feed.cards) || !h.ui.HasText(contentMessage(catalog.Network)) {
				t.Fatal("refresh error replaced batch/viewport")
			}
			state.Phase, state.Error, state.Retryable, state.Videos, state.LifecycleRevision = catalog.RecommendationReady, catalog.None, false, liveGridCards(13), 3
			set()
			h.ui.Frame()
			if h.client.feed.scroll.Y() != 0 || h.client.feed.cards[0].ID != "BV0000000013" || len(h.client.feed.cards) != 12 || !h.ui.Focused("换一换") || refreshes != 1 {
				t.Fatal("replacement did not reset/replace/focus", h.client.feed.scroll.Y(), h.ui.Focused("换一换"))
			}
			grid = rect(t, h.harness, "推荐视频列表")
			h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
			h.ui.Frame()
			mark := h.client.feed.bookmark()
			n := h.client.feed.index(mark.anchor) + 13
			label := fmt.Sprintf("推荐 %02d · 作者 · 00:30", n)
			card := rect(t, h.harness, label)
			h.ui.ClickAt(gui.Point{X: card.X + 20, Y: card.Y + card.H/2})
			// Route exit changes lifecycle revision but does not commit a new batch.
			state.LifecycleRevision++
			set()
			id := h.client.navigation
			h.client.Mount(id, h.view)
			h.ui.Frame()
			click(t, h.harness, "返回")
			set()
			h.ui.Frame()
			if !h.ui.Focused(label) || h.client.feed.bookmark().anchor != mark.anchor {
				t.Fatal("Back reset the committed batch anchor/focus")
			}
			// A pointer captured on an old batch control cannot activate its successor.
			r := rect(t, h.harness, "换一换")
			h.ui.Press(gui.Point{X: r.X + 10, Y: r.Y + 10}, 0)
			state.LifecycleRevision++
			set()
			h.ui.Release(gui.Point{X: r.X + 10, Y: r.Y + 10})
			h.ui.Frame()
			if refreshes != 1 {
				t.Fatal("old control capture activated replacement")
			}
		})
	}
}

func TestCanceledRecommendationReplacementRetainsViewportAcrossRouteReturn(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	state := catalog.RecommendationState{Phase: catalog.RecommendationReady, Generation: 1, LifecycleRevision: 1, Videos: liveGridCards(1)}
	set := func() {
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, nil, func(uint64, uint64) error { return nil }, nil)
		h.ui.Frame()
	}
	set()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
	h.ui.Frame()
	offset := h.client.feed.scroll.Y()
	click(t, h.harness, "换一换")
	state.Generation, state.Refreshing = 2, true
	set()
	h.client.ShowCatalog()
	state.Generation, state.LifecycleRevision, state.Refreshing = 3, 2, false
	set()
	h.client.ShowRecommendations()
	h.ui.Frame()
	if h.client.feed.scroll.Y() != offset {
		t.Fatal("canceled replacement was treated as a committed batch", offset, h.client.feed.scroll.Y())
	}
}

func TestFeedLayoutAndDurationFilterSurvivePlayerReturn(t *testing.T) {
	h := newClientHarness(t, 1400, 850)
	cards := liveGridCards(1)
	cards[0].Duration, cards[1].Duration = 10*time.Minute, 30*time.Minute
	state := catalog.RecommendationState{Phase: catalog.RecommendationReady, LifecycleRevision: 1, Videos: cards}
	open := func(entry catalog.Entry) error {
		h.client.AcceptOpen(NavigationID{1, 1})
		return nil
	}
	set := func() {
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, open, nil, nil)
		h.ui.Frame()
	}
	set()
	if h.client.feed.columns != 4 {
		t.Fatal("wide grid did not show four columns")
	}
	click(t, h.harness, "列表视图")
	click(t, h.harness, "10–30 分钟")
	set()
	if !slices.Equal(h.client.VisibleCoverIDs(), []string{"1"}) || h.client.feed.columns != 1 {
		t.Fatal("filtered list includes out-of-range videos", h.client.VisibleCoverIDs())
	}
	label := "推荐 01 · 作者 · 10:00"
	click(t, h.harness, label)
	h.client.Mount(h.client.navigation, h.view)
	h.ui.Frame()
	click(t, h.harness, "返回")
	set()
	if !h.ui.Focused(label) || !access(t, h.harness, "列表视图").Selected || !access(t, h.harness, "10–30 分钟").Selected {
		t.Fatal("return lost list selection or focus")
	}
	click(t, h.harness, "30 分钟以上")
	if !slices.Equal(h.client.VisibleCoverIDs(), []string{"2"}) {
		t.Fatal("30 minute boundary excluded")
	}
	click(t, h.harness, "全部")
	click(t, h.harness, "网格视图")
	if !slices.Equal(h.client.feed.cards, cards) || h.client.feed.columns != 4 {
		t.Fatal("could not restore original grid")
	}
}

func TestWatchPanelViewportTabsShortcutsAndReturn(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	videos := &WatchResult{Videos: liveGridCards(1)}
	panel := &WatchPanel{Result: videos}
	h.view.Panel = panel
	h.openPlayer(h.view)
	if ids := h.client.VisibleCoverIDs(); len(ids) != 0 {
		t.Fatal("offscreen recommendations acquired covers", ids)
	}
	h.ui.Scroll(gui.Point{X: 100, Y: 510}, 0, 480)
	h.ui.Frame()
	if ids := h.client.VisibleCoverIDs(); len(ids) == 0 || len(ids) >= len(videos.Videos) {
		t.Fatal("compact outer scroll did not expose a subset of covers", ids)
	}
	h.ui.Resize(1400, 850)
	h.ui.Frame()
	click(t, h.harness, "评论")
	if !panel.ShowComments || panel.Result != nil || len(h.client.VisibleCoverIDs()) != 0 {
		t.Fatal("tab switch retained old result")
	}
	panel.Result = &WatchResult{Comments: []catalog.Comment{{Author: "小猫", Message: "一条评论"}}}
	h.ui.Frame()
	if !h.ui.HasText("一条评论") {
		t.Fatal("comment missing")
	}
	click(t, h.harness, "相关推荐")
	panel.Result = videos
	h.ui.Frame()
	if len(h.client.VisibleCoverIDs()) == 0 {
		t.Fatal("no visible related covers")
	}
	visible := h.view.Danmaku.Settings().Visible
	h.ui.Key(0, gui.KeyD)
	if h.view.Danmaku.Settings().Visible == visible {
		t.Fatal("D did not toggle danmaku")
	}
	h.ui.Key(0, gui.KeyT)
	if !h.view.Theater() || len(h.client.VisibleCoverIDs()) != 0 {
		t.Fatal("theater did not hide recommendations")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.view.Theater() || !h.client.PlayerVisible() {
		t.Fatal("Escape should leave theater before leaving the player")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.client.PlayerVisible() {
		t.Fatal("Escape did not return from player")
	}
}
