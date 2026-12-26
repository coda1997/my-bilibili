//go:build e2e

package main

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/cmd/my-bilibili/internal/liveverify"
	"my-bilibili/internal/catalog"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/playback"
)

func TestLibrarySignedInBrowseResumeAndBack(t *testing.T) {
	c, backend, _ := syntheticCore(t, signedInRecommendations, "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		ui.Frame()
	}
	loaded := func(section catalog.LibrarySection, first catalog.VideoID) {
		t.Helper()
		waitCore(t, c, func() bool {
			a.syncViews()
			ui.Frame()
			l := &c.group.library
			if l.failed != nil {
				t.Fatalf("%v: %v", section, l.failed.code)
			}
			return l.section == section && l.page != nil && l.pending == nil
		})
		if rows := c.group.library.page.Videos; len(rows) == 0 || rows[0].ID != first || rows[0].AvatarID == "" || len(a.shell.VisibleCoverIDs()) == 0 {
			t.Fatal("unexpected videos", section, rows)
		}
	}
	click("关注动态")
	loaded(catalog.Following, "BV0000000001")
	click("下一页")
	loaded(catalog.Following, "BV0000000009")
	click("上一页")
	loaded(catalog.Following, "BV0000000001")
	click("我的收藏")
	loaded(catalog.Favorites, "BV0000000001")
	click("切换收藏夹")
	click("周末片单")
	loaded(catalog.Favorites, "BV0000000005")
	click("刷新")
	loaded(catalog.Favorites, "BV0000000005")
	click("稍后再看")
	loaded(catalog.WatchLater, "BV0000000001")
	if !ui.HasText("继续播放 · 00:03") {
		t.Fatal("watch later progress missing")
	}
	click("下一页")
	if !ui.HasText("原创测试视频 21") || ui.HasText("原创测试视频 01") {
		t.Fatal("local pagination")
	}
	before := c.config.metrics.api.snapshot().calls
	click("我的收藏")
	if !ui.HasText("周末片单") || !ui.HasText("原创测试视频 05") || ui.HasText("原创测试视频 01") {
		t.Fatal("return lost the selected favorites folder")
	}
	click("稍后再看")
	if !ui.HasText("原创测试视频 21") || c.config.metrics.api.snapshot().calls != before {
		t.Fatal("switching cached sections lost the page or triggered a read")
	}
	click("上一页")
	click("历史")
	click("B 站")
	loaded(catalog.CloudHistory, "BV0000000001")
	click("下一页")
	loaded(catalog.CloudHistory, "BV0000000009")
	click("上一页")
	loaded(catalog.CloudHistory, "BV0000000001")
	if !ui.HasText("已看完") || !ui.HasText("继续播放 · 00:03") {
		t.Fatal("history progress missing")
	}
	label := "原创测试视频 01 · 测试 UP 主 · 00:30"
	click(label)
	if c.lastRequest == nil || c.lastRequest.options.InitialPart != "101" || c.lastRequest.options.StartAt != 3*time.Second || !c.lastRequest.options.Autoplay {
		t.Fatal("wrong history resume target")
	}
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		return a.mounted != nil && a.mounted.session.State().PlaybackPart == "101" && !a.mounted.session.State().Resuming
	})
	click("返回")
	loaded(catalog.CloudHistory, "BV0000000001")
	if !ui.Focused(label) {
		t.Fatal("return lost the selected history item")
	}
	// Cached history can regain focus before the sidebar finishes sliding back in.
	ui.Advance(200 * time.Millisecond)
	click("稍后再看")
	loaded(catalog.WatchLater, "BV0000000001")
	if err := (clientAccountController{c}).Logout(); err != nil {
		t.Fatal(err)
	}
	click("下一页")
	if ui.HasText("原创测试视频") || len(a.shell.VisibleCoverIDs()) > 0 || len(c.coverDemand) > 0 {
		t.Fatal("logout exposed another cached page")
	}
}

func TestSaveFromRecommendationsAndPlayer(t *testing.T) {
	c, backend, _ := syntheticCore(t, signedInRecommendations, "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	visible := func(text string) {
		t.Helper()
		waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return ui.HasText(text) })
	}
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatal(err)
		}
		ui.Frame()
	}
	closeMenu := func() { ui.Key(0, gui.KeyEscape); ui.Frame() }
	visible("原创推荐视频 01")
	click("收藏 · 原创推荐视频 01")
	visible("周末片单")
	click("收藏到周末片单")
	visible("已收藏到「周末片单」")
	if first, ok := c.group.saved.Item.Destination(11); !ok || !first.Saved {
		t.Fatal("editing another folder removed the original favorite")
	}
	closeMenu()
	if c.lastRequest != nil {
		t.Fatal("saving opened the card")
	}
	click("我的收藏")
	visible("默认收藏夹")
	click("切换收藏夹")
	click("周末片单")
	// Video 01 is also visible in the previous folder while the switch loads.
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		l := &c.group.library
		return l.pending == nil && l.page != nil && l.page.Folder == 12 && ui.HasText("原创测试视频 01")
	})
	click("原创测试视频 01 · 测试 UP 主 · 00:30")
	visible("原创测试视频1")
	id := c.lastRequest.id
	click("收藏 · 原创测试视频1")
	visible("周末片单")
	click("从周末片单移除")
	visible("已从「周末片单」移除")
	closeMenu()
	// Related videos load independently of the current video's save menu.
	const watchLater = "稍后再看 · 原创测试视频 02"
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		_, ready := ui.Find(watchLater)
		return ready
	})
	click(watchLater)
	visible("已在稍后再看")
	click("移出稍后再看")
	visible("已移出稍后再看")
	click("加入稍后再看")
	visible("已加入稍后再看")
	closeMenu()
	if !c.accepts(id) || !a.mounted.session.State().DesiredPlaying {
		t.Fatal("save interrupted playback")
	}
	click("返回")
	// Video 05 also appears in the cached folder while it refreshes.
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		return c.group.library.pending == nil && ui.HasText("周末片单") && ui.HasText("原创测试视频 05")
	})
	if ui.HasText("原创测试视频 01") {
		t.Fatal("returned to stale favorite folder")
	}
}

func TestGuestSaveDismissAndCancelLoginKeepPlayer(t *testing.T) {
	c, backend, _ := syntheticCore(t, "recommendations", "")
	c.config.pauseSettled = func(engine playback.Engine) bool { return engine.Snapshot().State == playback.Paused }
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.shell.Account = accountview.NewPane(clientAccountController{c}, a.shell.DismissAccount)
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatal(err)
		}
		ui.Frame()
	}
	waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return ui.HasText("原创推荐视频 01") })
	click("原创推荐视频 01 · 测试 UP 主 · 00:30")
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Playing
	})
	owner := a.mounted
	click("收藏 · 原创测试视频1")
	ui.Key(0, gui.KeyEscape)
	ui.Frame()
	if c.group.saving != nil || !owner.session.State().DesiredPlaying || !a.shell.PlayerVisible() {
		t.Fatal("guest prompt changed playback or tried to save")
	}
	click("稍后再看 · 原创测试视频1")
	click("前往登录")
	click("关闭面板")
	if !a.shell.PlayerVisible() || owner != c.group.video || !c.accepts(owner.navigation) {
		t.Fatal("canceling login lost playback")
	}
}

func TestSaveRecheckAfterLostReceiptAndRejectRepeatedAction(t *testing.T) {
	routes, err := newSyntheticClientRoutes(signedInRecommendations, nil)
	if err != nil {
		t.Fatal(err)
	}
	var posts atomic.Int32
	h := newCoreHarnessWithTransport(t, true, metricsRoundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := routes.RoundTrip(req)
		if req.Method == http.MethodPost && err == nil {
			posts.Add(1)
			resp.Body.Close()
			return nil, catalog.Network
		}
		return resp, err
	}))
	h.accountStore.material, err = syntheticClientMaterial()
	if err != nil {
		t.Fatal(err)
	}
	h.core.config.feed = browseFeed()
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	wait := func(text string) {
		t.Helper()
		waitCore(t, h.core, func() bool { a.syncViews(); ui.Frame(); return ui.HasText(text) })
	}
	if err := ui.Click("稍后再看 · " + h.core.config.feed[0].Title); err != nil {
		t.Fatal(err)
	}
	wait("已在稍后再看")
	g := h.core.group
	target, previous := g.savedTarget, g.saved
	if err := ui.Click("移出稍后再看"); err != nil {
		t.Fatal(err)
	}
	if err := a.saveAction(target, previous, 0); err == nil {
		t.Fatal("accepted repeated action while pending")
	}
	wait("暂时无法确认更改")
	if err := ui.Click("重新核对"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { a.syncViews(); ui.Frame(); return g.saved != nil })
	if g.saved.Item.Destinations[0].Saved || posts.Load() != 1 || a.saveAction(target, previous, 0) != catalog.Canceled {
		t.Fatal("recheck repeated the change or allowed stale state")
	}
	if err := (clientAccountController{h.core}).Logout(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { a.syncViews(); ui.Frame(); return h.core.group != nil && h.core.group != g })
	if ui.HasText(target.Title) && ui.HasText("加入") || a.saveAction(target, previous, 0) != catalog.Canceled {
		t.Fatal("account change retained the previous menu")
	}
	verifier := &clientApplication{core: h.core, backend: clientBackend{verify: &liveverify.Run{}}}
	verifier.wireShell()
	if verifier.shell.SaveAction != nil {
		t.Fatal("read-only verifier exposed save actions")
	}
}

func TestLibraryReopenUsesLatestLocalProgress(t *testing.T) {
	for _, tab := range []string{"稍后再看", "B 站"} {
		t.Run(tab, func(t *testing.T) {
			c, b, engines := syntheticCore(t, signedInRecommendations, "")
			a := &clientApplication{core: c, backend: b}
			a.wireShell()
			a.syncViews()
			ui := gui.NewTester(a.testView, 1120, 760)
			defer ui.Close()
			click := func(n string) {
				t.Helper()
				if err := ui.Click(n); err != nil {
					t.Fatal(err)
				}
				ui.Frame()
			}
			if tab == "B 站" {
				click("历史")
			}
			click(tab)
			name := "原创测试视频 01 · 测试 UP 主 · 00:30"
			wait := func(fn func() bool) {
				t.Helper()
				waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return fn() })
			}
			list := func() bool {
				return c.group.library.page != nil && c.group.library.pending == nil && ui.HasText("原创测试视频 01") && a.shell.LibrarySection() != 0
			}
			playing := func() bool {
				return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Playing && !a.mounted.session.State().Resuming
			}
			wait(list)
			click(name)
			wait(playing)
			if a.mounted.session.State().Playback.Position != 3*time.Second {
				t.Fatal("lost remote resume target")
			}
			engines.engines[0].state.Position = 19 * time.Second
			wait(func() bool { r := c.history.State().Records; return len(r) > 0 && r[0].Position == 19*time.Second })
			click("返回")
			wait(list)
			if !ui.HasText("继续播放 · 00:19") {
				t.Error("card did not show local progress")
			}
			click(name)
			wait(playing)
			if got := a.mounted.session.State().Playback.Position; got != 19*time.Second || c.history.State().Records[0].Position != got {
				t.Fatalf("resumed at %s", got)
			}
			if c.group.library.page.Videos[0].Position != 3*time.Second {
				t.Fatal("modified server snapshot")
			}
		})
	}
}
