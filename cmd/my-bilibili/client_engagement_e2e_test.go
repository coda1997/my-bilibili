//go:build e2e

package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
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

// Hold a response after fakebili has applied the request. Even if the visit
// is canceled, the test controls when the transport hands the receipt back.
func holdResponse() (hold func(), started <-chan struct{}, release func()) {
	ready, resume := make(chan struct{}), make(chan struct{})
	release = sync.OnceFunc(func() { close(resume) })
	return func() { close(ready); <-resume }, ready, release
}

func TestFakeBiliEngagementUncertainFavorite(t *testing.T) {
	for _, first := range []string{"save", "relation"} {
		t.Run(first+" first", func(t *testing.T) {
			s := offlineServer(t)
			holdRead, reading, releaseRead := holdResponse()
			holdWrite, writing, releaseWrite := holdResponse()
			var delayRead atomic.Bool
			a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
				resp, err := s.RoundTrip(r)
				if err == nil && r.URL.Path == fakebili.Relation && delayRead.Swap(false) {
					holdRead()
				}
				if err == nil && r.URL.Path == fakebili.FavoriteDeal {
					holdWrite()
					resp.Body.Close()
					return nil, errors.New("lost favorite receipt")
				}
				return resp, err
			}))
			defer releaseRead()
			defer releaseWrite()
			ui := gui.NewTester(a.testView, 1120, 760)
			defer ui.Close()
			v := openEngagement(t, a, ui, "BV0000000002")
			g := a.core.group
			click := func(label string) {
				t.Helper()
				if err := ui.Click(label); err != nil {
					t.Fatal(err)
				}
				ui.Frame()
			}
			pump := func(ready func() bool) {
				t.Helper()
				waitCore(t, a.core, func() bool { a.syncViews(); ui.Frame(); return ready() })
			}
			const button = "收藏 · 89 · Offline 2"
			click(button)
			pump(func() bool { return g.saving == nil })
			delayRead.Store(true)
			if err := v.player.Engage(catalog.EngagementChange{Action: catalog.Like}); err != nil {
				t.Fatal(err)
			}
			pump(func() bool { return channelDone(reading) })
			click("从Offline favorites移除")
			pump(func() bool { return channelDone(writing) })
			click("关闭")
			ui.Advance(250 * time.Millisecond)
			if first == "save" {
				releaseWrite()
				pump(func() bool { return g.saving == nil })
				releaseRead()
			} else {
				releaseRead()
				pump(func() bool { return g.engaging == nil })
				releaseWrite()
			}
			pump(func() bool { return g.saving == nil && g.engaging == nil })
			fav, ok := ui.AccessNamed(button)
			if state := v.player.Engagement; state.Busy || state.Verified || !ok || fav.Selected || !ui.HasText("收藏更改待确认") {
				t.Fatalf("stale favorite after %s: %+v, selected=%t", first, state, fav.Selected)
			}
			click("重新核对")
			pump(func() bool { return g.engaging == nil })
			if state := v.player.Engagement; !state.Verified || state.Relation.Favorite || !state.Relation.Liked {
				t.Fatalf("fresh relation did not restore state: %+v", state)
			}
		})
	}
}

func TestFakeBiliEngagementPartialTriple(t *testing.T) {
	for _, tc := range []struct {
		name   string
		actual catalog.Relation
		next   string
	}{
		{"like and favorite only", catalog.Relation{Liked: true, Favorite: true}, "投币 · 302"},
		{"coins only", catalog.Relation{Coins: 2}, "点赞 · 1.3万"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := offlineServer(t)
			var partial atomic.Bool
			want := tc.actual
			a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
				resp, err := s.RoundTrip(r)
				if err == nil && r.URL.Path == fakebili.Triple {
					resp.Body.Close()
					partial.Store(true)
					return syntheticEnvelope(map[string]any{"like": want.Liked, "fav": want.Favorite, "coin": want.Coins > 0, "multiply": want.Coins})
				}
				if err == nil && r.URL.Path == fakebili.Relation && partial.Load() {
					resp.Body.Close()
					return syntheticEnvelope(map[string]any{"like": want.Liked, "favorite": want.Favorite, "coin": want.Coins})
				}
				return resp, err
			}))
			ui := gui.NewTester(a.testView, 1120, 760)
			defer ui.Close()
			v := openEngagement(t, a, ui, offlineVideo)
			if err := v.player.Engage(catalog.EngagementChange{Action: catalog.Triple}); err != nil {
				t.Fatal(err)
			}
			waitCore(t, a.core, func() bool {
				a.syncViews()
				ui.Frame()
				return !v.player.Engagement.Busy
			})
			state := v.player.Engagement
			fav, ok := ui.AccessNamed("收藏 · 89 · Offline 1")
			if !state.Verified || state.Relation != want || !ui.HasText("三连未全部完成") || !ok || fav.Selected != want.Favorite {
				t.Fatalf("partial triple published incorrect state: %+v, selected=%t", state, fav.Selected)
			}
			if floor := a.core.group.coinFloor[offlineVideo]; floor != want.Coins {
				t.Fatalf("coin floor %d, want %d", floor, want.Coins)
			}
			if want.Coins == 2 && v.player.Engage(catalog.EngagementChange{Action: catalog.Coin, Coins: 1}) != catalog.CoinLimit {
				t.Fatal("offered more coins after partial triple")
			}
			if next, ok := ui.AccessNamed(tc.next); !ok || next.Disabled {
				t.Fatalf("blocked missing action: %s", tc.next)
			}
		})
	}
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
	click("复制视频链接")
	if ui.Clipboard() != "https://www.bilibili.com/video/"+offlineVideo || !ui.HasExactText("已复制视频链接") {
		t.Fatal("share did not copy the current video and confirm it")
	}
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
	for _, name := range []string{"已三连", "已投满 2 枚 · 302"} {
		if button, ok := ui.AccessNamed(name); !ok || !button.Selected || !button.Disabled {
			t.Errorf("completed action %q: %+v", name, button)
		}
	}
	const favorite = "收藏 · 89 · Offline 1"
	if fav, ok := ui.AccessNamed(favorite); !ok || !fav.Selected {
		t.Fatal("saved button did not follow triple", ui.Texts())
	}
	s.SetFault(fakebili.FavoriteFolders, fakebili.Fault{Status: http.StatusServiceUnavailable})
	click(favorite)
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return g.saving == nil
	})
	click("关闭")
	ui.Advance(250 * time.Millisecond)
	if fav, ok := ui.AccessNamed(favorite); !ok || !fav.Selected || !v.player.Engagement.Relation.Tripled() {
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
	click(favorite)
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
	if fav, ok := ui.AccessNamed(favorite); !ok || fav.Selected || !ui.Focused(favorite) {
		t.Fatal("removing the last favorite did not clear the mark and restore focus")
	}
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

func TestFakeBiliEngagementBackDuringPayment(t *testing.T) {
	for name, action := range map[string]catalog.EngagementChange{
		"coin": {Action: catalog.Coin, Coins: 1}, "triple": {Action: catalog.Triple},
	} {
		t.Run(name, func(t *testing.T) {
			s := offlineServer(t)
			hold, processed, release := holdResponse()
			var posts atomic.Int32
			var stale atomic.Bool
			a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
				resp, err := s.RoundTrip(r)
				if err == nil && (r.URL.Path == fakebili.Coin || r.URL.Path == fakebili.Triple) && posts.Add(1) == 1 {
					hold()
				}
				if err == nil && r.URL.Path == fakebili.Relation && stale.Swap(false) {
					resp.Body.Close()
					return syntheticEnvelope(map[string]any{"like": false, "coin": 0, "favorite": false})
				}
				return resp, err
			}))
			defer release()
			ui := gui.NewTester(a.testView, 800, 600)
			defer ui.Close()
			old := openEngagement(t, a, ui, offlineVideo)
			g := a.core.group
			if err := old.player.Engage(action); err != nil {
				t.Fatal(err)
			}
			waitCore(t, a.core, func() bool { return channelDone(processed) })
			if err := ui.Click("返回"); err != nil {
				t.Fatal(err)
			}
			if old.ctx.Err() == nil || g.engaging == nil || channelDone(g.engaging.done) {
				t.Fatal("Back did not cancel the visit while retaining its pending receipt")
			}
			if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: offlineVideo}); err != nil {
				t.Fatal(err)
			}
			waitCore(t, a.core, func() bool {
				a.syncViews()
				ui.Frame()
				return a.mounted != nil && a.mounted != old && a.shell.PlayerVisible()
			})
			current := a.mounted
			if current.player.Engagement.Verified || old.player.Engage(action) != catalog.Canceled {
				t.Fatal("reopened visit accepted the old payment state")
			}
			stale.Store(true)
			release()
			waitCore(t, a.core, func() bool {
				a.syncViews()
				ui.Frame()
				return current.player.Engage != nil && g.engaging == nil
			})
			if g.coinFloor[offlineVideo] < 1 || current.player.Engagement.Verified || current.player.Engage(action) != catalog.Invalid || !ui.HasText("投币结果待确认") {
				t.Fatalf("late receipt or stale read unlocked payment: %+v", current.player.Engagement)
			}
			if err := ui.Click("重新核对"); err != nil {
				t.Fatal(err)
			}
			waitCore(t, a.core, func() bool {
				a.syncViews()
				return g.engaging == nil
			})
			want := catalog.Relation{Coins: 1}
			if action.Action == catalog.Triple {
				want = catalog.Relation{Liked: true, Coins: 2, Favorite: true}
			}
			if state := current.player.Engagement; !state.Verified || state.Relation != want || posts.Load() != 1 {
				t.Fatalf("recheck: %+v, POSTs: %d", state, posts.Load())
			}
		})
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
