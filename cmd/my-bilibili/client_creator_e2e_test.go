//go:build e2e

package main

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/playback"
)

const offlineCreator = "查看Fixture Studio的投稿"

type creatorHarness struct {
	*clientApplication
	ui *gui.Tester
	t  *testing.T
}

func creatorClient(t *testing.T, rt http.RoundTripper) creatorHarness {
	a := offlineClient(t, rt)
	a.core.config.pauseSettled = func(playback.Engine) bool { return true }
	a.shell.Account = accountview.NewPane(clientAccountController{a.core}, a.shell.DismissAccount)
	ui := gui.NewTester(a.testView, 1120, 760)
	t.Cleanup(ui.Close)
	return creatorHarness{a, ui, t}
}

func (h creatorHarness) click(label string) {
	h.t.Helper()
	if err := h.ui.Click(label); err != nil {
		h.t.Fatal(err, h.ui.Texts())
	}
	h.ui.Frame()
}

func (h creatorHarness) wait(ready func() bool) {
	h.t.Helper()
	waitCore(h.t, h.core, func() bool {
		h.syncViews()
		h.advanceSuspension(time.Now())
		h.ui.Frame()
		return ready()
	})
}

func (h creatorHarness) space() *desktop.CreatorVisit {
	h.t.Helper()
	h.click(offlineCreator)
	h.wait(func() bool {
		visit := h.shell.ActiveCreator()
		if visit == nil {
			return false
		}
		s := visit.State()
		if s.ProfileError != catalog.None || s.VideoError != catalog.None {
			h.t.Fatal(s.ProfileError, s.VideoError)
		}
		return s.Profile.MID > 0 && s.Page != nil && !s.Changing
	})
	return h.shell.ActiveCreator()
}

func TestFakeBiliCreatorSpace(t *testing.T) {
	server := offlineServer(t)
	var writes atomic.Int32
	h := creatorClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == fakebili.ModifyRelation {
			writes.Add(1)
		}
		return server.RoundTrip(r)
	}))
	h.click("我的收藏")
	h.wait(func() bool { return h.ui.HasText("Offline 2") })
	visit := h.space()
	if s := visit.State(); s.Profile.Followed || s.Profile.Followers != 123 || len(s.Page.Videos) != 20 || s.Page.TotalResults != 22 {
		t.Fatal(s)
	}
	started, release := make(chan struct{}, 1), make(chan struct{})
	server.SetFault(fakebili.ModifyRelation, fakebili.Fault{Started: started, Block: release})
	h.click("关注")
	h.wait(func() bool { return channelDone(started) })
	if !visit.State().Changing || h.creatorAction(visit, desktop.ToggleFollow) != catalog.Canceled {
		t.Fatal("accepted a second submission")
	}
	close(release)
	h.wait(func() bool { return !visit.State().Changing })
	if s := visit.State(); !s.Profile.Followed || s.Profile.Followers != 124 || writes.Load() != 1 {
		t.Fatal(s, writes.Load())
	}
	h.click("已关注，点击取消关注")
	h.wait(func() bool { return !visit.State().Changing })
	if s := visit.State(); s.Profile.Followed || s.Profile.Followers != 123 || writes.Load() != 2 {
		t.Fatal(s, writes.Load())
	}
	server.SetFault(fakebili.CreatorVideos, fakebili.Fault{Status: 503})
	list, ok := h.ui.Find("UP 主投稿列表")
	if !ok {
		t.Fatal("missing submission list")
	}
	h.ui.Scroll(list.Center(), 0, 5000)
	h.wait(func() bool { return visit.State().VideoError != catalog.None })
	server.SetFault(fakebili.CreatorVideos, fakebili.Fault{})
	for range 4 {
		h.ui.Scroll(list.Center(), 0, 500)
		h.syncViews()
		h.ui.Frame()
	}
	if s := visit.State(); s.Loading || s.VideoError == catalog.None || len(s.Page.Videos) != 20 {
		t.Fatal("retried automatically or dropped first page")
	}
	h.click("重试")
	h.wait(func() bool { return len(visit.State().Page.Videos) == 22 })
	h.ui.Scroll(list.Center(), 0, 500)
	h.ui.Frame()
	const card = "Offline 22 · Fixture Studio · 01:00"
	before, ok := h.ui.Find(card)
	if !ok {
		t.Fatal("missing appended video")
	}
	if _, ok := h.ui.Find("稍后再看 · Offline 22"); !ok {
		t.Fatal("missing card actions")
	}
	h.click(card)
	h.wait(func() bool {
		return h.shell.PlayerVisible() && h.mounted.session.State().Playback.State == playback.Playing
	})
	if h.mounted.session.State().Video.ID != "BV0000000022" {
		t.Fatal("opened wrong submission")
	}
	h.click("返回")
	h.wait(func() bool { return h.shell.ActiveCreator() == visit && !visit.State().Changing })
	if after, ok := h.ui.Find(card); !ok || before != after {
		t.Fatal("lost submission viewport", before, after)
	}
	h.click("返回")
	h.wait(func() bool { return h.ui.HasText("Offline 2") && h.shell.LibrarySection() == catalog.Favorites })
}

func TestFakeBiliCreatorPlayerAndGuest(t *testing.T) {
	s := offlineServer(t)
	h := creatorClient(t, s)
	v := openEngagement(t, h.clientApplication, h.ui, offlineVideo)
	h.wait(func() bool {
		return v.session.State().Playback.State == playback.Playing && suspendEligible(v.session.State())
	})
	h.space()
	if h.shell.PlayerVisible() || v.session.State().DesiredPlaying {
		t.Fatal("player remained active")
	}
	h.click("返回")
	h.wait(func() bool { return h.shell.PlayerVisible() && h.mounted == v })
	h.space()
	h.click("Offline 2 · Fixture Studio · 01:00")
	h.wait(func() bool { return h.shell.PlayerVisible() && h.mounted.session.State().Video.ID == "BV0000000002" })
	h.click("返回")
	h.wait(func() bool { return h.shell.ActiveCreator() != nil })
	h.click("返回")
	h.wait(func() bool { return h.shell.PlayerVisible() && h.mounted.session.State().Video.ID == offlineVideo })
	h.click("返回")
	if err := (clientAccountController{h.core}).Logout(); err != nil {
		t.Fatal(err)
	}
	h.wait(func() bool {
		return h.core.account.Snapshot().Phase == account.SignedOut && h.scope != nil && !h.scope.scope.State().Authenticated
	})
	if err := h.search("Offline"); err != nil {
		t.Fatal(err)
	}
	h.wait(func() bool { return h.ui.HasText("Offline 1") })
	visit := h.space()
	if visit.State().SignedIn || h.creatorAction(visit, desktop.ToggleFollow) != catalog.LoginRequired {
		t.Fatal("guest could write")
	}
	h.click("登录后关注")
	if !h.ui.HasText("开始扫码登录") {
		t.Fatal(h.ui.Texts())
	}
	s.SetFault(fakebili.Generate, fakebili.Fault{Status: 503})
	h.click("开始扫码登录")
	h.wait(func() bool { return h.core.account.Snapshot().Phase == account.Failed })
	h.click("关闭面板")
	if h.shell.ActiveCreator() != visit {
		t.Fatal("guest lost space on dismiss")
	}
	h.wait(func() bool { return h.core.group.creator.active == visit && !visit.State().Changing })
	if err := h.creatorAction(visit, desktop.LoadSubmissions); err != nil {
		t.Fatal("failed QR attempt blocked public submissions", err)
	}
	h.wait(func() bool { return visit.State().Page.Number == 2 })
}

func TestFakeBiliCreatorRequestRetirement(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		action     desktop.CreatorAction
		writes     int32
	}{
		{"profile", fakebili.CreatorInfo, desktop.CheckCreator, 0},
		{"submissions", fakebili.CreatorVideos, desktop.LoadSubmissions, 0},
		{"follow", fakebili.ModifyRelation, desktop.ToggleFollow, 1},
	} {
		for _, transition := range []string{"switch", "close"} {
			t.Run(tc.name+"/"+transition, func(t *testing.T) {
				server := offlineServer(t)
				hold, started, release := holdResponse()
				defer release()
				var armed atomic.Bool
				var writes atomic.Int32
				var requestCtx context.Context
				h := creatorClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
					if r.URL.Path == fakebili.ModifyRelation {
						writes.Add(1)
					}
					if r.URL.Path != tc.path || !armed.Swap(false) {
						return server.RoundTrip(r)
					}
					// Let fakebili finish the operation, but deliver the response
					// even if the original request is canceled during retirement.
					requestCtx = r.Context()
					resp, err := server.RoundTrip(r.Clone(t.Context()))
					if err != nil || resp.StatusCode != http.StatusOK {
						t.Error("expected a successful response before retirement", err)
					}
					hold()
					return resp, err
				}))
				h.click("我的收藏")
				h.wait(func() bool { return h.ui.HasText("Offline 2") })
				visit := h.space()
				c, old := h.core, h.core.group
				mid := old.scope.VerifiedMID()
				armed.Store(true)
				if err := h.creatorAction(visit, tc.action); err != nil {
					t.Fatal(err)
				}
				h.wait(func() bool { return channelDone(started) })
				if err := requestCtx.Err(); err != nil {
					t.Fatal("request already canceled before retirement", err)
				}
				pending := old.creator.profile
				if tc.action == desktop.LoadSubmissions {
					pending = old.creator.videos
				}
				if transition == "close" {
					c.RequestClose(false)
				} else {
					controller := clientAccountController{c}
					if err := controller.Logout(); err != nil {
						t.Fatal(err)
					}
					h.wait(func() bool {
						s := c.account.Snapshot()
						return !s.Busy && s.Phase == account.SignedOut
					})
					if err := controller.Begin(); err != nil {
						t.Fatal(err)
					}
					h.wait(func() bool {
						s := c.account.Snapshot()
						return !s.Busy && s.Phase == account.SignedIn
					})
				}
				waitCore(t, c, func() bool { return requestCtx.Err() != nil })
				h.syncViews()
				if requestCtx.Err() != context.Canceled || channelDone(pending.done) || h.shell.ActiveCreator() != nil {
					t.Fatal("retirement did not cancel and detach the blocked request", requestCtx.Err())
				}
				if transition == "close" {
					if c.closed || c.PendingOwners() == 0 || !slices.Contains(c.ownerChannels(), (<-chan struct{})(pending.done)) {
						t.Fatal("close abandoned the blocked creator worker")
					}
					release()
					waitCore(t, c, func() bool { return c.closed })
					if c.PendingOwners() != 0 {
						t.Fatal("creator worker outlived shutdown")
					}
				} else {
					if c.group != old || !old.retiring {
						t.Fatal("rebound before the retired creator worker exited")
					}
					release()
					h.wait(func() bool { return h.scope != nil && h.scope != old })
					if h.scope.scope.VerifiedMID() == mid || h.shell.ActiveCreator() != nil {
						t.Fatal("replacement account retained the retired visit")
					}
					if err := h.openCreator(visit.MID); err != nil {
						t.Fatal(err)
					}
					h.wait(func() bool { return !h.scope.creator.busy() })
					if h.creatorAction(visit, desktop.ToggleFollow) != catalog.Canceled {
						t.Fatal("old visit could follow on behalf of the replacement account")
					}
					s := h.shell.ActiveCreator().State()
					if !s.SignedIn || s.Profile.MID != visit.MID || s.Profile.Followed || s.Page == nil || s.Page.Number != 1 || len(s.Page.Videos) != 20 {
						t.Fatal("replacement account inherited stale creator data", s)
					}
				}
				if !channelDone(pending.done) {
					t.Fatal("creator worker outlived its scope")
				}
				if pending.code != catalog.Canceled || writes.Load() != tc.writes {
					t.Fatal("retired request was accepted or replayed", pending.code, writes.Load())
				}
			})
		}
	}
}

func TestFakeBiliCreatorUncertainFollowAcrossVisits(t *testing.T) {
	server := offlineServer(t)
	hold, writing, release := holdResponse()
	defer release()
	var writes atomic.Int32
	h := creatorClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		resp, err := server.RoundTrip(r)
		if err == nil && r.URL.Path == fakebili.ModifyRelation {
			if writes.Add(1) == 1 {
				hold()
			}
			resp.Body.Close()
			return nil, catalog.Network
		}
		return resp, err
	}))
	h.click("我的收藏")
	h.wait(func() bool { return h.ui.HasText("Offline 2") })
	first := h.space()
	h.click("Offline 1 · Fixture Studio · 01:00")
	h.wait(func() bool {
		return h.shell.PlayerVisible() && h.mounted.session.State().Playback.State == playback.Playing
	})
	h.ui.Advance(300 * time.Millisecond)
	h.space()
	h.click("关注")
	h.wait(func() bool { return channelDone(writing) })
	h.click("返回")
	h.wait(func() bool { return h.shell.PlayerVisible() })
	h.click("返回")
	h.wait(func() bool { return h.shell.ActiveCreator() == first && first.State().Changing })
	release()
	h.wait(func() bool { return !first.State().Changing })
	if !first.State().Profile.Followed || writes.Load() != 1 {
		t.Fatal("earlier visit lost pending follow", first.State(), writes.Load())
	}
	h.click("已关注，点击取消关注")
	h.wait(func() bool { return first.State().ProfileError == catalog.Network })
	h.click("重新核对")
	h.wait(func() bool { return !first.State().Changing })
	if first.State().Profile.Followed || first.State().ProfileError != catalog.None || writes.Load() != 2 {
		t.Fatal("recheck repeated the write or failed to reconcile", first.State(), writes.Load())
	}
}
