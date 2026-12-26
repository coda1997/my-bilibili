package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func TestLibraryAppendKeepsFirstCopyAndBoundsSnapshot(t *testing.T) {
	var l clientLibrary
	first := catalog.LibraryVideo{Summary: catalog.Summary{ID: "BV0000000001", Title: "first"}}
	next := catalog.LibraryRequest{Section: catalog.Favorites, Folder: 7, Page: 2}
	l.accept(&libraryRead{request: catalog.LibraryRequest{Section: catalog.Favorites}, page: catalog.LibraryPage{
		Folder: 7, Folders: []catalog.Folder{{ID: 7}}, Videos: []catalog.LibraryVideo{first}, Next: next,
	}})
	original := l.page
	page := catalog.LibraryPage{Folder: 7, Next: catalog.LibraryRequest{Section: catalog.Favorites, Folder: 7, Page: 3}}
	for n := 1; n <= libraryLimit+1; n++ {
		page.Videos = append(page.Videos, catalog.LibraryVideo{Summary: catalog.Summary{ID: catalog.VideoID(fmt.Sprintf("BV%010d", n))}})
	}
	l.accept(&libraryRead{request: next, mode: libraryAppend, page: page})
	if len(original.Videos) != 1 || len(l.page.Folders) != 1 || len(l.page.Videos) != libraryLimit || l.page.Videos[0] != first ||
		l.page.Videos[1] != page.Videos[1] || !l.capped || l.page.Next.Section != 0 {
		t.Fatal("append lost snapshot, folder metadata, order, or upper bound")
	}
	l.accept(&libraryRead{request: catalog.LibraryRequest{Section: catalog.WatchLater}, page: catalog.LibraryPage{Videos: page.Videos}})
	if len(l.page.Videos) != len(page.Videos) || l.capped {
		t.Fatal("watch later was truncated")
	}
}

func TestLibraryRetryLeaveAndCloseJoin(t *testing.T) {
	var count atomic.Int32
	var release sync.Once
	gate := make(chan struct{})
	pending := make(chan *http.Request, 1)
	h := newCoreHarnessWithTransport(t, true, metricsRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/x/v2/history/toview" {
			t.Error("unexpected read")
		}
		if count.Add(1) == 1 {
			return nil, catalog.Network
		}
		pending <- req
		<-gate
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"list":[]}}`))}, nil
	}))
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	if err := ui.Click("稍后再看"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool {
		a.syncViews()
		ui.Frame()
		return ui.HasText("重试")
	})
	if err := ui.Click("重试"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { return len(pending) > 0 })
	req := <-pending
	if err := ui.Click("视频搜索"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { return req.Context().Err() != nil })
	if err := ui.Click("关注动态"); err != nil {
		t.Fatal(err)
	}
	a.syncViews()
	if count.Load() != 2 || h.core.group.library.joined() {
		t.Fatal("started replacement before canceled read ended")
	}
	h.core.RequestClose(false)
	h.core.Tick()
	if h.core.closed || h.core.PendingOwners() == 0 {
		t.Fatal("abandoned in-flight read")
	}
	release.Do(func() { close(gate) })
	waitCore(t, h.core, func() bool { return h.core.closed })
}

func TestGuestLibraryHasLoginActionAndNoRequests(t *testing.T) {
	h := newCoreHarnessWithTransport(t, false, metricsRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected guest read")
		return nil, catalog.Network
	}))
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	if err := ui.Click("历史"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"B 站", "关注动态", "稍后再看", "我的收藏"} {
		if err := ui.Click(name); err != nil {
			t.Fatal(err)
		}
		a.syncViews()
		ui.Frame()
		if !ui.HasText("前往登录") || len(a.shell.VisibleCoverIDs()) != 0 {
			t.Fatal(name)
		}
	}
}
