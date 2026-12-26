//go:build e2e

package main

import (
	"net/http"
	"sync/atomic"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
)

func TestFakeBiliCommentVisit(t *testing.T) {
	s := offlineServer(t)
	var reads, writes atomic.Int32
	a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fakebili.Comments:
			reads.Add(1)
		case fakebili.CommentAdd:
			writes.Add(1)
		}
		return s.RoundTrip(r)
	}))
	ui := gui.NewTester(a.testView, 1440, 1000)
	t.Cleanup(ui.Close)
	wait := func(ready func() bool) {
		t.Helper()
		waitCore(t, a.core, func() bool {
			a.syncViews()
			ui.Frame()
			return ready()
		})
	}
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatal(err, ui.Texts())
		}
	}
	open := func(id string) {
		t.Helper()
		if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: id}); err != nil {
			t.Fatal(err)
		}
		wait(func() bool { return a.mounted != nil && ui.HasText("评论") })
	}
	open("BV0000000002")
	if reads.Load() != 0 {
		t.Fatal("comments loaded before selection")
	}
	started, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	s.SetFault(fakebili.Comments, fakebili.Fault{Started: started, Canceled: canceled, Block: make(chan struct{})})
	click("评论")
	wait(func() bool { return channelDone(started) })
	s.SetFault(fakebili.Comments, fakebili.Fault{})
	click("最新")
	d := a.mounted.player.Panel.Discussion
	wait(func() bool { return channelDone(canceled) })
	wait(func() bool { return d.Pending == nil && ui.HasText("Comment 23") })
	if d.Roots.Sort != catalog.Latest || reads.Load() != 2 {
		t.Fatal("superseded hot read reached latest")
	}
	click("相关推荐")
	click("评论")
	for range 3 {
		a.syncViews()
		ui.Frame()
	}
	if reads.Load() != 2 || !ui.HasText("Comment 23") {
		t.Fatal("tab switch reloaded comments")
	}
	list, ok := ui.Find("视频评论")
	if !ok {
		t.Fatal("missing comments list")
	}
	bottom := func(label string) {
		t.Helper()
		for range 8 {
			ui.Scroll(list.Center(), 0, 3000)
			ui.Frame()
			if item, ok := ui.AccessNamed(label); ok && !item.Offscreen && item.Bounds.H >= 28 {
				return
			}
		}
		t.Fatal("unreachable footer", label, ui.Texts())
	}
	bottom("加载更多评论")
	s.SetFault(fakebili.Comments, fakebili.Fault{Code: -403})
	click("加载更多评论")
	wait(func() bool { return d.Roots.Error == catalog.Restricted })
	if len(d.Roots.Comments) != 20 {
		t.Fatal("lost first page")
	}
	s.SetFault(fakebili.Comments, fakebili.Fault{})
	bottom("重新加载")
	click("重新加载")
	wait(func() bool { return d.Pending == nil && len(d.Roots.Comments) == 23 })
	click("热门")
	wait(func() bool { return d.Pending == nil && ui.HasText("赞 25") })
	root := d.Roots.Comments[0]
	childID := root.Replies[0].ID
	click("赞 25")
	wait(func() bool { return ui.HasText("已赞 26") })
	click("展开 12 条回复")
	wait(func() bool {
		return d.Pending == nil && d.Threads[root.ID] != nil && len(d.Threads[root.ID].Comments) == 10
	})
	var replyButtons []gui.Rect
	for _, node := range ui.AccessAll() {
		if node.Name == "回复" && !node.Offscreen {
			replyButtons = append(replyButtons, node.Bounds)
		}
	}
	if len(replyButtons) < 2 {
		t.Fatal("missing child action")
	}
	ui.ClickAt(replyButtons[1].Center())
	ui.Type("thread response")
	click("发送")
	wait(func() bool { return ui.HasText("thread response") && d.Pending == nil })
	posted := d.Threads[root.ID].Comments[0]
	if posted.ParentID != childID || posted.RootID != root.ID || writes.Load() != 1 {
		t.Fatal("wrong target or duplicate send")
	}
	click("写评论")
	ui.Type("top level")
	ui.Key(0, gui.KeyEnter)
	wait(func() bool { return d.Pending == nil && ui.HasText("top level") })
	if writes.Load() != 2 || d.Roots.Comments[0].Message != "top level" {
		t.Fatal("top-level post missing")
	}
	click("返回")
	open(offlineVideo)
	next := a.mounted.player.Panel.Discussion
	if next == d || len(next.Roots.Comments) != 0 || len(next.Threads) != 0 {
		t.Fatal("new visit inherited comments")
	}
	click("评论")
	wait(func() bool { return next.Pending == nil && ui.HasText("赞 25") })
	if len(next.Roots.Comments) != 1 || next.Roots.Comments[0].Liked {
		t.Fatal("comment action leaked to next video")
	}
	click("写评论")
	ui.Type("private draft")
	old := a.mounted
	s.SetFault(fakebili.Comments, fakebili.Fault{Started: started, Canceled: canceled, Block: make(chan struct{})})
	click("最新")
	wait(func() bool { return channelDone(started) })
	if err := (clientAccountController{a.core}).Logout(); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return channelDone(canceled) })
	wait(func() bool {
		state := a.core.account.Snapshot()
		return !state.Busy && state.Phase == account.SignedOut && a.core.group != nil && !a.core.group.retiring && a.mounted == nil
	})
	if !old.comments.finished() || old.ctx.Err() == nil {
		t.Fatal("logout did not retire comment read")
	}
	s.SetFault(fakebili.Comments, fakebili.Fault{})
	signInOffline(t, a.core)
	a.syncViews()
	open(offlineVideo)
	click("评论")
	replacement := a.mounted.player.Panel.Discussion
	wait(func() bool { return replacement.Pending == nil && ui.HasText("赞 25") })
	send, ok := ui.AccessNamed("发送")
	if replacement == next || replacement.Roots.Sort != catalog.Hot || !ok || !send.Disabled {
		t.Fatal("replacement inherited draft or sort")
	}
}
