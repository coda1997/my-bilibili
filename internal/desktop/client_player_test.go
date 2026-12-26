package desktop

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/internal/playertest"
	playerview "my-bilibili/internal/desktop/pages/player"
)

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
