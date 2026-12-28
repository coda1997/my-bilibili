//go:build e2e

package main

import (
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/cmd/my-bilibili/internal/liveverify"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/desktop/pages/browse"
	"my-bilibili/internal/playback"
)

func TestFakeBiliLibraryManagement(t *testing.T) {
	s := offlineServer(t)
	a := offlineClient(t, s)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatal(label, err, ui.Texts())
		}
		ui.Frame()
	}
	l := &a.core.group.library
	wait := func() *catalog.LibraryPage {
		t.Helper()
		waitCore(t, a.core, func() bool {
			a.syncViews()
			ui.Frame()
			if l.failed != nil {
				t.Fatal(l.failed.code)
			}
			return l.page != nil && l.pending == nil
		})
		return l.page
	}
	click("历史")
	original := wait()
	click("记录中 · 暂停")
	if !wait().HistoryPaused {
		t.Fatal("pause did not persist")
	}
	click("已暂停 · 恢复")
	if wait().HistoryPaused {
		t.Fatal("resume did not persist")
	}
	click("搜索历史")
	ui.Type("Offline 22")
	ui.Key(0, gui.KeyEnter)
	if p := wait(); len(p.Videos) != 1 || p.Videos[0].ArchiveID != 22 {
		t.Fatal(p.Keyword, len(p.Videos))
	}
	click("更多 · Offline 22")
	click("删除这条历史")
	if l.pending != nil || !ui.Focused("取消") {
		t.Fatal("deletion before confirmation")
	}
	click("确认删除")
	if p := wait(); len(p.Videos) != 0 || p.Keyword != "Offline 22" {
		t.Fatal("filter lost on delete")
	}
	click("清除筛选")
	if len(wait().Videos) != 20 {
		t.Fatal("history did not reset to first page")
	}
	if err := a.libraryAction(browse.State{Section: catalog.CloudHistory, Page: original}, browse.Action{Change: catalog.LibraryChange{Kind: catalog.ClearHistory}}); err != catalog.Canceled {
		t.Fatal("stale clear", err)
	}
	click("清空历史")
	click("确认清空")
	if len(wait().Videos) != 0 {
		t.Fatal("history not cleared")
	}
	click("我的收藏")
	wait()
	click("管理")
	click("新建收藏夹")
	click("收藏夹名称")
	ui.Type("周末")
	click("保存")
	if p := wait(); len(p.Folders) != 2 || !p.Folders[1].Custom {
		t.Fatal("folder not created", p.Folders)
	}
	click("最近收藏")
	click("最新发布")
	if p := wait(); p.Order != catalog.NewlyPublished || p.Videos[0].ArchiveID != 22 {
		t.Fatal("sort not applied")
	}
	click("更多 · Offline 22")
	click("复制到其他收藏夹")
	click("周末")
	wait()
	click("切换收藏夹")
	click("周末")
	if p := wait(); len(p.Videos) != 1 || p.Videos[0].ArchiveID != 22 {
		t.Fatal("copy target")
	}
	click("管理")
	click("删除收藏夹")
	click("确认删除")
	if p := wait(); len(p.Folders) != 1 || p.SelectedFolder().Custom {
		t.Fatal("did not select default")
	}
	if err := a.core.group.scope.SetSaved(t.Context(), catalog.WatchLater, 1, 0, true); err != nil {
		t.Fatal(err)
	}
	click("稍后再看")
	if len(wait().Videos) != 1 {
		t.Fatal("watch later not seeded")
	}
	click("清空稍后再看")
	click("确认清空")
	if len(wait().Videos) != 0 {
		t.Fatal("watch later not cleared")
	}
}

func TestFakeBiliHistoryStatusAndFilterRecovery(t *testing.T) {
	s := offlineServer(t)
	s.SetFault(fakebili.HistoryShadow, fakebili.Fault{Malformed: true})
	a := offlineClient(t, s)
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	l := &a.core.group.library
	wait := func() {
		t.Helper()
		waitCore(t, a.core, func() bool { a.syncViews(); ui.Frame(); return l.page != nil && l.pending == nil })
	}
	a.shell.ShowHistory()
	wait()
	if !ui.HasText("记录状态未知") || len(l.page.Videos) == 0 || l.page.Allows(catalog.LibraryChange{Kind: catalog.PauseHistory}) {
		t.Fatal("unverified toggle exposed")
	}
	s.SetFault(fakebili.HistoryShadow, fakebili.Fault{})
	filter := catalog.LibraryFilter{Keyword: "Offline 22"}
	if err := a.libraryAction(browse.State{Section: catalog.CloudHistory, Page: l.page}, browse.Action{Filter: &filter}); err != nil {
		t.Fatal(err)
	}
	wait()
	s.SetFault(fakebili.HistorySearch, fakebili.Fault{Status: 503})
	if err := ui.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	wait()
	if button, ok := ui.AccessNamed("清空历史"); l.failed == nil || !ok || !button.Disabled {
		t.Fatal("stale snapshot allowed a destructive operation")
	}
	if err := ui.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	wait()
	if l.failed != nil || l.page.Keyword != "" || len(l.page.Videos) != 20 {
		t.Fatal("could not leave failed search")
	}
}

func TestFakeBiliManagementSwitchJoinsWrite(t *testing.T) {
	s := offlineServer(t)
	a := offlineClient(t, s)
	c := a.core
	old := c.group
	a.shell.ShowHistory()
	waitCore(t, c, func() bool { a.syncLibrary(old); return old.library.page != nil })
	started, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	s.SetFault(fakebili.HistoryClear, fakebili.Fault{Started: started, Canceled: canceled, Block: make(chan struct{})})
	state := browse.State{Section: catalog.CloudHistory, Page: old.library.page}
	clear := browse.Action{Change: catalog.LibraryChange{Kind: catalog.ClearHistory}}
	if err := a.libraryAction(state, clear); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool { return channelDone(started) })
	op := old.library.pending
	if err := a.libraryAction(state, clear); err != catalog.Canceled {
		t.Fatal("duplicate write", err)
	}
	if err := (clientAccountController{c}).Logout(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		return c.account.Snapshot().Phase == account.SignedOut && c.group != nil && c.group != old && channelDone(canceled)
	})
	if !channelDone(op.done) || op.code != catalog.Canceled {
		t.Fatal("retired write still active")
	}
	signInOffline(t, c)
	a.syncViews()
	if err := a.libraryAction(state, clear); err != catalog.Canceled {
		t.Fatal("old snapshot accepted", err)
	}
	p, err := c.group.catalog.Library(t.Context(), catalog.LibraryRequest{Section: catalog.CloudHistory})
	if err != nil || len(p.Videos) != 20 {
		t.Fatal("replacement account changed", err)
	}
}

func TestFakeBiliLibraryAppendErrorRequiresManualRetry(t *testing.T) {
	server := offlineServer(t)
	a := offlineClient(t, server)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	wait := func(text string) {
		t.Helper()
		waitCore(t, a.core, func() bool { a.syncViews(); ui.Frame(); return ui.HasText(text) })
	}
	if err := ui.Click("关注动态"); err != nil {
		t.Fatal(err)
	}
	wait("加载更多")
	l := &a.core.group.library
	first := l.page
	server.SetFault(fakebili.Following, fakebili.Fault{Status: 503})
	if err := ui.Click("加载更多"); err != nil {
		t.Fatal(err)
	}
	wait("重试")
	server.SetFault(fakebili.Following, fakebili.Fault{})
	for range 5 {
		ui.Scroll(gui.Point{X: 400, Y: 300}, 0, 800)
		ui.Frame()
	}
	if l.page != first || l.failed == nil || l.pending != nil || !ui.HasText(first.Videos[0].Title) {
		t.Fatal("append error retried or discarded the previous page")
	}
	if err := ui.Click("重试"); err != nil {
		t.Fatal(err)
	}
	wait("已显示全部视频")
	if len(l.page.Videos) != 2 || l.page.Videos[0] != first.Videos[0] || l.page.Videos[1].ID == first.Videos[0].ID {
		t.Fatal("retry did not append from the failed cursor")
	}
}

func TestLibrarySignedInBrowseResumeAndBack(t *testing.T) {
	c, backend, _ := syntheticCore(t, signedInRecommendations)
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
	scroll := func(label string, delta float32) {
		t.Helper()
		list, ok := ui.Find(label)
		if !ok {
			t.Fatal("list missing", label)
		}
		ui.Scroll(list.Center(), 0, delta)
		ui.Frame()
	}
	appendVideos := func(section catalog.LibrarySection, label string) {
		t.Helper()
		scroll(label, 3000)
		waitCore(t, c, func() bool {
			a.syncViews()
			ui.Frame()
			l := &c.group.library
			return l.pending == nil && l.page != nil && len(l.page.Videos) == 12
		})
		l := &c.group.library
		var next catalog.LibraryRequest
		if section == catalog.Following {
			next = catalog.LibraryRequest{Section: section, Offset: "9002"}
		}
		if l.section != section || l.page.Videos[0].ID != "BV0000000001" || l.page.Videos[8].ID != "BV0000000009" || l.page.Next != next {
			t.Fatal("append lost order or returned the wrong cursor", l.page.Next)
		}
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
	appendVideos(catalog.Following, "关注动态列表")
	l := &c.group.library
	videos, next := slices.Clone(l.page.Videos), l.page.Next
	const followingCard = "原创测试视频 09 · 测试 UP 主 · 00:30"
	position, ok := ui.Find(followingCard)
	if !ok {
		t.Fatal("missing appended Following card")
	}
	l.accepted = time.Now().Add(-3 * time.Minute)
	click("我的收藏")
	loaded(catalog.Favorites, "BV0000000001")
	reads := c.config.metrics.api.snapshot().calls
	click("关注动态")
	loaded(catalog.Following, "BV0000000001")
	if c.config.metrics.api.snapshot().calls != reads || !slices.Equal(l.page.Videos, videos) || l.page.Next != next {
		t.Fatal("returning to expired Following reloaded or lost the accumulated videos or cursor")
	}
	if after, ok := ui.Find(followingCard); !ok || after != position {
		t.Fatal("returning to expired Following moved the appended card", position, after)
	}
	click("刷新")
	loaded(catalog.Following, "BV0000000001")
	if len(c.group.library.page.Videos) != 8 || !ui.HasText("原创测试视频 01") {
		t.Fatal("refresh did not replace the list at the top")
	}
	click("我的收藏")
	loaded(catalog.Favorites, "BV0000000001")
	appendVideos(catalog.Favorites, "我的收藏列表")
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
	if len(c.group.library.page.Videos) != 24 || ui.HasText("原创测试视频 21") {
		t.Fatal("watch later should mount only the viewport of a complete snapshot")
	}
	scroll("稍后再看列表", 3000)
	if !ui.HasText("原创测试视频 21") || ui.HasText("原创测试视频 01") || !ui.HasText("已显示全部视频") {
		t.Fatal("watch later did not scroll to the final row")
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
	c.group.library.accepted = time.Now().Add(-3 * time.Minute)
	const deep = "原创测试视频 22 · 测试 UP 主 · 00:30"
	card, found := ui.Find(deep)
	if !found {
		t.Fatal("missing deep watch later card")
	}
	click(deep)
	waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return a.mounted != nil })
	click("返回")
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		return c.group.library.pending == nil && ui.Focused(deep)
	})
	if after, found := ui.Find(deep); !found || after != card {
		t.Fatal("automatic revalidation moved the restored card", card, after)
	}
	ui.Advance(200 * time.Millisecond)
	scroll("稍后再看列表", -3000)
	click("历史")
	loaded(catalog.CloudHistory, "BV0000000001")
	appendVideos(catalog.CloudHistory, "B 站历史列表")
	scroll("B 站历史列表", -3000)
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
	click("刷新")
	if ui.HasText("原创测试视频") || len(a.shell.VisibleCoverIDs()) > 0 || len(c.coverDemand) > 0 {
		t.Fatal("logout exposed another cached page")
	}
}

func TestSaveFromRecommendationsAndPlayer(t *testing.T) {
	c, backend, _ := syntheticCore(t, signedInRecommendations)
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
	c, backend, _ := syntheticCore(t, "recommendations")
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

func TestLibraryReopenUsesOnlyServerProgress(t *testing.T) {
	for _, tab := range []string{"稍后再看", "历史"} {
		t.Run(tab, func(t *testing.T) {
			c, b, engines := syntheticCore(t, signedInRecommendations)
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
			wait(func() bool { return a.mounted.session.State().Playback.Position == 19*time.Second })
			click("返回")
			wait(list)
			if !ui.HasText("继续播放 · 00:03") || ui.HasText("继续播放 · 00:19") {
				t.Error("card did not retain server progress")
			}
			click(name)
			wait(playing)
			if got := a.mounted.session.State().Playback.Position; got != 3*time.Second {
				t.Fatalf("resumed at %s", got)
			}
			if c.group.library.page.Videos[0].Position != 3*time.Second {
				t.Fatal("modified server snapshot")
			}
		})
	}
}
