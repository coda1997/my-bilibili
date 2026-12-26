//go:build e2e

package main

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	mediaapi "my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/fixture"
	"my-bilibili/internal/playback"
)

// Count at the transport boundary so an in-memory hit costs zero requests.
// Only the synthetic routes can answer. Never record headers or query strings.
type perfRoutes struct {
	*syntheticClientRoutes
	imageDelay time.Duration
	mu         sync.Mutex
	seen       map[string]bool
	perfCounts
}

type perfCounts struct {
	images, duplicates, api, nav, details, resolves int
}

func (r *perfRoutes) counts() perfCounts {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.perfCounts
}

func (r *perfRoutes) RoundTrip(req *http.Request) (*http.Response, error) {
	image := req.URL.Host == "i0.hdslb.com" || req.URL.Host == "cover.example.test"
	r.mu.Lock()
	if image {
		r.images++
		if r.seen[req.URL.Path] {
			r.duplicates++
		}
		r.seen[req.URL.Path] = true
	} else {
		r.api++
		switch req.URL.Path {
		case "/x/web-interface/nav":
			r.nav++
		case "/x/web-interface/view":
			r.details++
		case "/x/player/wbi/playurl":
			r.resolves++
		}
	}
	r.mu.Unlock()
	if image && r.imageDelay > 0 {
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(r.imageDelay):
		}
	}
	return r.syntheticClientRoutes.RoundTrip(req)
}

type perfClient struct {
	*clientApplication
	b       *testing.B
	ui      *gui.Tester
	routes  *perfRoutes
	updates <-chan func()
}

func newPerfClient(b *testing.B, width, height float32, delay time.Duration) *perfClient {
	b.Helper()
	routes, err := newSyntheticClientRoutes(signedInRecommendations, nil)
	if err != nil {
		b.Fatal(err)
	}
	material, err := syntheticClientMaterial()
	if err != nil {
		b.Fatal(err)
	}
	local, err := fixture.New("../../internal/fixture/assets")
	if err != nil {
		b.Fatal(err)
	}
	requests := &perfRoutes{syntheticClientRoutes: routes, imageDelay: delay, seen: make(map[string]bool)}
	gateway := accountapi.New(requests)
	core, err := newClientCore(clientConfig{
		gateway: gateway, closeGateway: gateway.Close, store: &syntheticAccountStore{material: material},
		service: transport.New(requests), coverTransport: requests, historyStore: &browseHistory{},
		opener: &coreOpener{}, fixtureAudio: true,
		newFeed: func(_ *transport.Scope, c *catalogapi.Client) catalog.RecommendationSource { return c },
		newSource: func(s *transport.Scope, c *catalogapi.Client, e catalog.Entry) (app.Source, error) {
			source, err := mediaapi.NewSource(s, c, e)
			if err != nil {
				return nil, err
			}
			return &syntheticNativeSource{Source: source, fixture: local, limit: routes.limit()}, nil
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	a := &clientApplication{core: core}
	a.wireShell()
	if err := core.Start(context.Background()); err != nil {
		b.Fatal(err)
	}
	a.syncViews()
	ui := gui.NewTester(a.render, width, height)
	updates := make(chan func(), 1)
	a.pump = startClientPump(func(update func()) { updates <- update }, a.tick, 40*time.Millisecond)
	return &perfClient{a, b, ui, requests, updates}
}

func (p *perfClient) close() {
	p.pump.Stop()
	<-p.pump.Done()
	p.ui.Close()
	p.core.RequestClose(false)
	deadline := time.Now().Add(5 * time.Second)
	for !p.core.closed {
		p.core.Tick()
		if time.Now().After(deadline) {
			p.b.Fatal("client did not close")
		}
		time.Sleep(time.Millisecond)
	}
	if p.core.closeError != nil {
		p.b.Fatal(p.core.closeError)
	}
}

func (p *perfClient) wait(stage string, ready func() bool) {
	p.b.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for !ready() {
		select {
		case <-deadline.C:
			p.b.Fatal("fixture did not reach ", stage)
		case update := <-p.updates:
			update()
			p.ui.Frame()
		}
	}
}

func (p *perfClient) click(label string) time.Time {
	p.b.Helper()
	start := time.Now()
	if err := p.ui.Click(label); err != nil {
		p.b.Fatal(err)
	}
	p.ui.Frame()
	return start
}

func (p *perfClient) visible(label string) {
	p.b.Helper()
	p.wait(label, func() bool { return p.ui.HasText(label) })
}

// Record the first complete frame. Keep sampling for one idle update to
// include late requests and detect a drained queue with missing images.
func (p *perfClient) homeImages(cards int, start time.Time) (time.Duration, int) {
	idle, missing := 0, 0
	var elapsed time.Duration
	p.wait("home images", func() bool {
		covers, creators, account := 0, 0, 0
		for _, label := range p.ui.Texts() {
			switch label {
			case "视频封面":
				covers++
			case "测试 UP 主的头像":
				creators++
			case "风铃的头像":
				account++
			}
		}
		missing = max(0, cards-covers) + max(0, cards-creators) + max(0, 1-account)
		if missing == 0 && elapsed == 0 {
			elapsed = time.Since(start)
		}
		if g := p.core.group; g != nil && g.covers != nil {
			s := g.covers.State()
			if !s.Closed && s.Active+s.Pending == 0 && len(p.shell.VisibleCoverIDs()) == cards {
				idle++
				return idle >= 2
			}
		}
		idle = 0
		return false
	})
	return elapsed, missing
}

type perfSamples []time.Duration

func (samples perfSamples) report(b *testing.B, name string) {
	slices.Sort(samples)
	ms := func(percent int) float64 {
		rank := (len(samples)*percent + 99) / 100
		return float64(samples[rank-1]) / float64(time.Millisecond)
	}
	b.ReportMetric(ms(50), name+"-p50-ms")
	b.ReportMetric(ms(95), name+"-p95-ms")
}

// Each sample has its own application, account scope, cache and timer.
func perfVisits(b *testing.B, width, height float32, delay time.Duration, visit func(*perfClient)) {
	for b.Loop() {
		func() {
			p := newPerfClient(b, width, height, delay)
			defer p.close()
			p.visible("原创推荐视频 01")
			visit(p)
		}()
	}
}

func BenchmarkPerfBrowse(b *testing.B) {
	b.Run("Images100ms", func(b *testing.B) {
		var samples perfSamples
		var requests, duplicates int
		perfVisits(b, 1120, 760, 100*time.Millisecond, func(p *perfClient) {
			elapsed, missing := p.homeImages(9, time.Now())
			if missing != 0 {
				b.Fatalf("missing %d home images", missing)
			}
			samples = append(samples, elapsed)
			counts := p.routes.counts()
			requests = max(requests, counts.images)
			duplicates = max(duplicates, counts.duplicates)
		})
		samples.report(b, "images")
		b.ReportMetric(float64(requests), "image-requests-max")
		b.ReportMetric(float64(duplicates), "duplicates-max")
	})
	b.Run("LargeWindow", func(b *testing.B) {
		worst := 0
		perfVisits(b, 1440, 1024, 0, func(p *perfClient) {
			_, missing := p.homeImages(12, time.Now())
			worst = max(worst, missing)
		})
		b.ReportMetric(float64(worst), "missing-max")
	})
	b.Run("Back", func(b *testing.B) {
		var feedback, back perfSamples
		var nav, repeated, details int
		perfVisits(b, 1120, 760, 0, func(p *perfClient) {
			if _, missing := p.homeImages(9, time.Now()); missing != 0 {
				b.Fatal("incomplete initial feed")
			}
			nav = max(nav, p.routes.counts().nav)
			const card = "原创推荐视频 01 · 测试 UP 主 · 00:30"
			playing := func() bool { return p.mounted != nil && p.mounted.session.State().Playback.State == playback.Playing }
			start := p.click(card)
			p.wait("open feedback", func() bool { return p.ui.HasText("正在准备视频…") || p.ui.HasText("原创测试视频1") })
			feedback = append(feedback, time.Since(start))
			p.wait("playback", playing)
			p.visible("测试作者的头像")
			before := p.routes.counts().images
			start = p.click("返回")
			p.visible("原创推荐视频 01")
			elapsed, missing := p.homeImages(9, start)
			if missing != 0 {
				b.Fatalf("missing %d images after Back", missing)
			}
			back = append(back, elapsed)
			repeated = max(repeated, p.routes.counts().images-before)
			p.click(card)
			p.wait("replay", playing)
			counts := p.routes.counts()
			if counts.resolves != 2 {
				b.Fatalf("expected one media read per open, got %d", counts.resolves)
			}
			details = max(details, counts.details)
		})
		feedback.report(b, "feedback")
		back.report(b, "back")
		b.ReportMetric(float64(nav), "startup-nav-max")
		b.ReportMetric(float64(repeated), "back-requests-max")
		b.ReportMetric(float64(details), "detail-reads-max")
	})
}

func BenchmarkPerfLibrary(b *testing.B) {
	var favorites, later perfSamples
	var favoriteReads, laterReads, rechecks, routeReads, wrongRoutes int
	perfVisits(b, 1120, 760, 0, func(p *perfClient) {
		menu := func(button, label string) int {
			before := p.routes.counts().api
			p.click(button + " · 原创推荐视频 01")
			p.visible(label)
			p.ui.Key(0, gui.KeyEscape)
			p.ui.Frame()
			return p.routes.counts().api - before
		}
		favoriteReads = max(favoriteReads, menu("收藏", "周末片单"))
		laterReads = max(laterReads, menu("稍后再看", "已在稍后再看"))
		rechecks = max(rechecks, menu("稍后再看", "已在稍后再看"))
		p.click("我的收藏")
		p.visible("默认收藏夹")
		p.click("切换收藏夹")
		p.click("周末片单")
		p.visible("原创测试视频 05")
		p.wait("weekend folder", func() bool { return p.ui.HasText("周末片单") && !p.ui.HasText("原创测试视频 01") })
		p.click("稍后再看")
		p.visible("原创测试视频 01")
		list, ok := p.ui.Find("稍后再看列表")
		if !ok {
			b.Fatal("watch later list missing")
		}
		p.ui.Scroll(list.Center(), 0, 3000)
		p.visible("原创测试视频 21")

		before := p.routes.counts().api
		start := p.click("我的收藏")
		p.visible("原创测试视频 05")
		favorites = append(favorites, time.Since(start))
		if !p.ui.HasText("周末片单") || p.ui.HasText("原创测试视频 01") {
			wrongRoutes++
		}
		start = p.click("稍后再看")
		p.wait("watch later", func() bool { return p.ui.HasText("原创测试视频 21") || p.ui.HasText("原创测试视频 01") })
		later = append(later, time.Since(start))
		if !p.ui.HasText("原创测试视频 21") {
			wrongRoutes++
		}
		routeReads = max(routeReads, p.routes.counts().api-before)
	})
	favorites.report(b, "favorites")
	later.report(b, "later")
	b.ReportMetric(float64(favoriteReads), "favorite-menu-reads-max")
	b.ReportMetric(float64(laterReads), "later-menu-reads-max")
	b.ReportMetric(float64(rechecks), "later-reopen-reads-max")
	b.ReportMetric(float64(routeReads), "switch-reads-max")
	b.ReportMetric(float64(wrongRoutes), "wrong-routes-total")
}
