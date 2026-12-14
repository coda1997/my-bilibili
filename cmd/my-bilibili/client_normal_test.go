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
	"sync"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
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
	mu      sync.Mutex
	paths   []string
	picture string
	image   []byte
	invalid bool
}

func (s *normalRecommendationRT) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, r.URL.Host+r.URL.Path)
	var data any
	switch r.URL.Host + r.URL.Path {
	case "api.bilibili.com/x/web-interface/nav":
		data = map[string]any{"code": -101, "data": map[string]any{"wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}}}
	case "api.bilibili.com/x/frontend/finger/spi":
		data = map[string]any{"code": 0, "data": map[string]any{"b_3": "SYNTHETIC_GUEST_ID"}}
	case "api.bilibili.com/x/web-interface/wbi/index/top/feed/rcmd":
		if r.Header.Get("Cookie") != "buvid3=SYNTHETIC_GUEST_ID" {
			s.invalid = true
		}
		data = map[string]any{"code": 0, "data": map[string]any{"item": []any{map[string]any{"goto": "av", "bvid": "BV0000000001", "title": "合成普通视频", "owner": map[string]any{"name": "合成作者"}, "duration": 30, "pic": s.picture}}}}
	case "i0.hdslb.com/bfs/archive/synthetic.png":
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

func TestNormalRecommendationCompositionUsesGuestAdapterAndVisiblePublicCovers(t *testing.T) {
	for _, picture := range []string{"http://i0.hdslb.com/bfs/archive/synthetic.png", "https://i0.hdslb.com/bfs/archive/synthetic.png?tracking=private", "https://other.example.test/bfs/archive/synthetic.png", "https://i0.hdslb.com/other/synthetic.png"} {
		t.Run(picture, func(t *testing.T) {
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
			rt := &normalRecommendationRT{picture: picture}
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 32, 18))); err != nil {
				t.Fatal(err)
			}
			rt.image = encoded.Bytes()
			backend.config.gateway = &coreGateway{}
			backend.config.store = &coreAccountStore{}
			backend.config.service = transport.New(rt)
			backend.config.coverTransport = rt
			backend.config.closeGateway = nil
			backend.config.historyStore = &coreHistoryStore{}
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
			a.syncViews()
			waitCore(t, c, func() bool { return c.group.feed.State().Phase == catalog.RecommendationReady })
			a.syncViews()
			if c.config.metrics.search.snapshot().calls != 0 {
				t.Fatal("feed used Search")
			}
			rt.mu.Lock()
			coldCalls := len(rt.paths)
			rt.mu.Unlock()
			if coldCalls != 3 {
				t.Fatal("cold load made extra calls or fetched hidden covers", coldCalls)
			}
			ui := gui.NewTester(a.testView, 800, 600)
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
