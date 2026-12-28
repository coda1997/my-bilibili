package desktop

import (
	"fmt"
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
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
		h.client.SetRecommendationFeed(1, state, eligible, notice, shellCovers{}, nil, refresh, retry, nil)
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
	const notice = "正在切换账号，请稍候。"
	set(false, notice)
	if len(h.client.VisibleCoverIDs()) != 0 || !h.ui.HasText(notice) {
		t.Fatal("ineligible notice/cover isolation")
	}
	if !access(t, h.harness, "推荐").Selected {
		t.Fatal("ineligible route disappeared")
	}
	click(t, h.harness, "视频搜索")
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
				h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, open, func(uint64, uint64) error { refreshes++; return nil }, func(uint64, uint64) error { return nil }, nil)
				h.ui.Frame()
			}
			set()
			grid := rect(t, h.harness, "推荐视频列表")
			h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
			h.ui.Frame()
			offset := h.client.feed.Offset()
			before := h.client.feed.Cards()
			click(t, h.harness, "换一换")
			state.Refreshing = true
			set()
			if !access(t, h.harness, "换一换").Disabled || h.client.feed.Offset() != offset {
				t.Fatal("pending refresh lost viewport")
			}
			if pending := rect(t, h.harness, "推荐视频列表"); pending != grid {
				t.Fatalf("refresh shifted cards from %+v to %+v", grid, pending)
			}
			state.Refreshing, state.Phase, state.Error, state.Retryable, state.LifecycleRevision = false, catalog.RecommendationFailed, catalog.Network, true, 2
			set()
			if h.client.feed.Offset() != offset || !slices.Equal(before, h.client.feed.Cards()) || !h.ui.HasText(feedback.ContentMessage(catalog.Network)) {
				t.Fatal("refresh error replaced batch/viewport")
			}
			state.Phase, state.Error, state.Retryable, state.Videos, state.LifecycleRevision = catalog.RecommendationReady, catalog.None, false, liveGridCards(13), 3
			set()
			h.ui.Frame()
			if h.client.feed.Offset() != 0 || h.client.feed.Cards()[0].ID != "BV0000000013" || len(h.client.feed.Cards()) != 12 || !h.ui.Focused("换一换") || refreshes != 1 {
				t.Fatal("replacement did not reset/replace/focus", h.client.feed.Offset(), h.ui.Focused("换一换"))
			}
			grid = rect(t, h.harness, "推荐视频列表")
			h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
			h.ui.Frame()
			mark := h.client.feed.Bookmark()
			n := h.client.feed.Index(mark.Anchor) + 13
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
			if !h.ui.Focused(label) || h.client.feed.Bookmark().Anchor != mark.Anchor {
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

func TestFeedLayoutSwitchKeepsFirstVisibleVideo(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 620)
	h.ui.Frame()
	first := h.client.VisibleCoverIDs()[0]
	if first == "1" {
		t.Fatal("fixture did not scroll")
	}
	for _, layout := range []string{"列表视图", "网格视图"} {
		click(t, h.harness, layout)
		h.ui.Frame()
		if visible := h.client.VisibleCoverIDs(); !slices.Contains(visible, first) {
			t.Fatalf("%s lost video %s, visible %v", layout, first, visible)
		}
	}
	h.ui.Resize(1120, 600)
	h.ui.Frame()
	if visible := h.client.VisibleCoverIDs(); !slices.Contains(visible, first) {
		t.Fatalf("resize lost video %s, visible %v", first, visible)
	}
}

func TestLibraryListAccessibleNameFollowsSection(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	page := &catalog.LibraryPage{Videos: []catalog.LibraryVideo{{Summary: liveGridCards(1)[0]}}}
	for _, tc := range []struct {
		tab     clientRoute
		section catalog.LibrarySection
		label   string
	}{
		{followingTab, catalog.Following, "关注动态列表"},
		{favoritesTab, catalog.Favorites, "我的收藏列表"},
		{laterTab, catalog.WatchLater, "稍后再看列表"},
		{cloudTab, catalog.CloudHistory, "B 站历史列表"},
	} {
		h.client.show(tc.tab)
		h.client.SetLibrary(browse.State{Section: tc.section, Page: page, Covers: shellCovers{}})
		h.ui.Frame()
		if tc.tab != cloudTab {
			title := libraryTitle(tc.tab)
			if heading, ok := h.ui.AccessByRole(gui.RoleText, title); !ok || heading.Bounds.Y >= ToolbarHeight {
				t.Errorf("missing toolbar heading %q", title)
			}
			for _, name := range []string{"关注动态", "我的收藏", "稍后再看"} {
				if tab, ok := h.ui.AccessByRole(gui.RoleTab, name); !ok || tab.Selected != (name == title) {
					t.Errorf("incorrect sidebar selection %q for %q", name, title)
				}
			}
		}
		if list, ok := h.ui.AccessNamed(tc.label); !ok || list.Offscreen {
			t.Errorf("missing visible list named %q", tc.label)
		}
	}
}

func TestLibraryTabRestoresScrollOnlyWithinScope(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	page := &catalog.LibraryPage{Folder: 1}
	for _, card := range liveGridCards(1) {
		page.Videos = append(page.Videos, catalog.LibraryVideo{Summary: card})
	}
	favorites := func() {
		h.client.show(favoritesTab)
		h.client.SetLibrary(browse.State{Section: catalog.Favorites, Page: page, Covers: shellCovers{}})
		h.ui.Frame()
	}
	favorites()
	grid := rect(t, h.harness, "我的收藏列表")
	h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 620)
	h.ui.Frame()
	before := h.client.VisibleCoverIDs()[0]
	h.client.show(laterTab)
	h.client.SetLibrary(browse.State{Section: catalog.WatchLater, Page: &catalog.LibraryPage{}})
	h.ui.Frame()
	favorites()
	if before == "1" || h.client.VisibleCoverIDs()[0] != before {
		t.Fatal("lost the favorites scroll offset")
	}
	h.client.SetLibrary(browse.State{})
	favorites()
	if h.client.VisibleCoverIDs()[0] != "1" {
		t.Fatal("restored scroll across account scopes")
	}
}

func TestLongFolderNameAvailableInHeaderAndMenu(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	const name = "Folder 2026 · 长收藏夹名 · Travel and documentary videos for the weekend · 01"
	page := &catalog.LibraryPage{Folder: 1, Folders: []catalog.Folder{{ID: 1, Title: name}}}
	h.client.show(favoritesTab)
	h.client.SetLibrary(browse.State{Section: catalog.Favorites, Page: page})
	h.ui.Frame()
	trigger := access(t, h.harness, "切换收藏夹")
	if trigger.Description != name || !trigger.Bounds.Intersect(rect(t, h.harness, "刷新")).Empty() {
		t.Fatalf("folder description=%q trigger=%v refresh=%v", trigger.Description, trigger.Bounds, rect(t, h.harness, "刷新"))
	}

	click(t, h.harness, "切换收藏夹")
	option := access(t, h.harness, name)
	if !option.Selected || option.Offscreen || option.Bounds.X+option.Bounds.W > 800 {
		t.Fatal("selected folder is not visible in the menu")
	}
	h.ui.MoveTo(option.Bounds.Center())
	h.ui.Advance(time.Second)
	if _, ok := h.ui.AccessByRole(gui.RoleTooltip, name); !ok {
		t.Fatal("cannot inspect the full folder name")
	}
}

func TestLibraryDestructiveControlsRequireFreshConfirmation(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	var changes []catalog.LibraryChange
	h.client.LibraryAction = func(_ browse.State, a browse.Action) error { changes = append(changes, a.Change); return nil }
	for _, tc := range []struct {
		tab           clientRoute
		open, confirm string
		kind          catalog.LibraryOperation
	}{
		{cloudTab, "清空历史", "确认清空", catalog.ClearHistory},
		{laterTab, "清空稍后再看", "确认清空", catalog.ClearWatchLater},
		{laterTab, "清除已观看", "确认", catalog.RemoveWatched},
		{favoritesTab, "删除收藏夹", "确认删除", catalog.DeleteFolder},
	} {
		h.client.show(tc.tab)
		state := browse.State{Section: h.client.LibrarySection(), Page: &catalog.LibraryPage{}}
		if tc.tab == favoritesTab {
			state.Page.Folders = []catalog.Folder{{ID: 1, Title: "默认收藏夹"}, {ID: 2, Title: "旅行", Custom: true}}
			state.Page.Folder = 1
			h.client.SetLibrary(state)
			h.ui.Frame()
			click(t, h.harness, "管理")
			if !access(t, h.harness, "删除收藏夹").Disabled {
				t.Fatal("default folder is deletable")
			}
			h.ui.Key(0, gui.KeyEscape)
			state.Page = &catalog.LibraryPage{Folder: 2, Folders: state.Page.Folders}
		}
		h.client.SetLibrary(state)
		h.ui.Frame()
		open := func() {
			if tc.tab == favoritesTab {
				click(t, h.harness, "管理")
			}
			click(t, h.harness, tc.open)
			h.ui.Frame()
			if !h.ui.Focused("取消") || len(changes) != 0 {
				t.Fatal("unsafe default action", tc.open, changes)
			}
		}
		open()
		click(t, h.harness, "取消")
		open()
		click(t, h.harness, tc.confirm)
		if len(changes) != 1 || changes[0].Kind != tc.kind || changes[0].Folder != state.Page.Folder {
			t.Fatal(tc.open, changes)
		}
		changes = nil
	}
	click(t, h.harness, "管理")
	click(t, h.harness, "删除收藏夹")
	h.client.SetScope(2)
	h.ui.Frame()
	if _, ok := h.ui.Find("确认删除"); ok || len(changes) != 0 {
		t.Fatal("old account retained a destructive dialog")
	}
}

func TestLibraryFolderToolsAndBatchSelection(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	var change catalog.LibraryChange
	h.client.LibraryAction = func(_ browse.State, a browse.Action) error { change = a.Change; return nil }
	h.client.show(favoritesTab)
	p := &catalog.LibraryPage{Folder: 2, Folders: []catalog.Folder{{ID: 1, Title: "默认收藏夹"}, {ID: 2, Title: "旅行", Custom: true}}, LibraryFilter: catalog.LibraryFilter{Keyword: "推荐"}}
	for i, v := range liveGridCards(1) {
		p.Videos = append(p.Videos, catalog.LibraryVideo{Summary: v, ArchiveID: int64(100 + i)})
	}
	h.client.SetLibrary(browse.State{Section: catalog.Favorites, Page: p, Covers: shellCovers{}})
	for _, width := range []int{800, 1120} {
		h.ui.Resize(float32(width), 600)
		h.ui.Frame()
		var prev gui.Rect
		for _, label := range []string{"切换收藏夹", "夹内搜索", "夹内搜索并筛选", "清除筛选", "最近收藏", "管理", "刷新"} {
			r := rect(t, h.harness, label)
			if r.X+r.W > float32(width) || !prev.Intersect(r).Empty() {
				t.Fatal("overlapping tools", width, label, prev, r)
			}
			prev = r
		}
	}
	click(t, h.harness, "管理")
	click(t, h.harness, "新建收藏夹")
	if !access(t, h.harness, "保存").Disabled {
		t.Fatal("accepted empty name")
	}
	click(t, h.harness, "收藏夹名称")
	h.ui.Type("周末")
	click(t, h.harness, "简介（选填）")
	h.ui.Type("稍后出发")
	click(t, h.harness, "设为私密（仅自己可见）")
	click(t, h.harness, "保存")
	if change.Kind != catalog.CreateFolder || change.Title != "周末" || change.Intro != "稍后出发" || !change.Private {
		t.Fatal(change)
	}
	click(t, h.harness, "管理")
	click(t, h.harness, "批量移出")
	if !access(t, h.harness, "确认移出").Disabled {
		t.Fatal("accepted empty selection")
	}
	click(t, h.harness, "推荐 01")
	click(t, h.harness, "推荐 03")
	click(t, h.harness, "确认移出")
	if change.Kind != catalog.RemoveFavorites || change.Folder != 2 || !slices.Equal(change.Archives, []int64{100, 102}) {
		t.Fatal(change)
	}
}

func TestLibraryLoadingDoesNotMoveCurrentPage(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	h.client.show(favoritesTab)
	state := browse.State{Section: catalog.Favorites, Loading: true, Covers: shellCovers{}}
	set := func() {
		h.client.SetLibrary(state)
		h.ui.Frame()
	}
	set()
	if !h.ui.HasText("正在加载我的收藏") || len(h.client.VisibleCoverIDs()) != 0 {
		t.Fatal("initial loading exposed covers or lost progress feedback")
	}
	state.Loading = false
	state.Page = &catalog.LibraryPage{Folder: 1}
	set()
	if !h.ui.HasText("这个收藏夹里还没有视频") {
		t.Fatal("missing empty folder feedback")
	}
	state.Page = &catalog.LibraryPage{Folder: 1, Next: catalog.LibraryRequest{Section: catalog.Favorites, Folder: 1, Page: 2}}
	set()
	if !h.ui.HasText("加载更多") || h.ui.HasText("下一页") {
		t.Fatal("empty page with a cursor lost the manual continuation")
	}
	state.Page = &catalog.LibraryPage{Folder: 1, Videos: []catalog.LibraryVideo{{Summary: liveGridCards(1)[0]}}}
	set()
	const card = "推荐 01 · 作者 · 00:30"
	before := rect(t, h.harness, card)
	state.Loading = true
	set()
	if rect(t, h.harness, card) != before || !access(t, h.harness, card).Disabled {
		t.Fatal("refresh moved or enabled a pending library card", before, rect(t, h.harness, card), access(t, h.harness, card).Disabled)
	}
}

func TestCanceledRecommendationReplacementRetainsViewportAcrossRouteReturn(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	state := catalog.RecommendationState{Phase: catalog.RecommendationReady, Generation: 1, LifecycleRevision: 1, Videos: liveGridCards(1)}
	set := func() {
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, nil, func(uint64, uint64) error { return nil }, nil, nil)
		h.ui.Frame()
	}
	set()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 3000)
	h.ui.Frame()
	offset := h.client.feed.Offset()
	click(t, h.harness, "换一换")
	state.Generation, state.Refreshing = 2, true
	set()
	if h.client.feed.Offset() != offset {
		t.Fatal("pending replacement collapsed the bottom row")
	}
	h.client.ShowCatalog()
	state.Generation, state.LifecycleRevision, state.Refreshing = 3, 2, false
	set()
	h.client.ShowRecommendations()
	h.ui.Frame()
	if h.client.feed.Offset() != offset {
		t.Fatal("canceled replacement was treated as a committed batch", offset, h.client.feed.Offset())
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
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, open, nil, nil, nil)
		h.ui.Frame()
	}
	set()
	if h.client.feed.Bookmark().Columns != 4 {
		t.Fatal("wide grid did not show four columns")
	}
	click(t, h.harness, "列表视图")
	click(t, h.harness, "10–30 分钟")
	set()
	if !slices.Equal(h.client.VisibleCoverIDs(), []string{"1"}) || h.client.feed.Bookmark().Columns != 1 {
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
	if !slices.Equal(h.client.feed.Cards(), cards) || h.client.feed.Bookmark().Columns != 4 {
		t.Fatal("could not restore original grid")
	}
}

func TestDanmakuErrorPopupFitsBetweenToolbarAndSeekBar(t *testing.T) {
	for _, width := range []int{800, 1120} {
		h := newClientHarness(t, width, 600)
		h.view.Panel = &playerview.WatchPanel{}
		h.view.DanmakuError = catalog.Network
		retries := 0
		h.view.RetryDanmaku = func() error { retries++; return nil }
		h.openPlayer(h.view)
		click(t, h.harness, "弹幕设置")
		var panel gui.Rect
		for _, node := range h.ui.AccessAll() {
			if node.Role == gui.RolePopup {
				panel = node.Bounds
			}
		}
		video := rect(t, h.harness, "视频画面")
		seek := rect(t, h.harness, "播放进度")
		if panel.Y < video.Y || panel.Y+panel.H > seek.Y {
			t.Fatalf("%d: popup %+v outside video top %v and seek %v", width, panel, video.Y, seek.Y)
		}
		for _, label := range []string{"显示弹幕", "弹幕不透明度", "弹幕字号", "弹幕滚动速度", "当前弹幕加载未完成。网络暂时不可用，请重试。", "重试弹幕"} {
			control := rect(t, h.harness, label)
			if control.Y < panel.Y || control.Y+control.H > panel.Y+panel.H || control.X < panel.X || control.X+control.W > panel.X+panel.W {
				t.Fatalf("%s clipped: %+v inside %+v", label, control, panel)
			}
		}
		click(t, h.harness, "重试弹幕")
		if retries != 1 {
			t.Fatalf("got %d retries", retries)
		}
	}
}

func TestWatchPanelViewportTabsShortcutsAndReturn(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	videos := &playerview.WatchResult{Videos: liveGridCards(1)}
	panel := &playerview.WatchPanel{Result: videos}
	h.view.Panel = panel
	h.openPlayer(h.view)
	originalVideo := rect(t, h.harness, "视频画面")
	var visibleCovers []string
	for _, item := range videos.Videos {
		bounds := rect(t, h.harness, item.Title+" · "+item.Creator)
		if bounds.Y < 600 && bounds.Y+bounds.H > originalVideo.Y+originalVideo.H {
			visibleCovers = append(visibleCovers, item.CoverID)
		}
	}
	if ids := h.client.VisibleCoverIDs(); !slices.Equal(ids, visibleCovers) {
		t.Fatal("offscreen recommendations acquired covers", ids, visibleCovers)
	}
	h.ui.Scroll(gui.Point{X: 100, Y: 510}, 0, 480)
	h.ui.Frame()
	if ids := h.client.VisibleCoverIDs(); len(ids) == 0 || len(ids) >= len(videos.Videos) {
		t.Fatal("compact outer scroll did not expose a subset of covers", ids)
	}
	if rect(t, h.harness, "视频画面") != originalVideo {
		t.Fatal("compact scrolling moved video out of view")
	}
	h.ui.Resize(1400, 850)
	h.ui.Frame()
	click(t, h.harness, "评论")
	if !panel.ShowComments || panel.Result != nil || len(h.client.VisibleCoverIDs()) != 0 {
		t.Fatal("tab switch retained old result")
	}
	panel.Result = &playerview.WatchResult{Comments: []catalog.Comment{{Author: "小猫", Message: "一条评论"}}}
	h.ui.Frame()
	if !h.ui.HasText("一条评论") {
		t.Fatal("comment missing")
	}
	click(t, h.harness, "相关推荐")
	if panel.Result != videos || len(h.client.VisibleCoverIDs()) == 0 {
		t.Fatal("previously read recommendations were not immediately available")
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

func TestDurationFilterSurvivesEmptyRefresh(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	state := catalog.RecommendationState{Phase: catalog.RecommendationReady, LifecycleRevision: 1, Videos: liveGridCards(1)}
	set := func() {
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, nil, func(uint64, uint64) error { return nil }, nil, nil)
		h.ui.Frame()
	}
	set()
	click(t, h.harness, "全部时长")
	click(t, h.harness, "30 分钟以上")
	state.LifecycleRevision++
	state.Videos = liveGridCards(15)
	set()
	if len(h.client.feed.Cards()) != 0 || !h.ui.HasText("本批暂无「30 分钟以上」的视频") {
		t.Fatal("empty refresh lost duration filter")
	}
	state.Videos[0].Duration = time.Hour
	state.LifecycleRevision++
	set()
	if len(h.client.feed.Cards()) != 1 || !access(t, h.harness, "30 分钟以上").Selected {
		t.Fatal("refresh did not apply duration filter")
	}
	state.Videos = liveGridCards(30)
	state.LifecycleRevision++
	set()
	click(t, h.harness, "查看全部")
	if len(h.client.feed.Cards()) != 12 {
		t.Fatal("clear did not restore videos")
	}
}

func TestFeedManualContinuationForEmptyFilterAndRetry(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	state := catalog.RecommendationState{Phase: catalog.RecommendationReady, BatchRevision: 1, LifecycleRevision: 1, Videos: liveGridCards(1)[:1], HasMore: true}
	requests, retries := 0, 0
	set := func() {
		h.client.SetRecommendationFeed(1, state, true, "", shellCovers{}, nil, nil,
			func(uint64, uint64) error { retries++; return nil },
			func(uint64, uint64) error { requests++; return nil })
		h.ui.Frame()
	}
	set()
	if requests != 0 || access(t, h.harness, "加载更多").Offscreen {
		t.Fatal("short feed must offer manual continuation without fetching")
	}
	click(t, h.harness, "全部时长")
	click(t, h.harness, "30 分钟以上")
	if !h.ui.HasText("查看全部") || requests != 0 {
		t.Fatal("empty filter auto-fetched or hid clear action")
	}
	click(t, h.harness, "加载更多")
	if requests != 1 || !h.ui.HasText("正在加载更多") {
		t.Fatal("manual append missing")
	}
	state.LifecycleRevision++
	state.AppendFailed, state.Retryable, state.Error = true, true, catalog.Network
	set()
	click(t, h.harness, "查看全部")
	for range 3 {
		h.ui.Scroll(rect(t, h.harness, "推荐视频列表").Center(), 0, 500)
		h.ui.Frame()
	}
	if !h.ui.HasText("推荐 01") || requests != 1 || retries != 0 || !h.ui.HasText(feedback.ContentMessage(catalog.Network)) {
		t.Fatal("error lost the first card or retried automatically")
	}
	click(t, h.harness, "重试")
	if requests != 1 || retries != 1 {
		t.Fatal("wrong retry intent")
	}
}

func TestSidebarToggleHasStablePositionDuringPlayback(t *testing.T) {
	const controlsRight = 80
	for _, width := range []int{800, 1120} {
		h := newClientHarness(t, width, 600)
		h.ui.SetTitleBar(gui.TitleBar{Left: controlsRight, Height: ToolbarHeight})
		h.ui.Frame()
		toggle := rect(t, h.harness, "切换侧栏")
		h.openPlayer(h.view)
		back := rect(t, h.harness, "返回")
		history := rect(t, h.harness, "历史")
		if gap := toggle.X - controlsRight; gap < 8 || gap > 16 {
			t.Fatalf("%d pt window: gap after window controls = %g", width, gap)
		}
		if back.X-toggle.X-toggle.W != 8 || history.X-back.X-back.W != 8 || toggle.Y != back.Y || back.Y != history.Y {
			t.Fatalf("%d pt window: uneven player controls %v %v %v", width, toggle, back, history)
		}
		for range 2 {
			if r := rect(t, h.harness, "切换侧栏"); r != toggle || toggle.X+toggle.W > rect(t, h.harness, "返回").X {
				t.Fatalf("sidebar toggle moved from %v to %v", toggle, r)
			}
			click(t, h.harness, "切换侧栏")
		}
		if rect(t, h.harness, "返回") != back || rect(t, h.harness, "历史") != history {
			t.Fatalf("%d pt window: player controls shifted after collapsing sidebar", width)
		}
	}
}

func TestFeedDanmakuAndAuthorAction(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	cards := liveGridCards(1)
	cards[0].CreatorID = 123
	cards[0].Danmaku = 311
	var author int64
	h.client.OpenCreator = func(id int64) error { author = id; return nil }
	h.client.SetRecommendations(cards, shellCovers{}, func(e catalog.Entry) error { h.opened = append(h.opened, e); return nil })
	h.ui.Frame()
	if !h.ui.HasText("311 弹幕") {
		t.Fatal("missing danmaku")
	}
	click(t, h.harness, "查看作者的投稿")
	if author != 123 || len(h.opened) > 0 {
		t.Fatal("creator click started playback or lost identity")
	}
	click(t, h.harness, "推荐 01 · 作者 · 00:30")
	if len(h.opened) != 1 {
		t.Fatal("card no longer plays")
	}
}

func TestSelectedDurationRetainsBackgroundOnHover(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	for _, dark := range []bool{false, true} {
		h.ui.SetDark(dark)
		for _, contrast := range []bool{false, true} {
			h.ui.SetPreferences(gui.Preferences{HighContrast: contrast})
			h.ui.Frame()
			for _, label := range []string{"10 分钟内", "10–30 分钟", "30 分钟以上", "全部"} {
				click(t, h.harness, label)
				r := rect(t, h.harness, label)
				x, y := int(r.X+6), int(r.Center().Y)
				h.ui.MoveTo(gui.Point{})
				h.ui.Frame()
				bg := h.ui.Image().RGBAAt(x, y)
				if err := h.ui.Hover(label); err != nil {
					t.Fatal(err)
				}
				h.ui.Frame()
				hovered := h.ui.Image().RGBAAt(x, y)
				if !access(t, h.harness, label).Selected || bg != hovered || bg.A == 0 {
					t.Fatalf("%s background changed on hover %v to %v", label, bg, hovered)
				}
			}
		}
	}
}
