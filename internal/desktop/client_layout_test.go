package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
)

func checkLayoutBindings(t *testing.T, ui *gui.Tester) {
	t.Helper()
	if len(ui.Untracked())+len(ui.OwnedWrites())+len(ui.DisposedMemos()) != 0 {
		t.Error(ui.Untracked(), ui.OwnedWrites(), ui.DisposedMemos())
	}
}

func controlFitsVideo(r, video gui.Rect) bool {
	// Compare edges directly: Intersect can round fractional DIP widths and heights.
	const tolerance = .01
	return r.W > 0 && r.H > 0 &&
		r.X >= video.X-tolerance && r.Y >= video.Y-tolerance &&
		r.X+r.W <= video.X+video.W+tolerance && r.Y+r.H <= video.Y+video.H+tolerance
}

func TestControlFitsVideo(t *testing.T) {
	video := gui.Rect{X: 20, Y: 60, W: 760, H: 297}
	for _, tc := range []struct {
		name string
		r    gui.Rect
		want bool
	}{
		{"macOS fractional width", gui.Rect{X: 260.89294, Y: 307, W: 33.797665, H: 32}, true},
		{"within tolerance", gui.Rect{X: 19.995, Y: 59.995, W: 32, H: 32}, true},
		{"top left at tolerance", gui.Rect{X: 19.99, Y: 59.99, W: 32, H: 32}, true},
		{"bottom right at tolerance", gui.Rect{X: 748.01, Y: 325.01, W: 32, H: 32}, true},
		{"left overflow", gui.Rect{X: 19.989, Y: 100, W: 32, H: 32}, false},
		{"top overflow", gui.Rect{X: 100, Y: 59.989, W: 32, H: 32}, false},
		{"right overflow", gui.Rect{X: 748.011, Y: 100, W: 32, H: 32}, false},
		{"bottom overflow", gui.Rect{X: 100, Y: 325.011, W: 32, H: 32}, false},
		{"zero width", gui.Rect{X: 100, Y: 100, W: 0, H: 32}, false},
		{"zero height", gui.Rect{X: 100, Y: 100, W: 32, H: 0}, false},
		{"negative width", gui.Rect{X: 100, Y: 100, W: -1, H: 32}, false},
		{"negative height", gui.Rect{X: 100, Y: 100, W: 32, H: -1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := controlFitsVideo(tc.r, video); got != tc.want {
				t.Errorf("controlFitsVideo(%v, %v) = %t, want %t", tc.r, video, got, tc.want)
			}
		})
	}
}

func TestNarrowQualityWithLongDurationAndParts(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	s := &h.player.Current
	s.Playback.Position, s.Playback.Duration = 101*time.Hour, 120*time.Hour
	const name, dimensions = "1080P 60帧", "1920×1080"
	const label = name + "（" + dimensions + "）"
	s.Qualities[0].Label = label
	h.view.Panel = &playerview.WatchPanel{Result: &playerview.WatchResult{}}
	h.openPlayer(h.view)
	for _, sidebar := range []bool{false, true} {
		if sidebar {
			click(t, h.harness, "切换侧栏")
		}
		h.ui.Advance(300 * time.Millisecond)
		if !slices.Contains(h.ui.Texts(), name) || h.ui.HasText(dimensions) {
			t.Fatal("narrow controls should show only the quality name", h.ui.Texts())
		}
		video := rect(t, h.harness, "视频画面")
		var controls []gui.Rect
		for _, text := range []string{"101:00:00 / 120:00:00", "下一集", "分集", "画质", "静音", "音量", "全屏"} {
			r := rect(t, h.harness, text)
			if !controlFitsVideo(r, video) {
				t.Fatalf("%s outside %v: %v", text, video, r)
			}
			for _, other := range controls {
				if !r.Intersect(other).Empty() {
					t.Fatalf("%s overlaps %v", text, other)
				}
			}
			controls = append(controls, r)
		}
		if rect(t, h.harness, "音量").Center().Y != rect(t, h.harness, "静音").Center().Y {
			t.Fatal("volume is no longer centered on mute")
		}
		click(t, h.harness, "画质")
		if !h.ui.HasText(dimensions) || !access(t, h.harness, label+" · 当前播放").Selected {
			t.Fatal("menu lost the complete quality")
		}
		h.ui.Key(0, gui.KeyEscape)
	}
}

func TestSearchResizeWhileEditingScrolledResults(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.search.state.Query = "推荐"
	h.search.state.Results = append(liveGridCards(1), liveGridCards(13)...)
	h.search.state.Results[10].Views = 100
	h.ui.Frame()
	click(t, h.harness, "最多播放")
	if h.search.state.Options.Order != catalog.ByViews || !slices.Equal(h.search.calls, []string{"search:推荐"}) {
		t.Fatal("expected a new sort request")
	}
	h.search.calls = nil
	rows := h.search.state.Results
	h.search.state.Results, h.search.state.Phase = nil, catalog.SearchLoading
	h.ui.Frame()
	rows[0], rows[10] = rows[10], rows[0]
	h.search.state.Results, h.search.state.Phase = rows, catalog.SearchReady
	h.ui.Frame()
	if ids := h.client.VisibleCoverIDs(); len(ids) == 0 || ids[0] != "11" {
		t.Fatal("expected most viewed result first", ids)
	}
	list := rect(t, h.harness, "搜索结果")
	h.ui.Scroll(list.Center(), 0, 630)
	h.ui.Frame()
	before := h.client.VisibleCoverIDs()
	if len(before) < 2 || slices.Contains(before, "11") {
		t.Fatal("fixture did not scroll past the most viewed result", before)
	}
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Type("旅行")
	h.ui.Key(0, gui.KeyDown)
	for _, width := range []float32{999, 800, 1000, 1120} {
		h.ui.Resize(width, 600)
		ids := h.client.VisibleCoverIDs()
		if !h.ui.Focused(toolbarLabel) || !h.ui.HasText("「推荐」") || !slices.Contains(ids, before[1]) {
			t.Fatalf("width %v lost editor or committed viewport: %v -> %v", width, before, ids)
		}
	}
	h.ui.Resize(1120, 760)
	if ids := h.client.VisibleCoverIDs(); !slices.Equal(ids, before) || len(h.search.calls) != 0 {
		t.Fatalf("resize changed results or submitted input: %v -> %v, calls %v", before, ids, h.search.calls)
	}
	h.ui.Key(0, gui.KeyEnter)
	if !slices.Equal(h.search.calls, []string{"search:旅行记录"}) {
		t.Fatal("resize lost the selected suggestion", h.search.calls)
	}
}

func TestSearchReturnAfterWindowReflow(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.search.state.Query = "推荐"
	h.search.state.Results = append(liveGridCards(1), liveGridCards(13)...)
	h.onOpen = func(entry catalog.Entry) error {
		h.client.AcceptOpenEntry(NavigationID{1, h.client.sequence + 1}, entry)
		return nil
	}
	h.ui.Frame()
	list := rect(t, h.harness, "搜索结果")
	h.ui.Scroll(list.Center(), 0, 1260)
	h.ui.Frame()
	h.ui.ClickAt(list.Center())
	if len(h.opened) != 1 || h.opened[0].ID == string(h.search.state.Results[0].ID) {
		t.Fatal("did not open a scrolled search result", h.opened)
	}
	h.ui.Resize(800, 760)
	click(t, h.harness, "返回")
	h.ui.Frame()
	if !slices.ContainsFunc(h.ui.AccessAll(), func(a gui.AccessInfo) bool {
		return a.Name == "播放视频" && a.Focused && a.Bounds.H >= 28
	}) {
		t.Fatalf("return lost %v: %v", h.opened[0], h.client.VisibleCoverIDs())
	}
	h.ui.Resize(1120, 760)
	h.ui.Key(0, gui.KeyEnter)
	if len(h.opened) != 2 || h.opened[1] != h.opened[0] {
		t.Fatal("resize lost search focus", h.opened)
	}
}

func TestHistoryReflowAfterReturningToScrolledRecord(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.status.AccountPhase = account.SignedIn
	page := &catalog.LibraryPage{}
	for _, card := range append(liveGridCards(1), liveGridCards(13)...) {
		page.Videos = append(page.Videos, catalog.LibraryVideo{Summary: card, Position: 17 * time.Second})
	}
	var opened []catalog.VideoID
	h.client.LibraryAction = func(_ browse.State, action browse.Action) error {
		opened = append(opened, action.Video)
		h.client.AcceptOpen(NavigationID{1, h.client.sequence + 1})
		return nil
	}
	click(t, h.harness, "历史")
	h.client.SetLibrary(browse.State{Section: catalog.CloudHistory, Page: page, Covers: shellCovers{}})
	h.ui.Frame()
	list := rect(t, h.harness, "B 站历史列表")
	h.ui.Scroll(list.Center(), 0, 940)
	h.ui.Frame()
	for _, a := range h.ui.AccessAll() {
		if strings.HasPrefix(a.Name, "推荐 ") && a.Bounds.H >= 80 && list.Contains(a.Bounds.Center()) {
			h.ui.ClickAt(a.Bounds.Center())
			break
		}
	}
	if len(opened) != 1 || opened[0] == page.Videos[0].ID {
		t.Fatal("did not open a scrolled cloud record", opened)
	}
	h.ui.Resize(800, 600)
	click(t, h.harness, "返回")
	h.ui.Frame()
	h.ui.Resize(1120, 760)
	h.ui.Resize(800, 600)
	h.ui.Key(0, gui.KeyEnter)
	if len(opened) != 2 || opened[1] != opened[0] {
		t.Fatalf("reflow moved focus to another video: %v", opened)
	}
}

func TestTheaterHandoffTracksPictureAndLastInput(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.view.Panel = &playerview.WatchPanel{}
	h.openPlayer(h.view)
	picture := func() gui.Rect { return rect(t, h.harness, "视频画面") }
	check := func() {
		t.Helper()
		if !h.ui.HasText("00:01 / 00:10") || h.player.Current.Volume != .2 || h.player.Current.DesiredPlaying {
			t.Fatal("playback state changed")
		}
		count := 0
		for _, text := range h.ui.Texts() {
			if text == h.player.Current.Video.Title {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("got %d video titles: %v", count, h.ui.Texts())
		}
		video, surface := picture(), rect(t, h.harness, "Injected surface")
		if math.Abs(float64(surface.W*9/16-surface.H)) > 1 || math.Abs(float64(surface.Center().X-video.Center().X)) > 1 || math.Abs(float64(surface.Center().Y-video.Center().Y)) > 1 {
			t.Fatalf("picture stretched or off center: %v in %v", surface, video)
		}
		if mute := rect(t, h.harness, "静音"); !video.Contains(mute.Center()) {
			t.Fatalf("control outside video: %v in %v", mute, video)
		}
	}
	initial := picture()
	click(t, h.harness, "剧场模式")
	check()
	h.ui.Advance(85 * time.Millisecond)
	mid := picture()
	if mid.W <= initial.W || mid.W >= 1120 {
		t.Fatalf("no intermediate picture: %v -> %v", initial, mid)
	}
	check()
	click(t, h.harness, "退出剧场模式")
	check()
	if title := rect(t, h.harness, h.player.Current.Video.Title); title.Y < picture().Y+picture().H && title.Y >= picture().Y {
		t.Fatal("shrinking picture covered the only title", title)
	}
	if math.Abs(float64(mid.W-picture().W)) > 1 {
		t.Fatalf("jump on reverse: %v -> %v", mid, picture())
	}
	h.ui.Advance(220 * time.Millisecond)
	if picture() != initial {
		t.Fatal("did not restore the original layout", picture())
	}
	h.ui.Key(0, gui.KeyT)
	h.ui.Advance(50 * time.Millisecond)
	h.ui.Key(0, gui.KeyT)
	h.ui.Key(0, gui.KeyT)
	h.ui.Resize(800, 600)
	check()
	if picture().W != 800 {
		t.Fatal("resize left a queued animation")
	}
	click(t, h.harness, "切换侧栏")
	h.ui.Resize(1120, 760)
	h.ui.Advance(220 * time.Millisecond)
	check()
	if r := picture(); !h.view.Theater() || r.X <= 0 || r.X+r.W != 1120 {
		t.Fatalf("theater did not fill the space next to the sidebar: %+v", r)
	}
	click(t, h.harness, "切换侧栏")
	h.ui.Resize(800, 600)
	h.ui.Advance(220 * time.Millisecond)
	h.ui.Key(0, gui.KeyEscape)
	h.ui.Advance(230 * time.Millisecond)
	check()
	if h.view.Theater() || !h.client.PlayerVisible() || len(h.player.Calls) != 0 {
		t.Fatal("layout changed playback or navigation", h.player.Calls)
	}
	h.ui.Key(0, gui.KeyT)
	h.ui.Advance(90 * time.Millisecond)
	click(t, h.harness, "静音")
	if len(h.player.Calls) != 1 {
		t.Fatal("in-flight mute did not receive click")
	}
	h.ui.Advance(200 * time.Millisecond)
	h.ui.SetReduceMotion(true)
	h.ui.Key(0, gui.KeyEscape)
	if picture().W != 760 {
		t.Fatal("reduced motion did not restore immediately")
	}

	h.ui.Key(0, gui.KeyT)
	if picture().W != 800 {
		t.Fatal("reduced motion did not switch immediately")
	}
}

func TestWatchColumnsHoldAcrossSmallResizes(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.view.Panel = &playerview.WatchPanel{ShowComments: true, Result: &playerview.WatchResult{Comments: []catalog.Comment{{Author: "作者", Message: "阅读中"}}}}
	h.openPlayer(h.view)
	for _, step := range []struct {
		width float32
		wide  bool
	}{{1000, true}, {999, true}, {985, true}, {983, false}, {1000, false}, {1015, false}, {1016, true}} {
		h.ui.Resize(step.width, 760)
		video := rect(t, h.harness, "视频画面")
		if (video.W < 800) != step.wide || !h.ui.HasText("阅读中") {
			t.Fatalf("wrong columns at %v: %v", step, video)
		}
	}
}

func TestScrollEdgeFollowsViewport(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.SetDark(false)
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	// Sample inside the empty leading margin, outside every thumbnail.
	edge := func() uint8 { return h.ui.Image().RGBAAt(int(grid.X+5), int(grid.Y)).R }
	top := edge()
	h.ui.Scroll(grid.Center(), 0, 90)
	h.ui.Frame()
	if edge() >= top {
		t.Fatal("scrolled content has no leading separator")
	}
	h.ui.Scroll(grid.Center(), 0, -90)
	h.ui.Frame()
	if edge() != top || rect(t, h.harness, "推荐视频列表") != grid {
		t.Fatal("separator persisted at rest or changed the viewport")
	}
}

func TestVirtualFeedBoundsDemandAndKeepsDeepAnchor(t *testing.T) {
	h := newClientHarness(t, 1120, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	var cards []catalog.Summary
	for i := 1; i <= catalog.RecommendationLimit; i += 12 {
		cards = append(cards, liveGridCards(i)...)
	}
	h.client.SetRecommendationFeed(1, catalog.RecommendationState{Phase: catalog.RecommendationReady, Videos: cards}, true, "", shellCovers{}, nil, nil, nil, nil)
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(grid.Center(), 0, 11800)
	h.ui.Frame()
	anchor := h.client.feed.Bookmark().Anchor
	if h.client.feed.Index(anchor) < 100 || h.ui.HasText("推荐 01") || h.ui.HasText("推荐 240") {
		t.Fatal("distant rows remained mounted", anchor)
	}
	for _, layout := range []string{"列表视图", "网格视图"} {
		click(t, h.harness, layout)
		h.ui.Frame()
		ids := h.client.VisibleCoverIDs()
		if !slices.Contains(ids, cards[h.client.feed.Index(anchor)].CoverID) || len(ids) > 20 || len(h.client.NearbyCoverIDs()) > h.client.feed.Bookmark().Columns {
			t.Fatal("lost anchor or unbounded demand", layout, ids, h.client.NearbyCoverIDs())
		}
	}
	h.ui.Scroll(grid.Center(), 0, 100000)
	h.ui.Frame()
	if !h.ui.HasText("推荐 240") || !controlFitsVideo(rect(t, h.harness, "已达到列表上限"), grid) {
		t.Fatal("last card or capped footer missing")
	}
}

func TestFeedReflowKeepsClippedAnchorAndFocus(t *testing.T) {
	h := newClientHarness(t, 1120, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	cards := liveGridCards(1)
	h.client.SetRecommendations(cards, shellCovers{}, func(catalog.Entry) error {
		h.client.AcceptOpen(NavigationID{1, 1})
		return nil
	})
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(grid.Center(), 0, 320)
	h.ui.Frame()
	const label = "推荐 05 · 作者 · 00:30"
	click(t, h.harness, label)
	h.client.Mount(h.client.navigation, h.view)
	h.ui.Frame()
	click(t, h.harness, "返回")
	h.ui.Frame()
	before := rect(t, h.harness, label)
	if before.Y >= grid.Y || !h.ui.Focused(label) {
		t.Fatal("fixture missing partially visible focus", before)
	}
	for _, action := range []string{"列表视图", "网格视图", "切换侧栏", "切换侧栏"} {
		click(t, h.harness, action)
		h.ui.Advance(200 * time.Millisecond)
		if !h.ui.Focused(label) || !slices.Contains(h.client.VisibleCoverIDs(), cards[3].CoverID) {
			t.Fatalf("%s lost focus/anchor: %v", action, h.client.VisibleCoverIDs())
		}
	}
	if after := rect(t, h.harness, label); math.Abs(float64(after.Y-before.Y)) > 1 {
		t.Fatalf("anchor drifted: %v -> %v", before, after)
	}
}

func TestInlinePanelRestoresPageAndListOffsets(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	panel := &playerview.WatchPanel{Result: &playerview.WatchResult{Videos: liveGridCards(1)}}
	h.view.Panel = panel
	h.openPlayer(h.view)
	box := func(label string) gui.Rect { return rect(t, h.harness, label) }
	scroll := func(label string, dy float32) {
		h.ui.Scroll(box(label).Center(), 0, dy)
		h.ui.Frame()
	}
	scroll("测试视频", 480)
	const card = "推荐 01 · 作者"
	scroll(card, 90)
	relatedTab, relatedCard := box("相关推荐"), box(card)
	click(t, h.harness, "评论")
	comments := &playerview.WatchResult{}
	for i := range 20 {
		comments.Comments = append(comments.Comments, catalog.Comment{Author: fmt.Sprintf("Reader %02d", i), Message: "A comment"})
	}
	panel.Result = comments
	h.ui.Frame()
	scroll("评论", 480)
	scroll("Reader 00", 80)
	scroll("评论", -48)
	commentTab, commentRow := box("评论"), box("Reader 01")
	if commentTab.Y <= relatedTab.Y {
		t.Fatalf("fixture did not move the outer page: %v vs %v", commentTab, relatedTab)
	}
	for range 2 {
		click(t, h.harness, "相关推荐")
		if box("相关推荐") != relatedTab || box(card) != relatedCard {
			t.Fatalf("related tab/card moved from %v / %v to %v / %v", relatedTab, relatedCard, box("相关推荐"), box(card))
		}
		click(t, h.harness, "评论")
		if box("评论") != commentTab || box("Reader 01") != commentRow {
			t.Fatalf("comment tab/row moved from %v / %v to %v / %v", commentTab, commentRow, box("评论"), box("Reader 01"))
		}
	}
}

func TestCommentReadingPositionAcrossColumns(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	result := &playerview.WatchResult{}
	for i := range 35 {
		result.Comments = append(result.Comments, catalog.Comment{Author: fmt.Sprintf("读者%02d", i), Message: strings.Repeat("同一条评论在不同宽度会重新换行。", 4)})
	}
	h.view.Panel = &playerview.WatchPanel{ShowComments: true, Result: result}
	h.openPlayer(h.view)
	h.ui.Scroll(rect(t, h.harness, "读者01").Center(), 0, 950)
	h.ui.Frame()
	reading := func() string {
		t.Helper()
		tab := rect(t, h.harness, "评论")
		for _, c := range result.Comments {
			if r, ok := h.ui.Find(c.Author); ok && r.Y >= tab.Y+tab.H && r.Y < 600 {
				return c.Author
			}
		}
		t.Fatal("no visible reader", tab)
		return ""
	}
	want := reading()
	if want == "读者00" {
		t.Fatal("did not scroll")
	}
	click(t, h.harness, "相关推荐")
	panel := h.view.Panel
	panel.Result = &playerview.WatchResult{Videos: liveGridCards(1)}
	h.ui.Frame()
	card := "推荐 01 · 作者"
	h.ui.Scroll(rect(t, h.harness, card).Center(), 0, 360)
	h.ui.Frame()
	position := rect(t, h.harness, card)
	for range 4 {
		click(t, h.harness, "评论")
		if reading() != want || h.ui.HasText("正在加载…") {
			t.Fatal("lost comment or showed a placeholder on return")
		}
		click(t, h.harness, "相关推荐")
		if rect(t, h.harness, card) != position || h.ui.HasText("正在加载…") {
			t.Fatal("lost recommendation position on return")
		}
	}
	click(t, h.harness, "评论")
	check := func() {
		t.Helper()
		h.ui.Advance(220 * time.Millisecond)
		if got := reading(); got != want {
			t.Fatalf("changed comment after rewrap from %s to %s", want, got)
		}
		if !rect(t, h.harness, "视频画面").Contains(rect(t, h.harness, "静音").Center()) {
			t.Fatal("lost control")
		}
	}
	h.ui.Resize(800, 600)
	check()
	h.ui.Resize(1120, 600)
	check()
	for range 2 {
		click(t, h.harness, "切换侧栏")
		check()
	}
}

func TestSidebarReversalUsesLatestScroll(t *testing.T) {
	h := newClientHarness(t, 1120, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Advance(200 * time.Millisecond)
	button := rect(t, h.harness, "切换侧栏")
	history := rect(t, h.harness, "历史")
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(grid.Center(), 0, 310)
	h.ui.Frame()
	click(t, h.harness, "切换侧栏")
	h.ui.Advance(48 * time.Millisecond)
	if rect(t, h.harness, "账号").Y >= ToolbarHeight {
		t.Fatal("missing toolbar account")
	}
	h.ui.Scroll(grid.Center(), 0, 290)
	h.ui.Frame()
	mark := h.client.feed.Bookmark()
	click(t, h.harness, "切换侧栏")
	h.ui.Advance(50 * time.Millisecond)
	if rect(t, h.harness, "历史").X >= history.X {
		t.Fatal("sidebar did not reverse in place")
	}
	h.ui.Advance(170 * time.Millisecond)
	if rect(t, h.harness, "历史") != history || rect(t, h.harness, "切换侧栏") != button || h.client.feed.Bookmark().Anchor != mark.Anchor {
		t.Fatal("lost sidebar or new scroll anchor after reversal")
	}
	h.ui.SetReduceMotion(true)
	for range 2 {
		click(t, h.harness, "切换侧栏")
	}
	if rect(t, h.harness, "历史") != history {
		t.Fatal("sidebar animated with reduced motion")
	}
}

func TestFeedReflowRoundTripAtEnd(t *testing.T) {
	h := newClientHarness(t, 1120, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	click(t, h.harness, "列表视图")
	h.ui.Scroll(rect(t, h.harness, "推荐视频列表").Center(), 0, 3000)
	h.ui.Frame()
	before := h.client.feed.Offset()
	click(t, h.harness, "网格视图")
	click(t, h.harness, "列表视图")
	if after := h.client.feed.Offset(); before == 0 || math.Abs(float64(after-before)) > 1 {
		t.Fatalf("end of list drifted: %v -> %v", before, after)
	}
}

func TestTheaterHandoffFromScrolledDetail(t *testing.T) {
	h := newClientHarness(t, 1120, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.view.Panel = &playerview.WatchPanel{}
	h.player.Current.Video.Description = strings.Repeat("视频介绍很长。", 300)
	h.openPlayer(h.view)
	h.ui.Scroll(gui.Point{X: 250, Y: 540}, 0, 120)
	h.ui.Frame()
	before := rect(t, h.harness, "视频画面")
	if before.Y >= 0 {
		t.Fatal("fixture did not scroll", before)
	}
	h.ui.Key(0, gui.KeyT)
	if got := rect(t, h.harness, "视频画面"); math.Abs(float64(got.Y-before.Y)) > 1 {
		t.Fatalf("theater jumped on entry %v -> %v", before, got)
	}
	h.ui.Advance(220 * time.Millisecond)
	expanded := rect(t, h.harness, "视频画面")
	h.ui.Key(0, gui.KeyEscape)
	if got := rect(t, h.harness, "视频画面"); math.Abs(float64(got.Y-expanded.Y)) > 1 {
		t.Fatalf("theater jumped on exit %v -> %v", expanded, got)
	}
	h.ui.Advance(220 * time.Millisecond)
	if got := rect(t, h.harness, "视频画面"); got != before {
		t.Fatalf("lost reading position %v -> %v", before, got)
	}
}
