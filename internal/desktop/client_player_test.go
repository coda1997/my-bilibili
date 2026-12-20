package desktop

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/internal/playertest"
	playerview "my-bilibili/internal/desktop/pages/player"
)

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
