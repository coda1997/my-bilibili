package desktop

import (
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func TestToolbarSearchFocusWidth(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Advance(200 * time.Millisecond)
	h.client.query.Set("https://www.bilibili.com/video/BV0123456789/?from=搜索结果")
	for _, hidden := range []bool{false, true} {
		if hidden {
			click(t, h.harness, "切换侧栏")
		}
		for _, width := range []float32{800, 1069, 1070, 1071, 1072, 1073, 1074, 1075, 1076, 1077, 1078, 1120, 1440} {
			h.ui.Resize(width, 600)
			h.ui.Advance(200 * time.Millisecond)
			field := rect(t, h.harness, toolbarLabel)
			clearButton := rect(t, h.harness, "清除输入")
			account := rect(t, h.harness, "账号")
			check := func(focused bool) {
				t.Helper()
				got := rect(t, h.harness, toolbarLabel)
				if h.ui.Focused(toolbarLabel) != focused || got != field || rect(t, h.harness, "清除输入") != clearButton || rect(t, h.harness, "账号") != account {
					t.Fatalf("width=%v hidden=%v focused=%v: search %v -> %v, clear %v -> %v", width, hidden, focused, field, got, clearButton, rect(t, h.harness, "清除输入"))
				}
			}
			h.ui.Key(gui.Super, gui.KeyF)
			h.ui.Advance(48 * time.Millisecond)
			check(true)
			h.ui.Key(0, gui.KeyEscape)
			h.ui.Advance(200 * time.Millisecond)
			check(false)
			h.ui.ClickAt(field.Center())
			h.ui.Advance(200 * time.Millisecond)
			check(true)
			// A pointer click also opens suggestions. Escape dismisses them first.
			h.ui.Key(0, gui.KeyEscape)
			check(true)
			h.ui.Key(0, gui.KeyEscape)
			h.ui.Advance(48 * time.Millisecond)
			check(false)
		}
	}
}

func TestSearchFromSidebarAndSuggestionKeyboard(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	click(t, h.harness, "视频搜索")
	if !h.ui.Focused(toolbarLabel) {
		t.Fatal("sidebar search did not take focus")
	}
	h.ui.Key(0, gui.KeyDown)
	h.ui.Key(0, gui.KeyEscape)
	if !h.ui.Focused(toolbarLabel) {
		t.Fatal("first escape left the editor")
	}
	h.ui.Key(0, gui.KeyDown)
	h.ui.Key(0, gui.KeyEnter)
	if !slices.Equal(h.search.calls, []string{"search:美食制作"}) {
		t.Fatal("suggestion not submitted exactly once", h.search.calls)
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.ui.Focused(toolbarLabel) {
		t.Fatal("escape did not leave search")
	}
	click(t, h.harness, "视频搜索")
	if !h.ui.Focused(toolbarLabel) {
		t.Fatal("same-page search did not focus")
	}
}

func TestSearchTeachingAndEmptyRecovery(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	h.search.state = catalog.SearchState{Phase: catalog.SearchInitial}
	h.ui.Frame()
	if !h.ui.HasText("输入关键词搜索") {
		t.Fatal("missing initial search guidance")
	}
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Type("输入中")
	h.ui.Frame()
	if h.ui.HasText("输入关键词搜索") || h.ui.HasText("美食制作") {
		t.Fatal("teaching still visible while typing")
	}
	h.ui.Key(0, gui.KeyEscape)
	h.search.state = catalog.SearchState{Phase: catalog.SearchReady, Query: "旅行 abc", Page: 1, TotalPages: 1}
	h.ui.Frame()
	click(t, h.harness, "修改关键词")
	if !h.ui.Focused(toolbarLabel) || h.client.query.Peek() != h.search.state.Query {
		t.Fatal("editor did not recover the submitted query")
	}
	h.ui.Type("替换")
	if h.client.query.Peek() != "替换" || len(h.search.calls) != 0 {
		t.Fatal("original query was not selected")
	}
	h.ui.Key(0, gui.KeyEscape)
	h.search.state.Results = liveGridCards(1)[:1]
	h.search.state.Results[0].Duration = time.Minute
	h.ui.Frame()
	click(t, h.harness, "全部时长")
	click(t, h.harness, "60 分钟以上")
	h.search.state.Results = nil
	h.ui.Frame()
	if h.ui.HasText("修改关键词") || !h.ui.HasText("没有符合筛选条件的视频") || h.search.state.Options.Duration != 4 {
		t.Fatal("filtered results offered the wrong recovery")
	}
	click(t, h.harness, "清除筛选")
	if h.search.state.Options.Duration != 0 || !h.ui.HasText("全部时长") || !slices.Equal(h.search.calls, []string{"search:旅行 abc", "search:旅行 abc"}) {
		t.Fatal("clearing the filter should resubmit the committed query")
	}
}

func TestMenuCommandsAndSwipeRespectCurrentInput(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	h.client.Perform(List)
	h.ui.Frame()
	h.ui.Key(gui.Super, gui.KeyF)
	for _, cmd := range []Command{List, Sidebar} {
		if s := h.client.CommandState(cmd); s.Enabled || !s.Checked {
			t.Fatalf("command %d lost selection or remained enabled %+v", cmd, s)
		}
	}
	h.ui.Key(0, gui.KeyEscape)
	h.openPlayer(h.view)
	h.ui.Frame()
	seek := rect(t, h.harness, "播放进度").Center()
	h.ui.Press(seek, 0)
	h.ui.Key(0, gui.KeyBack)
	if !h.client.PlayerVisible() {
		t.Fatal("swipe while scrubbing left the player")
	}
	h.ui.Release(seek)
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Key(0, gui.KeyBack)
	if !h.client.PlayerVisible() {
		t.Fatal("swipe while editing left the player")
	}
	h.ui.Key(0, gui.KeyEscape)
	h.ui.Key(0, gui.KeyBack)
	h.ui.Frame()
	if !h.client.RecommendationsVisible() || !h.client.feed.List() {
		t.Fatal("swipe lost the list bookmark")
	}
}

func TestCardMenusTargetOnlyTheirVideo(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.ui.Close()
	h.client.SaveAction = func(*SaveTarget, *SaveStatus, int64) error { t.Fatal("unexpected save"); return nil }
	cards := liveGridCards(1)
	var links []bool
	h.client.VideoLink = func(id catalog.VideoID, open bool) error {
		if id != cards[0].ID {
			t.Fatal("wrong card")
		}
		links = append(links, open)
		return nil
	}
	h.client.SetRecommendations(cards, shellCovers{}, func(catalog.Entry) error { t.Fatal("unexpected playback"); return nil })
	h.ui = gui.NewTester(func() { h.client.Render(func() ClientStatus { return h.status }) }, 800, 600)
	t.Cleanup(h.ui.Close)
	h.ui.Frame()
	h.ui.SetSystemMenus(true)
	if err := h.ui.RightClick("推荐 01 · 作者 · 00:30"); err != nil {
		t.Fatal(err)
	}
	if err := h.ui.ChooseMenuItem("复制视频链接"); err != nil {
		t.Fatal(err)
	}
	h.ui.Frame()
	click(t, h.harness, "更多 · 推荐 01")
	click(t, h.harness, "在浏览器中打开")
	if !slices.Equal(links, []bool{false, true}) {
		t.Fatal("link actions", links)
	}
}
