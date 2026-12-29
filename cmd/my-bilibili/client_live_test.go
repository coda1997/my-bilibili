package main

import (
	"net/http"
	"sync/atomic"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

func offlineGuestClient(t *testing.T, rt http.RoundTripper) *clientApplication {
	t.Helper()
	gateway := accountapi.New(rt)
	h := &coreHarness{accountStore: &coreAccountStore{}, opener: &coreOpener{}}
	c, err := newClientCore(clientConfig{
		gateway: gateway, closeGateway: gateway.Close, store: h.accountStore, service: transport.New(rt), coverTransport: rt, opener: h.opener, policy: playback.HTTPSPolicy{}, reportHistory: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.core = c
	t.Cleanup(func() {
		c.RequestClose()
		waitCore(t, c, func() bool { return c.closed })
	})
	startCore(t, h)
	waitCore(t, c, func() bool {
		return c.account.Snapshot().Phase == account.SignedOut && c.group != nil && !c.group.retiring
	})
	return shellForCore(h)
}

func TestFakeBiliLiveBrowseGuestAndSignedIn(t *testing.T) {
	server := offlineServer(t)
	var followingHits atomic.Int32
	var recommendHits atomic.Int32
	a := offlineGuestClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fakebili.LiveFollowing:
			followingHits.Add(1)
		case fakebili.LiveRecommend:
			recommendHits.Add(1)
		}
		return server.RoundTrip(r)
	}))
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()

	// Guest clicks "直播" -> loads recommended live rooms without login.
	if err := ui.Click("直播"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return a.shell.LiveVisible() && ui.HasText("离线直播间 1")
	})
	if recommendHits.Load() == 0 {
		t.Fatal("expected recommended live rooms request")
	}
	if len(a.shell.VisibleCoverIDs()) == 0 {
		t.Fatal("expected visible live cover IDs")
	}

	// Guest switches to "关注正在直播" -> login prompt and zero following API calls.
	if err := ui.Click("关注正在直播"); err != nil {
		t.Fatal(err)
	}
	a.syncViews()
	ui.Frame()
	if !ui.HasText("登录后查看关注主播的直播") || !ui.HasText("前往登录") {
		t.Fatal("guest following live tab missing login prompt")
	}
	if followingHits.Load() != 0 {
		t.Fatalf("guest following tab unexpectedly hit LiveFollowing %d times", followingHits.Load())
	}

	// Sign in and load followed live rooms.
	signInOffline(t, a.core)
	if err := ui.Click("直播"); err != nil {
		t.Fatal(err)
	}
	a.syncViews()
	ui.Frame()
	if err := ui.Click("关注正在直播"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return ui.HasText("关注直播") && ui.HasText("离线直播间 1")
	})
	if followingHits.Load() == 0 {
		t.Fatal("signed-in following tab did not request LiveFollowing")
	}
}

func TestFakeBiliLiveDirectURLShortIDPlaybackSwitchAndIsolation(t *testing.T) {
	server := offlineServer(t)
	var forbiddenHits atomic.Int32
	var badCookieHits atomic.Int32
	a := offlineClient(t, metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fakebili.HistoryReport, fakebili.DanmakuSegment, fakebili.Related, fakebili.Comments:
			forbiddenHits.Add(1)
		}
		if r.Header.Get("Cookie") != "" && r.URL.Host != "api.bilibili.com" && r.URL.Host != "api.live.bilibili.com" {
			badCookieHits.Add(1)
		}
		return server.RoundTrip(r)
	}))
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()

	// Paste short live URL with tracking query in search field.
	if err := ui.Click("搜索视频或粘贴链接"); err != nil {
		t.Fatal(err)
	}
	ui.Type("https://live.bilibili.com/3?from=search")
	ui.Key(0, gui.KeyEnter)

	// Wait for canonical room 23058 to start playing.
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		v := a.core.group.video
		if v == nil {
			return false
		}
		s := v.session.State()
		return a.shell.PlayerVisible() && s.DetailPhase == app.DetailReady && s.Video.IsLive() &&
			s.Playback.State == playback.Playing && len(s.Lines) >= 2 && len(s.Qualities) >= 2
	})

	v := a.core.group.video
	s := v.session.State()
	if s.Video.Live.RoomID != 23058 || s.Video.Live.ShortID != 3 {
		t.Fatalf("short ID did not resolve to canonical room: %+v", s.Video.Live)
	}
	if v.player.Panel != nil || v.overlay != nil || v.loader != nil {
		t.Fatal("live session must not mount VOD panel, danmaku overlay, or danmaku loader")
	}

	// Switch live line and quality through the player session.
	initialLine := s.PlaybackLine
	var nextLine app.LineID
	for _, line := range s.Lines {
		if line.ID != initialLine {
			nextLine = line.ID
			break
		}
	}
	if err := v.player.Player.SelectLine(nextLine); err != nil {
		t.Fatalf("SelectLine(%q): %v", nextLine, err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return v.session.State().PlaybackLine == nextLine && v.session.State().ResolvingPart == ""
	})

	initialQuality := v.session.State().PlaybackQuality
	var nextQuality app.QualityID
	for _, q := range v.session.State().Qualities {
		if q.ID != initialQuality {
			nextQuality = q.ID
			break
		}
	}
	if err := v.player.Player.SelectQuality(nextQuality); err != nil {
		t.Fatalf("SelectQuality(%q): %v", nextQuality, err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return v.session.State().PlaybackQuality == nextQuality && v.session.State().ResolvingPart == ""
	})

	// Refresh live stream via player button.
	genBefore := v.session.State().Playback.Generation
	if err := ui.Click("刷新直播"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return v.session.State().Playback.Generation > genBefore && v.session.State().Playback.State == playback.Playing
	})

	// Verify VOD isolation and cookie host allowlist.
	if forbiddenHits.Load() != 0 {
		t.Fatalf("live playback triggered %d forbidden VOD requests (history/danmaku/related/comments)", forbiddenHits.Load())
	}
	if badCookieHits.Load() != 0 {
		t.Fatalf("sent cookies to %d non-allowlisted hosts", badCookieHits.Load())
	}

	// Leave live room cleanly.
	if err := ui.Click("返回"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		return !a.shell.PlayerVisible() && a.core.group.video == nil
	})
}

func TestFakeBiliLiveSearchOfflineAndRoundStates(t *testing.T) {
	server := offlineServer(t)
	a := offlineClient(t, server)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()

	// Search live rooms under the "直播间" scope tab.
	if err := ui.Click("视频搜索"); err != nil {
		t.Fatal(err)
	}
	a.syncViews()
	ui.Frame()
	if err := ui.Click("直播间"); err != nil {
		t.Fatal(err)
	}
	a.syncViews()
	ui.Frame()
	if err := a.core.group.browser.SearchWithOptions("离线", catalog.SearchOptions{Live: true, Order: catalog.ByOnline}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		s := a.core.group.browser.State()
		return s.Phase == catalog.SearchReady && len(s.LiveRooms) > 0 && ui.HasText("离线直播间")
	})

	// Open offline room 10090 -> shows offline banner without opening playback engine.
	if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.LiveEntry, ID: "10090"}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		v := a.core.group.video
		return v != nil && a.shell.PlayerVisible() && v.session.State().DetailPhase == app.DetailReady && ui.HasText("主播暂未开播")
	})
	if a.core.group.video.session.State().Playback.State != playback.Idle {
		t.Fatalf("offline room should stay Idle, got %v", a.core.group.video.session.State().Playback.State)
	}

	// Flip room 10090 live and click "刷新状态" -> transitions to Playing.
	server.SetLiveStatus(10090, int(catalog.LiveStreaming))
	if err := ui.Click("刷新状态"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		v := a.core.group.video
		return v != nil && v.session.State().Playback.State == playback.Playing
	})

	// Open round room 10091 -> shows round banner without opening playback engine.
	if err := a.core.OpenEntry(catalog.Entry{Kind: catalog.LiveEntry, ID: "10091"}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, a.core, func() bool {
		a.syncViews()
		ui.Frame()
		v := a.core.group.video
		return v != nil && a.shell.PlayerVisible() && v.session.State().DetailPhase == app.DetailReady && ui.HasText("当前为轮播状态，暂不支持轮播流")
	})
	if a.core.group.video.session.State().Playback.State != playback.Idle {
		t.Fatalf("round room should stay Idle, got %v", a.core.group.video.session.State().Playback.State)
	}
}
