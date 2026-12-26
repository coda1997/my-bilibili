//go:build e2e

package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
)

func openEngagement(t *testing.T, a *clientApplication, ui *gui.Tester, id string) *clientVideo {
	t.Helper()
	if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: id}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return a.mounted != nil && a.mounted.player.Engagement.Verified
	})
	ui.Advance(300 * time.Millisecond)
	return a.mounted
}

func TestFakeBiliEngagementRoundTrip(t *testing.T) {
	s := offlineServer(t)
	a := offlineClient(t, s)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	g := a.core.group
	v := openEngagement(t, a, ui, offlineVideo)
	click := func(label string) {
		t.Helper()
		if err := ui.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, ui.Texts())
		}
		ui.Frame()
	}
	verify := func(want catalog.Relation) {
		t.Helper()
		waitCore(t, a.core, func() bool {
			a.syncViews()
			ui.Frame()
			return g.engaging == nil
		})
		ui.Advance(250 * time.Millisecond)
		if state := v.player.Engagement; !state.Verified || state.Relation != want || state.Error != catalog.None {
			t.Fatalf("want %+v, got %+v", want, state)
		}
	}
	verify(catalog.Relation{})
	click("点赞 · 1.3万")
	verify(catalog.Relation{Liked: true})
	click("已点赞 · 1.3万")
	verify(catalog.Relation{})
	click("投币 · 302")
	click("投 1 枚")
	verify(catalog.Relation{Coins: 1})
	if err := v.player.Engage(catalog.EngagementChange{Action: catalog.Coin, Coins: 2}); err != catalog.CoinLimit {
		t.Fatal(err)
	}
	click("一键三连")
	click("确认三连")
	verify(catalog.Relation{Liked: true, Coins: 2, Favorite: true})
	if fav, ok := ui.AccessNamed("收藏 · Offline 1"); !ok || !fav.Selected {
		t.Fatal("saved button did not follow triple", ui.Texts())
	}
	s.SetFault(fakebili.FavoriteFolders, fakebili.Fault{Status: http.StatusServiceUnavailable})
	click("收藏 · Offline 1")
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return g.saving == nil
	})
	click("关闭")
	ui.Advance(250 * time.Millisecond)
	if fav, ok := ui.AccessNamed("收藏 · Offline 1"); !ok || !fav.Selected || !v.player.Engagement.Relation.Tripled() {
		t.Fatal("a failed read erased the verified favorite")
	}
	s.SetFault(fakebili.FavoriteFolders, fakebili.Fault{})
	item, err := g.catalog.Saved(t.Context(), offlineVideo, catalog.Favorites)
	if err != nil || len(item.Destinations) != 1 || !item.Destinations[0].Saved {
		t.Fatal(item, err)
	}
	if _, err := g.catalog.Engage(t.Context(), 1, catalog.EngagementChange{Action: catalog.Coin, Coins: 1}); err != catalog.CoinLimit {
		t.Fatal(err)
	}
	click("收藏 · Offline 1")
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return g.saving == nil
	})
	click("从Offline favorites移除")
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return g.saving == nil
	})
	click("关闭")
	ui.Advance(250 * time.Millisecond)
	verify(catalog.Relation{Liked: true, Coins: 2})
	click("返回")
	v = openEngagement(t, a, ui, "BV0000000002")
	verify(catalog.Relation{Favorite: true})
	click("投币 · 302")
	click("投 2 枚")
	verify(catalog.Relation{Favorite: true, Coins: 2})
}

func TestFakeBiliEngagementStaleCoinReadRequiresRecheck(t *testing.T) {
	for _, action := range []catalog.EngagementChange{{Action: catalog.Coin, Coins: 1}, {Action: catalog.Triple}} {
		testStalePayment(t, action)
	}
}

func testStalePayment(t *testing.T, action catalog.EngagementChange) {
	t.Helper()
	s := offlineServer(t)
	var staleReads atomic.Bool
	a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		resp, err := s.RoundTrip(r)
		if err == nil && r.URL.Path == fakebili.Triple {
			resp.StatusCode = http.StatusBadGateway
		}
		if err == nil && r.URL.Path == fakebili.Relation && staleReads.Load() {
			resp.Body.Close()
			const stale = `{"code":0,"data":{"like":false,"coin":0,"favorite":false}}`
			resp.Body, resp.ContentLength = io.NopCloser(strings.NewReader(stale)), int64(len(stale))
		}
		return resp, err
	}))
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	v := openEngagement(t, a, ui, offlineVideo)
	staleReads.Store(true)
	if err := v.player.Engage(action); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		waitCore(t, a.core, func() bool {
			a.syncViews()
			ui.Frame()
			return a.mounted != nil && a.mounted.player.Engage != nil && !a.mounted.player.Engagement.Busy
		})
		v = a.mounted
		if v.player.Engagement.Verified || v.player.Engage(action) != catalog.Invalid {
			t.Fatal("offered payment again on a stale read", i, action)
		}
		if i == 0 {
			if err := ui.Click("重新核对"); err != nil {
				t.Fatal(err)
			}
		} else if i == 1 {
			if err := ui.Click("返回"); err != nil {
				t.Fatal(err)
			}
			if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: offlineVideo}); err != nil {
				t.Fatal(err)
			}
		}
	}
	staleReads.Store(false)
	if err := ui.Click("重新核对"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		return v.player.Engagement.Verified
	})
	if v.player.Engagement.Relation.Coins != 1 && action.Action == catalog.Coin || action.Action == catalog.Triple && !v.player.Engagement.Relation.Tripled() {
		t.Fatal("recheck repeated payment")
	}
}

func TestFakeBiliEngagementReconcilesWithoutRepeatingAndRetires(t *testing.T) {
	s := offlineServer(t)
	var posts atomic.Int32
	a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		resp, err := s.RoundTrip(r)
		if err == nil && r.URL.Path == fakebili.Coin {
			posts.Add(1)
			resp.Body.Close()
			return nil, errors.New("lost receipt")
		}
		return resp, err
	}))
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	v := openEngagement(t, a, ui, offlineVideo)
	submit := v.player.Engage
	coin := catalog.EngagementChange{Action: catalog.Coin, Coins: 1}
	if submit(coin) != nil || submit(coin) != catalog.Unavailable {
		t.Fatal("did not serialize submissions")
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		return !v.player.Engagement.Busy
	})
	if posts.Load() != 1 || v.player.Engagement.Relation.Coins != 1 || !v.player.Engagement.Verified {
		t.Fatal(posts.Load(), v.player.Engagement)
	}
	s.SetFault(fakebili.Relation, fakebili.Fault{Malformed: true})
	if err := submit(catalog.EngagementChange{Action: catalog.Like}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return !v.player.Engagement.Busy
	})
	if v.player.Engagement.Verified || submit(coin) != catalog.Invalid || !ui.HasText("重新核对") {
		t.Fatal("uncertain result enabled another write")
	}
	s.SetFault(fakebili.Relation, fakebili.Fault{})
	if err := ui.Click("重新核对"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		return v.player.Engagement.Verified && v.player.Engagement.Relation.Liked
	})
	started := make(chan struct{}, 1)
	s.SetFault(fakebili.Triple, fakebili.Fault{Started: started, Block: make(chan struct{})})
	if err := submit(catalog.EngagementChange{Action: catalog.Triple}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool { return channelDone(started) })
	pending := a.core.group.engaging
	if err := (clientAccountController{a.core}).Logout(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return a.core.account.Snapshot().Phase == account.SignedOut && channelDone(pending.done)
	})
	signInOffline(t, a.core)
	a.syncViews()
	other := openEngagement(t, a, ui, offlineVideo)
	if submit(coin) != catalog.Canceled || other.player.Engagement.Relation != (catalog.Relation{}) || posts.Load() != 1 {
		t.Fatal("replacement account inherited engagement")
	}
}
