package desktop

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/internal/playertest"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
)

func TestPictureBrowsingAndKeyboardReturn(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	id := h.openPlayer(h.view)
	if !h.client.FloatPlayer(id, func() { h.client.RestorePlayer(id, h.view) }) {
		t.Fatal("failed to float the active video")
	}
	h.ui.Frame()
	for _, route := range []string{"我的收藏", "历史", "推荐", "视频搜索"} {
		click(t, h.harness, route)
		if h.client.PlayerVisible() || !h.client.matches(id) || h.client.CommandState(Back).Enabled {
			t.Fatalf("%s suspended or discarded the floating video", route)
		}
	}
	h.ui.Key(0, gui.KeyP)
	if h.client.PlayerVisible() {
		t.Fatal("typing P into search took over the main window")
	}
	h.ui.Key(0, gui.KeyEscape)
	h.client.ShowCreator(42, nil)
	h.ui.Frame()
	visit := h.client.ActiveCreator()
	h.ui.Key(0, gui.KeyP)
	h.ui.Frame()
	if !h.client.PlayerVisible() || !h.client.matches(id) {
		t.Fatal("P did not restore the same player from the browser")
	}
	h.ui.Key(0, gui.KeyBack)
	h.ui.Frame()
	if visit == nil || h.client.ActiveCreator() != visit {
		t.Fatal("Back did not restore the creator being browsed at return")
	}
}

func TestFloatingPictureKeyboardControls(t *testing.T) {
	for _, scenario := range []string{"keyboard-only", "pointer-leaves"} {
		t.Run(scenario, func(t *testing.T) {
			h := newRealHarness(t)
			h.view = h.view.FloatingView(func() {}, func() {})
			h.ui = gui.NewTester(h.view.RenderFloating, 288, 162)
			defer h.ui.Close()
			if scenario == "pointer-leaves" {
				h.ui.MoveTo(gui.Point{X: 80, Y: 32})
			} else {
				h.ui.Key(0, gui.KeyTab)
			}
			h.ui.Advance(300 * time.Millisecond)
			if _, ok := h.ui.AccessNamed("播放进度"); !ok {
				t.Fatal("Tab did not reveal the controls")
			}
			h.ui.Key(0, gui.KeyTab)
			h.ui.MoveTo(gui.Point{X: -1, Y: -1})
			h.view.Refresh()
			h.ui.Advance(350 * time.Millisecond)
			if !h.ui.Focused("播放进度") {
				t.Fatal("seek slider lost keyboard focus")
			}
			h.ui.Key(0, gui.KeyTab)
			h.view.Refresh()
			h.ui.Advance(350 * time.Millisecond)
			if !h.ui.Focused("播放") {
				t.Fatal("Tab did not move to the playback button")
			}
			h.ui.Key(0, gui.KeyEnter)
			wantCalls(t, h, playertest.Call{Name: "toggle"})
		})
	}
}

func TestFloatingPictureControls(t *testing.T) {
	h := newRealHarness(t)
	var restores, closes int
	h.view = h.view.FloatingView(func() { restores++ }, func() { closes++ })
	h.ui = gui.NewTester(h.view.RenderFloating, 288, 162)
	defer h.ui.Close()
	hover := gui.Point{X: 80, Y: 32}
	if !h.ui.DragRegionAt(hover) {
		t.Fatal("video surface is not a native window drag region")
	}
	h.ui.MoveTo(hover)
	h.ui.Advance(300 * time.Millisecond)
	for _, label := range []string{"播放", "播放进度", "静音", "音量", "切换弹幕", "回到主窗口", "关闭画中画"} {
		item := access(t, h, label)
		r := item.Bounds
		if !item.Focusable || r.W < 28 || r.H < 28 || r.X < 0 || r.Y < 0 || r.X+r.W > 288 || r.Y+r.H > 162 || h.ui.DragRegionAt(r.Center()) {
			t.Fatalf("unusable control %q: %+v", label, item)
		}
	}
	if err := auditLeaves(h.ui, image.Pt(288, 162)); err != nil {
		t.Error(err)
	}
	if dir := os.Getenv("BILI_UI_SNAPSHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSnapshot(t, filepath.Join(dir, "picture-288x162.png"), h.ui.Image())
	}
	click(t, h, "播放")
	click(t, h, "静音")
	click(t, h, "音量")
	click(t, h, "播放进度")
	before := h.view.Danmaku.Settings().Visible
	click(t, h, "切换弹幕")
	if h.view.Danmaku.Settings().Visible == before || h.player.Ticks != 0 {
		t.Fatal("lost the live overlay or started a second playback pump")
	}
	wantCalls(t, h, playertest.Call{Name: "toggle"}, playertest.Call{Name: "mute"},
		playertest.Call{Name: "volume", Value: .5}, playertest.Call{Name: "seek", Value: 5})
	click(t, h, "回到主窗口")
	click(t, h, "关闭画中画")
	h.ui.MoveTo(gui.Point{X: -1, Y: -1})
	h.ui.Advance(350 * time.Millisecond)
	if _, ok := h.ui.AccessNamed("关闭画中画"); ok {
		t.Fatal("controls remained active outside the panel")
	}
	h.ui.Key(0, gui.KeyP)
	h.ui.Key(0, gui.KeyEscape)
	h.ui.Key(0, gui.KeyF)
	if restores != 3 || closes != 1 {
		t.Fatalf("restore/close = %d/%d", restores, closes)
	}
	h.ui.Resize(512, 360)
	h.view.Refresh()
	surface := rect(t, h, "Injected surface")
	overlay := rect(t, h, "Danmaku overlay")
	if surface.W != 512 || surface.H != 288 || surface != overlay {
		t.Fatalf("video and overlay bounds diverged: %+v %+v", surface, overlay)
	}
}

func TestPlayerCopyVideoLink(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	state := &h.player.Current
	state.Video.ID = "BV0123456789"
	state.SelectedPart = "part-2"
	h.view.Engagement.Guest = true
	h.view.Engage = func(catalog.EngagementChange) error { t.Fatal("copy submitted an action"); return nil }
	h.view.Panel = &playerview.WatchPanel{Result: &playerview.WatchResult{}}
	h.openPlayer(h.view)
	h.ui.Advance(300 * time.Millisecond)
	copyLink := func(want, message string) {
		t.Helper()
		h.view.Refresh()
		h.ui.Frame()
		click(t, h.harness, "复制视频链接")
		h.ui.Frame()
		if got := h.ui.Clipboard(); got != want || !h.ui.HasExactText(message) {
			t.Fatalf("clipboard = %q; want %q and %q; texts: %v", got, want, message, h.ui.Texts())
		}
	}
	const link = "https://www.bilibili.com/video/BV0123456789"
	copyLink(link, "已复制视频链接")
	h.ui.SetClipboard("unchanged")
	h.ui.Key(0, gui.KeySpace)
	wantCalls(t, h.harness, playertest.Call{Name: "toggle"})
	if h.ui.Clipboard() != "unchanged" {
		t.Fatal("Space repeated the copy instead of toggling playback")
	}
	state.PlaybackPart = "part-2"
	copyLink(link+"?p=2", "已复制视频链接")
	h.ui.FailClipboard(errors.New("clipboard unavailable"))
	state.PlaybackPart, state.SelectedPart = "part-1", "part-1"
	copyLink(link+"?p=2", "复制视频链接失败，请重试")
}

type harness struct {
	player *playertest.Player
	view   *playerview.View
	full   bool
	ui     *gui.Tester
}

func newRealHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{player: playertest.New()}
	h.player.SetRealContent()
	overlay := danmakuview.New()
	t.Cleanup(overlay.Close)
	if err := overlay.Reset(1); err != nil {
		t.Fatal(err)
	}
	h.view = &playerview.View{Player: h.player, RealContent: true, Danmaku: overlay, DoubleClickInterval: 500 * time.Millisecond,
		Fullscreen: func() bool { return h.full }, SetFullscreen: func(full bool) { h.full = full },
		Surface: func(c *gui.Context, w, height float32) {
			gui.Box().Style(style.Width(w), style.Height(height)).Label("Injected surface")
		},
	}
	return h
}

func TestPlayerInputsAfterPartSwitchWhileDetached(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	id := h.openPlayer(h.view)
	click(t, h.harness, "画质")
	h.ui.Key(0, gui.KeyT)
	h.ui.Key(0, gui.KeyEscape)
	if h.view.Theater() || !h.client.PlayerVisible() || h.view.BlocksCommands() {
		t.Fatal("menu keys escaped to the player")
	}
	click(t, h.harness, "画质")
	click(t, h.harness, "画质二")
	click(t, h.harness, "分集")
	click(t, h.harness, "P2 · 第二集")
	seek := rect(t, h.harness, "播放进度")
	h.ui.Press(seek.Center(), 0)
	if !h.view.BlocksCommands() || !h.client.CommitSuspend(id, HistoryPane) {
		t.Fatal("could not suspend while dragging the previous part")
	}
	h.ui.Frame()
	state := &h.player.Current
	state.Playback.Generation++
	state.PlaybackPart, state.SelectedPart = "part-2", "part-2"
	state.Playback.Position, state.Playback.Duration = 3*time.Second, 7*time.Second
	h.ui.Resize(1120, 760)
	h.ui.Key(0, gui.KeyBack)
	end := gui.Point{X: seek.X + seek.W, Y: seek.Center().Y}
	h.ui.MoveTo(end)
	h.ui.Release(end)
	if a := access(t, h.harness, "播放进度"); a.Now != 3 || a.Max != 7 || h.view.BlocksCommands() {
		t.Fatalf("return retained the previous part's drag or bounds: %+v", a)
	}
	h.ui.Key(0, gui.KeyRight)
	h.ui.Key(0, gui.KeySpace)
	wantCalls(t, h.harness,
		playertest.Call{Name: "quality", Quality: "returned-high-exact"},
		playertest.Call{Name: "part", Part: "part-2"},
		playertest.Call{Name: "seek", Value: 5},
		playertest.Call{Name: "seek", Value: 7},
		playertest.Call{Name: "toggle"})
}

func rect(t *testing.T, h *harness, label string) gui.Rect {
	t.Helper()
	r, ok := h.ui.Find(label)
	if !ok {
		t.Fatalf("missing %q; texts=%v", label, h.ui.Texts())
	}
	return r
}
func access(t *testing.T, h *harness, label string) gui.AccessInfo {
	t.Helper()
	a, ok := h.ui.AccessNamed(label)
	if !ok {
		t.Fatalf("missing accessibility %q", label)
	}
	return a
}
func click(t *testing.T, h *harness, label string) {
	t.Helper()
	if err := h.ui.Click(label); err != nil {
		t.Fatal(err)
	}
}
func wantCalls(t *testing.T, h *harness, want ...playertest.Call) {
	t.Helper()
	if !reflect.DeepEqual(h.player.Calls, want) {
		t.Fatalf("calls=%+v want=%+v", h.player.Calls, want)
	}
}
