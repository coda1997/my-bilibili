package main

import (
	"context"
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	catalogview "my-bilibili/internal/desktop/catalog"
)

type coverTestSource struct{ app.Source }

func (s coverTestSource) Detail(ctx context.Context) (catalog.Video, error) {
	v, err := s.Source.Detail(ctx)
	v.CoverID = "synthetic-detail-cover"
	return v, err
}

type coverTestBrowser struct{}

func (coverTestBrowser) State() catalog.SearchState {
	return catalog.SearchState{Phase: catalog.SearchReady, Page: 1, TotalPages: 1, Results: []catalog.Summary{{ID: "BV0000000002", Title: "Original result", Creator: "Original creator", CoverID: "synthetic-search-cover"}}}
}
func (coverTestBrowser) Search(string) error { return nil }
func (coverTestBrowser) NextPage() error     { return nil }
func (coverTestBrowser) Retry() error        { return nil }

func TestMountedCoverFollowsPresenterReplacement(t *testing.T) {
	harness := newCoreHarness(t, false)
	source := heldFeedCover{entered: make(chan context.Context, 2), release: make(chan struct{})}
	close(source.release)
	harness.core.config.newCoverSource = func(*transport.Scope, catalog.CoverSource) catalog.CoverSource { return source }
	startCore(t, harness)
	group := harness.core.group
	view := scopeCoverView{group}
	ui := gui.NewTester(func() { view.Render(gui.Current(), "cover", 80, 45) }, 80, 45)
	defer ui.Close()
	load := func() {
		t.Helper()
		if err := harness.core.SetCoverDemand([]string{"cover"}); err != nil {
			t.Fatal(err)
		}
		waitCore(t, harness.core, func() bool { return group.covers != nil && group.covers.State().Cached == 1 })
		ui.Frame()
		if !ui.HasText("视频封面") || ui.HasText("暂无封面") {
			t.Fatal("mounted cover did not receive the active presenter's bitmap")
		}
	}
	load()
	first := group.covers
	harness.core.retireCovers()
	ui.Frame()
	if ui.HasText("视频封面") {
		t.Fatal("retired presenter still showing its bitmap")
	}
	if placeholder, ok := ui.AccessNamed("暂无封面"); !ok || placeholder.Bounds.W != 80 || placeholder.Bounds.H != 45 {
		t.Fatal("replacing the presenter collapsed the cover slot", placeholder.Bounds)
	}
	load()
	if group.covers == first || !channelDone(first.Done()) || len(source.entered) != 2 {
		t.Fatal("replacement did not wait for the original cover worker and load fresh pixels")
	}
}

func TestClientTickSkipsCoversAfterLeavingCatalog(t *testing.T) {
	harness := newCoreHarness(t, false)
	source := heldFeedCover{entered: make(chan context.Context, 1), release: make(chan struct{})}
	defer close(source.release)
	harness.core.config.newCoverSource = func(*transport.Scope, catalog.CoverSource) catalog.CoverSource { return source }
	startCore(t, harness)
	group := harness.core.group
	group.view.Close()
	var err error
	group.view, err = catalogview.New(coverTestBrowser{}, harness.core.OpenEntry, scopeCoverView{group})
	if err != nil {
		t.Fatal(err)
	}
	client := shellForCore(harness)
	ui := gui.NewTester(client.render, 800, 600)
	defer ui.Close()
	ui.Frame()
	client.coverDemand()
	if !slices.Equal(harness.core.coverDemand, []string{"synthetic-search-cover"}) {
		t.Fatal("missing visible search cover", harness.core.coverDemand)
	}
	client.shell.ShowHistory()
	ui.Frame()
	client.tick()
	if state := group.covers.State(); state.Active != 0 || state.Pending != 0 || len(harness.core.coverDemand) != 0 {
		t.Fatal("tick handed a hidden search cover to the worker", state)
	}
}

func TestClientCoversFollowActuallyMountedPanesAcrossLayoutChanges(t *testing.T) {
	h := newCoreHarness(t, true)
	original := h.core.config.newSource
	h.core.config.newSource = func(scope *transport.Scope, details *catalogapi.Client, entry catalog.Entry) (app.Source, error) {
		source, err := original(scope, details, entry)
		if err != nil {
			return nil, err
		}
		return coverTestSource{source}, nil
	}
	startCore(t, h)
	openCore(t, h, "BV0000000001")
	g := h.core.group
	g.view.Close()
	var err error
	g.view, err = catalogview.New(coverTestBrowser{}, h.core.OpenEntry, scopeCoverView{g})
	if err != nil {
		t.Fatal(err)
	}
	a := &clientApplication{core: h.core, shell: &desktop.Client{}, interval: 500 * time.Millisecond}
	a.wireShell()
	a.syncViews()
	a.shell.AcceptOpen(g.video.navigation)
	a.syncViews()
	full := false
	g.video.player.Fullscreen = func() bool { return full }
	g.video.player.SetFullscreen = func(value bool) { full = value }
	ui := gui.NewTester(a.testView, 1120, 760)
	ui.Frame()
	if !slices.Equal(h.core.coverDemand, []string{"synthetic-detail-cover"}) {
		t.Fatal("wide player demanded covers outside the primary content", h.core.coverDemand)
	}
	full = true
	ui.Frame()
	if len(h.core.coverDemand) != 0 {
		t.Fatal("fullscreen retained unmounted detail or catalog covers")
	}
	full = false
	ui.Frame()
	ui.Resize(800, 600)
	ui.Frame()
	if !slices.Equal(h.core.coverDemand, []string{"synthetic-detail-cover"}) {
		t.Fatal("compact player retained stale sidebar demand", h.core.coverDemand)
	}
	a.shell.ShowCatalog()
	ui.Frame()
	ui.Frame()
	if !slices.Equal(h.core.coverDemand, []string{"synthetic-search-cover"}) {
		t.Fatal("compact catalog retained hidden detail demand", h.core.coverDemand)
	}
	a.shell.ShowHistory()
	ui.Frame()
	if len(h.core.coverDemand) != 0 {
		t.Fatal("hidden content retained cover requests")
	}
	if h.core.config.metrics.cover.snapshot().calls != 0 {
		t.Fatal("painting initiated cover I/O")
	}
}
