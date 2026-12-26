//go:build e2e

package main

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
)

func TestFakeBiliAdvancedSearch(t *testing.T) {
	server := offlineServer(t)
	requests := make(chan url.Values, 24)
	a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == fakebili.Search {
			requests <- r.URL.Query()
		}
		return server.RoundTrip(r)
	}))
	var opened int64
	a.shell.OpenCreator = func(id int64) error { opened = id; return nil }
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatal(err)
		}
		ui.Frame()
	}
	scroll := func() {
		t.Helper()
		list, ok := ui.Find("搜索结果")
		if !ok {
			t.Fatal("missing result list")
		}
		ui.Scroll(list.Center(), 0, 5000)
		ui.Frame()
	}
	check := func(page int, order, duration, category, direction string) catalog.SearchState {
		t.Helper()
		var state catalog.SearchState
		waitCore(t, a.core, func() bool {
			a.syncViews()
			ui.Frame()
			state = a.core.group.browser.State()
			if state.Error != catalog.None {
				t.Fatal(state.Error)
			}
			return state.Phase == catalog.SearchReady && !state.LoadingMore && state.Page == page && len(requests) != 0
		})
		q := <-requests
		kind := "video"
		if direction != "" {
			kind = "bili_user"
		}
		if q.Get("keyword") != "Offline" || q.Get("search_type") != kind || q.Get("page") != strconv.Itoa(page) ||
			q.Get("order") != order || q.Get("duration") != duration || q.Get("tids") != category ||
			q.Get("order_sort") != direction || len(requests) != 0 {
			t.Fatalf("unexpected %s request: page=%s order=%s duration=%s category=%s direction=%s", kind,
				q.Get("page"), q.Get("order"), q.Get("duration"), q.Get("tids"), q.Get("order_sort"))
		}
		return state
	}
	click("视频搜索")
	ui.Type("Offline")
	ui.Key(0, gui.KeyEnter)
	check(1, "totalrank", "0", "0", "")
	scroll()
	if s := check(2, "totalrank", "0", "0", ""); len(s.Results) != 22 || s.Results[20].ID != "BV0000000021" {
		t.Fatal("video page not appended")
	}
	click("综合排序")
	click("最多播放")
	if s := check(1, "click", "0", "0", ""); len(s.Results) != 20 || s.Results[0].ID != "BV0000000022" {
		t.Fatal("sort did not replace results")
	}
	if row, ok := ui.AccessByRole(gui.RoleListItem, "Offline 22"); !ok || row.Offscreen {
		t.Fatal("sorting did not reset the viewport")
	}
	click("全部时长")
	click("60 分钟以上")
	check(1, "click", "4", "0", "")
	click("全部分区")
	click("游戏")
	if s := check(1, "click", "4", "4", ""); len(s.Results) != 1 || s.Results[0].ID != "BV0000000004" {
		t.Fatal("combined filters did not narrow the response")
	}
	click("清除筛选")
	check(1, "click", "0", "0", "")
	click("UP 主")
	if s := check(1, "0", "", "", "0"); len(s.Results) != 0 || len(s.Creators) != 20 || s.Creators[0].AvatarID == "" ||
		!ui.HasText("认证工作室") || !ui.HasText("离线创作者") {
		t.Fatal("creator search missing profile fields")
	}
	waitCore(t, a.core, func() bool {
		ui.Frame()
		_, visible := ui.Find("Offline Studio 01的头像")
		return visible
	})
	click("粉丝数")
	check(1, "fans", "", "", "0")
	click("从高到低")
	check(1, "fans", "", "", "1")
	scroll()
	s := check(2, "fans", "", "", "1")
	if len(s.Creators) != 22 || s.Creators[20].Name != "Offline Studio 21" {
		t.Fatal("creator page not appended")
	}
	scroll()
	click("查看Offline Studio 21的投稿")
	if opened != s.Creators[20].ID || a.core.group.video != nil {
		t.Fatal("creator action did not use OpenCreator")
	}
	click("视频")
	check(1, "totalrank", "0", "0", "")
}
