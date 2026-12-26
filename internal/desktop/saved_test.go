package desktop

import (
	"fmt"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
)

func TestPlayerFavoriteCountAndMark(t *testing.T) {
	for _, size := range [][2]int{{800, 600}, {1120, 760}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := newClientHarness(t, size[0], size[1])
			h.ui.Close()
			h.client.SaveAction = func(*SaveTarget, *SaveStatus, int64) error { t.Fatal("guest submitted a save"); return nil }
			h.ui = gui.NewTester(func() { h.client.Render(func() ClientStatus { return h.status }) }, float32(size[0]), float32(size[1]))
			defer h.ui.Close()
			h.openPlayer(h.view)
			h.ui.Advance(300 * time.Millisecond)
			checkReaction(t, h.ui, h.ui.Image(), "收藏 · 测试视频", "", false)
			video := &h.player.Current.Video
			video.Stats.Favorites = catalog.Count{Known: true, Value: 12700}
			h.view.Refresh()
			h.ui.Frame()
			const label = "收藏 · 1.3万 · 测试视频"
			checkReaction(t, h.ui, h.ui.Image(), label, "1.3万", false)
			h.client.MarkSaved(h.client.scope, catalog.Favorites, video.ID, true)
			h.ui.Frame()
			checkReaction(t, h.ui, h.ui.Image(), label, "1.3万", true)
			if err := h.ui.Hover(label); err != nil {
				t.Fatal(err)
			}
			h.ui.Advance(time.Second)
			if !h.ui.HasExactText("已收藏 · 1.3万 · 管理收藏夹") {
				t.Fatal("missing management tooltip")
			}
			click(t, h.harness, label)
			if !h.ui.HasExactText("收藏到") || !h.ui.HasExactText("前往登录") {
				t.Fatal("favorite icon did not open the guest save dialog")
			}
		})
	}
}

func TestVerifiedSaveMarksFollowReceiptsAndScope(t *testing.T) {
	var client Client
	var target *SaveTarget
	client.SaveAction = func(to *SaveTarget, from *SaveStatus, id int64) error {
		target = to
		client.SetSaveBusy(true)
		return nil
	}
	cards := liveGridCards(1)
	client.SetRecommendations(cards, shellCovers{}, func(catalog.Entry) error { return nil })
	ui := gui.NewTester(func() {
		client.Render(func() ClientStatus { return ClientStatus{AccountPhase: account.SignedIn} })
	}, 1120, 760)
	defer ui.Close()
	h := &harness{ui: ui}
	ui.Advance(250 * time.Millisecond)
	const favorite, later = "收藏 · 推荐 01", "稍后再看 · 推荐 01"
	check := func(fav, watch bool) {
		t.Helper()
		ui.Frame()
		if access(t, h, favorite).Selected != fav || access(t, h, later).Selected != watch {
			t.Fatalf("expected favorite=%t later=%t", fav, watch)
		}
	}
	check(false, false)
	client.MarkLibraryPage(catalog.WatchLater, catalog.LibraryPage{Videos: []catalog.LibraryVideo{{Summary: cards[0]}}})
	check(false, true)
	click(t, h, favorite)
	if !ui.HasText("正在核对") {
		t.Fatal("unknown membership skipped verification")
	}
	ui.Key(0, gui.KeyEscape)
	ui.Advance(250 * time.Millisecond)
	item := catalog.SavedItem{Section: catalog.Favorites, Video: cards[0].ID, Destinations: []catalog.Destination{{}, {Saved: true}}}
	client.SetSaveBusy(false)
	client.SetSaveStatus(target, &SaveStatus{Item: item})
	check(true, true)
	click(t, h, later)
	client.SetSaveBusy(false)
	client.SetSaveStatus(target, &SaveStatus{Item: catalog.SavedItem{Section: catalog.WatchLater, Video: cards[0].ID, Destinations: []catalog.Destination{{Saved: true}}}})
	ui.Frame()
	click(t, h, "移出稍后再看")
	client.SetSaveBusy(false)
	client.SetSaveStatus(target, &SaveStatus{Changing: true, Error: catalog.Network})
	ui.Frame()
	if !ui.HasText("重新核对") {
		t.Fatal("uncertain receipt cannot be checked")
	}
	ui.Key(0, gui.KeyEscape)
	ui.Advance(250 * time.Millisecond)
	check(true, false)
	client.SetScope(2)
	client.SetSaveStatus(target, &SaveStatus{Item: item})
	check(false, false)
}

func TestSaveDialogCloseTarget(t *testing.T) {
	for _, size := range [][2]int{{800, 600}, {1120, 760}} {
		for _, count := range []int{0, 1, 2, 12} {
			t.Run(fmt.Sprintf("%dx%d/%d", size[0], size[1], count), func(t *testing.T) {
				checkSaveClose(t, size[0], size[1], count)
			})
		}
	}
}

func checkSaveClose(t *testing.T, width, height, count int) {
	var target *SaveTarget
	var client Client
	reads := 0
	client.SaveAction = func(to *SaveTarget, from *SaveStatus, id int64) error {
		if from != nil || id != 0 {
			t.Fatalf("closing triggered a write to folder %d", id)
		}
		target = to
		client.SetSaveBusy(true)
		reads++
		return nil
	}
	client.SetRecommendations(liveGridCards(1), shellCovers{}, func(catalog.Entry) error { return nil })
	ui := gui.NewTester(func() {
		client.Render(func() ClientStatus { return ClientStatus{AccountPhase: account.SignedIn} })
	}, float32(width), float32(height))
	defer ui.Close()
	h := &harness{ui: ui}
	ui.Advance(250 * time.Millisecond)
	choices := make([]catalog.Destination, count)
	for i := range choices {
		choices[i].Folder = catalog.Folder{ID: int64(i + 1), Title: fmt.Sprintf("收藏夹 %d", i+1)}
	}
	const trigger = "收藏 · 推荐 01"
	for _, mode := range []string{"add", "remove", "held", "escape", "loading"} {
		click(t, h, trigger)
		ui.Advance(300 * time.Millisecond)
		closeRect := rect(t, h, "关闭")
		point := closeRect.Center()
		ui.MoveTo(point)
		ui.Advance(time.Second)
		update := func(status *SaveStatus) {
			t.Helper()
			client.SetSaveBusy(false)
			client.SetSaveStatus(target, status)
			ui.Frame()
			if got := rect(t, h, "关闭"); got != closeRect {
				t.Errorf("%s: close moved from %v to %v", mode, closeRect, got)
			}
		}
		if mode == "held" {
			ui.Press(point, 0)
		}
		if count > 1 {
			choices[1].Saved = mode == "remove"
		}
		item := catalog.SavedItem{Destinations: choices}
		if mode != "loading" {
			update(&SaveStatus{Item: item})
		}
		switch mode {
		case "loading":
			ui.Key(0, gui.KeyEscape)
			ui.Advance(250 * time.Millisecond)
			before := reads
			if !ui.Focused(trigger) || !access(t, h, trigger).Disabled {
				t.Fatal("busy trigger should retain focus and report unavailable")
			}
			ui.Key(0, gui.KeyEnter)
			if reads != before {
				t.Fatal("busy trigger started a second request")
			}
			client.SetSaveBusy(false)
			client.SetSaveStatus(target, &SaveStatus{Item: item})
		case "held":
			ui.Release(point)
		case "escape":
			if count == 12 {
				ui.Scroll(rect(t, h, "收藏到收藏夹 1").Center(), 0, 800)
				ui.Advance(200 * time.Millisecond)
				last := rect(t, h, "收藏到收藏夹 12")
				if last.Y+last.H > closeRect.Y || rect(t, h, "关闭") != closeRect {
					t.Fatal("scrolling did not keep the last folder above Close")
				}
			}
			update(&SaveStatus{Changing: true})
			update(&SaveStatus{Item: item, Message: "已收藏到周末片单"})
			update(&SaveStatus{Changing: true, Error: catalog.Network})
			before := reads
			click(t, h, "重新核对")
			if reads != before+1 || !ui.HasText("正在核对…") {
				t.Fatal("retry did not request a fresh read")
			}
			update(&SaveStatus{Item: item})
			ui.Key(0, gui.KeyEscape)
		default:
			ui.ClickAt(point)
		}
		ui.Advance(250 * time.Millisecond)
		if ui.HasText("关闭") || !ui.Focused(trigger) {
			t.Fatalf("%s: open=%t focus restored=%t", mode, ui.HasText("关闭"), ui.Focused(trigger))
		}
	}
}
