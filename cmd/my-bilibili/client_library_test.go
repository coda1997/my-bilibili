package main

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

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
