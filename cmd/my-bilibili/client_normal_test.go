//go:build !e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
)

func TestNormalClientModeCannotReadSyntheticEnvironment(t *testing.T) {
	t.Setenv("MY_BILIBILI_E2E_CLIENT_SCENARIO", "history-corrupt")
	t.Setenv("MY_BILIBILI_E2E_HISTORY_DIR", t.TempDir())
	t.Setenv("MY_BILIBILI_E2E_SCENARIO", "delayed")
	e2e, scene, err := clientBuildMode()
	if err != nil || e2e || scene != "" {
		t.Fatal("normal build used synthetic environment")
	}
	if _, err := composeClient("", clientOptions{scenario: "search"}); err != catalog.Invalid {
		t.Fatal("normal composition admitted a synthetic selector")
	}
}

type normalRecommendationRT struct {
	mu       sync.Mutex
	paths    []string
	picture  string
	image    []byte
	signedIn bool
	invalid  bool
}

func (s *normalRecommendationRT) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, r.URL.Host+r.URL.Path)
	var session string
	if s.signedIn {
		session = "SESSDATA=SYNTHETIC_CLIENT_ONLY"
	}
	var data any
	switch r.URL.Host + r.URL.Path {
	case "api.bilibili.com/x/web-interface/nav":
		if r.Header.Get("Cookie") != session {
			s.invalid = true
		}
		code := -101
		if s.signedIn {
			code = 0
		}
		data = map[string]any{"code": code, "data": map[string]any{"isLogin": s.signedIn, "wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}}}
	case "api.bilibili.com/x/frontend/finger/spi":
		if s.signedIn || r.Header.Get("Cookie") != "" {
			s.invalid = true
		}
		data = map[string]any{"code": 0, "data": map[string]any{"b_3": "SYNTHETIC_GUEST_ID"}}
	case "api.bilibili.com/x/web-interface/wbi/index/top/feed/rcmd":
		if !s.signedIn {
			session = "buvid3=SYNTHETIC_GUEST_ID"
		}
		if r.Header.Get("Cookie") != session {
			s.invalid = true
		}
		if s.signedIn && r.URL.Query().Get("fresh_idx") == "2" {
			data = map[string]any{"code": -101}
			break
		}
		data = map[string]any{"code": 0, "data": map[string]any{"item": []any{map[string]any{"goto": "av", "bvid": "BV0000000001", "title": "合成普通视频", "owner": map[string]any{"name": "合成作者"}, "duration": 30, "pic": s.picture}}}}
	case "i0.hdslb.com/bfs/archive/synthetic.png@320w_180h_1c.jpg":
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
			s.invalid = true
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(s.image))}, nil
	default:
		s.invalid = true
		return nil, catalog.Unsupported
	}
	body, _ := json.Marshal(data)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func startNormalRecommendations(t *testing.T, rt *normalRecommendationRT) *clientApplication {
	t.Helper()
	backend, err := composeClient("", clientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if backend.config.newFeed == nil || len(backend.config.feed) != 0 {
		t.Fatal("normal root omitted live source or substituted fixtures")
	}
	// Retire the unused lazy capabilities before replacing external boundaries.
	backend.config.service.Close()
	backend.config.closeGateway()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 32, 18))); err != nil {
		t.Fatal(err)
	}
	rt.image = encoded.Bytes()
	store := &coreAccountStore{}
	if rt.signedIn {
		store.material = coreMaterial(t)
	}
	backend.config.gateway = &coreGateway{}
	backend.config.store = store
	backend.config.service = transport.New(rt)
	backend.config.coverTransport = rt
	backend.config.imageCache = nil
	backend.config.closeGateway = nil
	backend.config.historyStore = &coreHistoryStore{}
	backend.config.preferenceStore = nil
	backend.config.opener = &coreOpener{}
	c, err := newClientCore(backend.config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.RequestClose(false); waitCore(t, c, func() bool { return c.closed }) })
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := &clientApplication{core: c}
	a.wireShell()
	waitCore(t, c, func() bool {
		a.syncViews()
		return c.group != nil && c.group.feed.State().Phase == catalog.RecommendationReady
	})
	if c.config.metrics.search.snapshot().calls != 0 {
		t.Fatal("feed used Search")
	}
	return a
}

func TestNormalRecommendationCompositionUsesGuestAdapterAndVisiblePublicCovers(t *testing.T) {
	for _, picture := range []string{"http://i0.hdslb.com/bfs/archive/synthetic.png", "https://i0.hdslb.com/bfs/archive/synthetic.png?tracking=private", "https://other.example.test/bfs/archive/synthetic.png", "https://i0.hdslb.com/other/synthetic.png"} {
		t.Run(picture, func(t *testing.T) {
			rt := &normalRecommendationRT{picture: picture}
			a := startNormalRecommendations(t, rt)
			c := a.core
			rt.mu.Lock()
			coldCalls := len(rt.paths)
			rt.mu.Unlock()
			if coldCalls != 3 {
				t.Fatal("cold load made extra calls or fetched hidden covers", coldCalls)
			}
			ui := gui.NewTester(a.testView, 800, 600)
			defer ui.Close()
			ui.Frame()
			if picture == "http://i0.hdslb.com/bfs/archive/synthetic.png" {
				if len(c.coverDemand) != 1 {
					t.Fatal("visible public cover not demanded")
				}
				waitCore(t, c, func() bool { return c.group.covers.State().Cached == 1 })
			} else {
				for range 3 {
					c.Tick()
					time.Sleep(time.Millisecond)
				}
				if len(c.coverDemand) != 0 || c.group.feed.State().Videos[0].CoverID != "" {
					t.Fatal("disallowed picture was registered/demanded")
				}
			}
			rt.mu.Lock()
			defer rt.mu.Unlock()
			wantCalls := 3
			if picture == "http://i0.hdslb.com/bfs/archive/synthetic.png" {
				wantCalls = 4
			}
			if rt.invalid || len(rt.paths) != wantCalls {
				t.Fatal("unexpected route/credentials", rt.paths)
			}
		})
	}
}

func TestNormalSignedInRecommendationsExpireOnRefresh(t *testing.T) {
	rt := &normalRecommendationRT{signedIn: true, picture: "http://i0.hdslb.com/bfs/archive/synthetic.png"}
	a := startNormalRecommendations(t, rt)
	c, old := a.core, a.core.group
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	ui.Frame()
	waitCore(t, c, func() bool { return old.covers.State().Cached == 1 })
	if !c.feedEligible() || !old.scope.State().Authenticated || !ui.HasText("合成普通视频") {
		t.Fatal("restored account did not reach its own recommendation grid")
	}
	if err := ui.Click("换一换"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		a.syncViews()
		return c.account.Snapshot().Phase == account.Expired && c.group != nil && c.group != old
	})
	ui.Frame()
	if state := c.account.Snapshot(); !state.Stored || state.SessionEpoch != 0 || c.feedEligible() || !ui.HasText(c.feedNotice()) {
		t.Fatal("feed expiry did not surface the retained account's login state")
	}
	if ui.HasText("合成普通视频") || ui.HasText("换一换") || len(a.shell.VisibleCoverIDs()) != 0 || old.covers.State().Cached != 0 ||
		!scopeDone(old) || c.group.feed.Metrics().Calls != 0 || len(c.coverDemand) != 0 {
		t.Fatal("feed expiry retained private results or admitted a guest request")
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.invalid || len(rt.paths) != 4 {
		t.Fatal("expected one feed preparation, two feed reads and one public cover", rt.paths)
	}
}

func TestNormalSignedInRecommendationsLocalExpiry(t *testing.T) {
	for _, event := range []string{"tick", "return", "open", "refresh"} {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rt := &normalRecommendationRT{signedIn: true, picture: "http://i0.hdslb.com/bfs/archive/synthetic.png"}
				a := startNormalRecommendations(t, rt)
				c, old := a.core, a.core.group
				ui := gui.NewTester(a.testView, 800, 600)
				defer ui.Close()
				ui.Frame()
				waitCore(t, c, func() bool { return old.covers.State().Cached == 1 })
				if !ui.HasText("合成普通视频") || !ui.HasText("换一换") {
					t.Fatal("signed-in batch did not mount")
				}
				if event == "return" {
					a.shell.ShowCatalog()
					ui.Frame()
				}
				// The synthetic session lasts one hour. Input and navigation can
				// arrive before the next scheduled UI update.
				time.Sleep(time.Hour)
				switch event {
				case "tick":
					a.tick()
				case "return":
					a.tick()
					if old.scope.State().Closed {
						t.Fatal("hidden feed interrupted Discover")
					}
					a.shell.ShowRecommendations()
				case "open":
					if err := ui.Click("合成普通视频 · 合成作者 · 00:30"); err != nil {
						t.Fatal(err)
					}
				case "refresh":
					if err := ui.Click("换一换"); err != nil {
						t.Fatal(err)
					}
				}
				ui.Frame()
				if s := c.account.Snapshot(); s.Phase != account.Expired || !s.Stored || s.SessionEpoch != 0 || !old.scope.State().Closed {
					t.Fatal("local expiry left a usable account or lost the stored login")
				}
				if !ui.HasText(c.feedNotice()) || ui.HasText("合成普通视频") || ui.HasText("换一换") || c.pending != nil ||
					len(a.shell.VisibleCoverIDs()) != 0 || old.covers.State().Cached != 0 || len(c.coverDemand) != 0 {
					t.Fatal("expired recommendations remained visible or actionable")
				}
				if ui.HasText("输入内容不符合要求") {
					t.Fatal("an expired card reported invalid input alongside the login notice")
				}
				if n := strings.Count(strings.Join(ui.Texts(), "\n"), "登录已失效"); n != 1 {
					t.Fatalf("got %d login expiry notices on the home screen, want one", n)
				}
				a.shell.ShowCatalog()
				ui.Frame()
				if !ui.HasText("登录已失效，请在账号页重新登录。") {
					t.Fatal("leaving home lost the account expiry banner")
				}
				waitCore(t, c, func() bool { return c.group != nil && c.group != old })
				if !scopeDone(old) || old.feed.Metrics().Calls != 1 || c.group.feed.Metrics().Calls != 0 {
					t.Fatal("expiry left a worker or triggered another request")
				}
				rt.mu.Lock()
				defer rt.mu.Unlock()
				if rt.invalid || len(rt.paths) != 3 {
					t.Fatal("expected one feed preparation, one feed read and one public cover", rt.paths)
				}
			})
		})
	}
}

func TestNormalReadonlyVerifierDoesNotConstructRecommendations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("successful on-disk verification requires POSIX private file modes")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	planPath := filepath.Join(root, "plan.json")
	const plan = `{"version":1,"run_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","query":"synthetic query","video_id":"BV0000000001","selected_result":0,"part_page":0,"quality_index":0,"launch":1}`
	if err := os.WriteFile(planPath, []byte(plan), 0600); err != nil {
		t.Fatal(err)
	}
	options, err := parseClientOptions([]string{"--verify-readonly", planPath}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := composeClient("", options)
	if err != nil {
		t.Fatal(err)
	}
	defer b.config.closeGateway()
	defer b.config.service.Close()
	if b.verify == nil {
		t.Fatal("normal client ignored the requested verification plan")
	}
	if b.config.preferenceStore != nil {
		t.Fatal("read-only verification must not access device preferences")
	}
	t.Cleanup(b.verify.Stop)
	if b.config.newFeed != nil || len(b.config.feed) != 0 {
		t.Fatal("P0 verifier enabled recommendation source")
	}
	b.config.gateway = &coreGateway{}
	b.config.store = &coreAccountStore{}
	b.config.historyStore = &coreHistoryStore{}
	b.config.opener = &coreOpener{}
	c, err := newClientCore(b.config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.RequestClose(false); waitCore(t, c, func() bool { return c.closed }) })
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := &clientApplication{core: c, backend: b}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	if c.group.feed != nil || a.shell.RecommendationsVisible() || c.config.metrics.api.snapshot().calls != 0 || c.config.metrics.cover.snapshot().calls != 0 {
		t.Fatal("P0 verifier admitted feed or cover work")
	}
}
