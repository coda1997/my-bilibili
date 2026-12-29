package desktop

import (
	"slices"
	"testing"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

func TestLiveBrowseTabAndFollowingAuthPrompt(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()

	var actions []browse.LiveAction
	var routeChanges int
	h.client.LiveAction = func(_ browse.LiveState, action browse.LiveAction) error {
		actions = append(actions, action)
		return nil
	}
	h.client.LiveRouteChanged = func() { routeChanges++ }
	h.client.Refresh()
	h.ui.Frame()

	// Navigate via sidebar destination "直播".
	click(t, h.harness, "直播")
	if !h.client.LiveVisible() || routeChanges == 0 {
		t.Fatalf("live tab did not activate: visible=%v changes=%d", h.client.LiveVisible(), routeChanges)
	}

	// Publish recommended live rooms.
	page := &catalog.LiveListPage{
		Rooms: []catalog.LiveRoom{
			{RoomID: 10001, CreatorID: 501, Status: catalog.LiveStreaming, Online: 88000, Title: "深夜编程直播", Creator: "程序员小张", AreaName: "科技", CoverID: "live-cover-1"},
			{RoomID: 10002, CreatorID: 502, Status: catalog.LiveStreaming, WatchedText: "3.2万人看过", Title: "钢琴即兴演奏", Creator: "音乐人", AreaName: "音乐", CoverID: "live-cover-2"},
		},
	}
	h.client.SetLive(browse.LiveState{Section: browse.LiveRecommendSection, Page: page, Generation: 1, Covers: shellCovers{}})
	h.ui.Frame()

	if !h.ui.HasText("深夜编程直播") || !h.ui.HasText("钢琴即兴演奏") {
		t.Fatal("recommended live room cards did not render")
	}
	if got := h.client.VisibleCoverIDs(); !slices.Equal(got, []string{"live-cover-1", "live-cover-2"}) {
		t.Fatalf("live visible covers = %v, want [live-cover-1 live-cover-2]", got)
	}

	// Click a live room card -> dispatches LiveAction with RoomID.
	click(t, h.harness, "深夜编程直播 · 程序员小张 · 直播中")
	if len(actions) != 1 || actions[0].RoomID != 10001 {
		t.Fatalf("clicking live room card dispatched %+v", actions)
	}

	// Switch to "关注正在直播" while signed out -> prompts login.
	click(t, h.harness, "关注正在直播")
	if h.client.LiveSection() != browse.LiveFollowingSection {
		t.Fatalf("expected following live section, got %v", h.client.LiveSection())
	}
	if !h.ui.HasText("登录后查看关注主播的直播") {
		t.Fatal("signed-out live following tab missing login prompt")
	}

	// Sign in and publish followed live rooms with count badge.
	h.status.AccountPhase = account.SignedIn
	following := &catalog.LiveListPage{
		LiveCount: 2,
		Rooms: []catalog.LiveRoom{
			{RoomID: 20001, CreatorID: 601, Status: catalog.LiveStreaming, Online: 51000, Title: "关注主播开播啦", Creator: "老朋友", AreaName: "日常", CoverID: "follow-cover-1"},
		},
	}
	h.client.SetLive(browse.LiveState{Section: browse.LiveFollowingSection, Page: following, Generation: 2, Covers: shellCovers{}})
	h.client.Refresh()
	h.ui.Frame()
	if !h.ui.HasText("关注主播开播啦") || !h.ui.HasText("关注直播 (2)") {
		t.Fatal("signed-in followed live rooms or count badge did not render")
	}
}

func TestCatalogSearchLiveScopeAndOpen(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()

	h.client.ShowCatalog()
	h.ui.Frame()

	// Switch search scope to "直播间".
	click(t, h.harness, "直播间")
	h.ui.Frame()
	if !h.ui.HasText("人气直播") || !h.ui.HasText("最新开播") {
		t.Fatal("live search sort choices missing")
	}
	if h.ui.HasText("全部时长") {
		t.Fatal("VOD duration filter should be hidden in live search scope")
	}

	// Populate live room search results and verify opening dispatches catalog.LiveEntry.
	h.search.state = catalog.SearchState{
		Query:      "编程",
		Options:    catalog.SearchOptions{Live: true, Order: catalog.ByOnline},
		Phase:      catalog.SearchReady,
		Page:       1,
		TotalPages: 1,
		LiveRooms: []catalog.LiveRoom{
			{RoomID: 30001, CreatorID: 901, Status: catalog.LiveStreaming, Online: 15000, Title: "Go 语言实战直播", Creator: "Gopher", AreaName: "编程", CoverID: "search-live-1"},
		},
	}
	h.client.Catalog.Refresh()
	h.ui.Frame()

	if !h.ui.HasText("Go 语言实战直播") {
		t.Fatal("live room search result did not render")
	}
	if got := h.client.VisibleCoverIDs(); !slices.Equal(got, []string{"search-live-1"}) {
		t.Fatalf("live search visible covers = %v, want [search-live-1]", got)
	}
	click(t, h.harness, "打开直播间")
	if len(h.opened) != 1 || h.opened[0] != (catalog.Entry{Kind: catalog.LiveEntry, ID: "30001"}) {
		t.Fatalf("opened entries = %+v, want LiveEntry 30001", h.opened)
	}
}
