package player

import (
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func TestWatchFeedbackKeepsFocusAndRetriesOnlyCurrentTab(t *testing.T) {
	h := newRealHarness(t)
	h.ui.Close()
	var retries []bool
	panel := &WatchPanel{Retry: func(comments bool) { retries = append(retries, comments) }}
	h.view.Panel = panel
	h.ui = gui.NewTester(func() { h.view.RenderSized(gui.Current(), 1120, 760) }, 1120, 760)
	t.Cleanup(h.ui.Close)
	for _, tab := range []string{"相关推荐", "评论"} {
		click(t, h, tab)
		if err := h.ui.Focus(tab); err != nil {
			t.Fatal(err)
		}
		panel.Result = &WatchResult{Error: catalog.Network}
		h.refresh()
		h.refresh()
		if !h.ui.Focused(tab) || !access(t, h, "重新加载").Focusable || len(retries) != 0 {
			t.Fatalf("%s failure took focus or retried during paint", tab)
		}
		click(t, h, "重新加载")
		h.refresh()
		if len(retries) != 1 || retries[0] != (tab == "评论") || panel.Result != nil || !h.ui.HasText("正在加载") {
			t.Fatalf("%s retry %v, result %v", tab, retries, panel.Result)
		}
		retries = nil
	}
}
