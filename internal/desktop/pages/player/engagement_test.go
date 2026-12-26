package player

import (
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func TestEngagementChoicesAndGuestGuard(t *testing.T) {
	h := newRealHarness(t)
	h.ui.Close()
	var changes []catalog.EngagementChange
	h.view.Panel = &WatchPanel{Result: &WatchResult{}}
	h.view.Engagement = EngagementState{Guest: true}
	h.view.Engage = func(change catalog.EngagementChange) error {
		changes = append(changes, change)
		return nil
	}
	h.ui = gui.NewTester(func() { h.view.RenderSized(gui.Current(), 800, 600) }, 800, 600)
	defer h.ui.Close()
	for _, label := range []string{"点赞", "投币", "一键三连"} {
		if box := access(t, h, label).Bounds; box.W < 28 || box.H < 28 || box.W > 40 {
			t.Errorf("%s without a count should have a compact hit target: %v", label, box)
		}
		click(t, h, label)
		if !h.ui.HasText("请先登录") || h.view.BlocksCommands() || len(changes) != 0 {
			t.Fatalf("guest %s: %v", label, h.ui.Texts())
		}
	}
	h.view.Engagement = EngagementState{Verified: true}
	h.refresh()
	click(t, h, "投币")
	if !h.view.BlocksCommands() || !h.ui.HasText("不可撤销") || !h.ui.HasText("投 2 枚") || !h.ui.HasText("投 1 枚") {
		t.Fatal(h.ui.Texts())
	}
	h.ui.Key(0, gui.KeyEscape)
	h.ui.Advance(250 * time.Millisecond)
	if h.view.BlocksCommands() || len(changes) != 0 {
		t.Fatal("Escape submitted or retained a dialog")
	}
	click(t, h, "投币")
	click(t, h, "投 2 枚")
	h.ui.Advance(250 * time.Millisecond)
	if len(changes) != 1 || changes[0] != (catalog.EngagementChange{Action: catalog.Coin, Coins: 2}) {
		t.Fatal(changes)
	}
	h.view.Engagement.Relation = catalog.Relation{Liked: true, Coins: 1}
	h.refresh()
	if !access(t, h, "已点赞").Selected || !access(t, h, "已投 1 枚").Selected {
		t.Fatal("missing verified state")
	}
	if err := h.ui.Hover("已点赞"); err != nil {
		t.Fatal(err)
	}
	h.ui.Advance(time.Second)
	if !h.ui.HasExactText("取消点赞") {
		t.Fatal("missing unlike tooltip")
	}
	click(t, h, "已投 1 枚")
	if h.ui.HasText("投 2 枚") {
		t.Fatal("offered more coins than remaining")
	}
	click(t, h, "取消")
	h.ui.Advance(250 * time.Millisecond)
	click(t, h, "一键三连")
	if !h.ui.HasText("最多投 1 枚") || len(changes) != 1 {
		t.Fatal("missing triple confirmation")
	}
	click(t, h, "确认三连")
	if len(changes) != 2 || changes[1].Action != catalog.Triple {
		t.Fatal(changes)
	}
}
