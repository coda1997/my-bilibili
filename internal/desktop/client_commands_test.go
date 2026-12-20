package desktop

import (
	"slices"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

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
