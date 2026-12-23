package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
)

func checkLayoutBindings(t *testing.T, ui *gui.Tester) {
	t.Helper()
	if len(ui.Untracked())+len(ui.OwnedWrites())+len(ui.DisposedMemos()) != 0 {
		t.Error(ui.Untracked(), ui.OwnedWrites(), ui.DisposedMemos())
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
