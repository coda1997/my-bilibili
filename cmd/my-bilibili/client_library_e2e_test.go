//go:build e2e

package main

import (
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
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
		if rows := c.group.library.page.Videos; len(rows) == 0 || rows[0].ID != first || len(a.shell.VisibleCoverIDs()) == 0 {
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
	click("上一页")
	click("云历史")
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
