package main

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

func shellForCore(h *coreHarness) *clientApplication {
	a := &clientApplication{core: h.core, interval: time.Second / 2}
	a.wireShell()
	a.syncViews()
	return a
}

func (a *clientApplication) testView() {
	a.render()
	gui.OnFrame(func(gui.Frame) bool {
		a.refresh()
		return true
	})
}

func TestWatchRetryAndBackDrainRelatedReadDuringPlayback(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	var release sync.Once
	h := newCoreHarnessWithTransport(t, false, metricsRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/x/web-interface/archive/related" {
			t.Error("unexpected panel request")
		}
		if calls.Add(1) == 2 {
			<-gate
		}
		return nil, catalog.Network
	}))
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 1280, 800)
	t.Cleanup(ui.Close)
	openCore(t, h, "BV0000000001")
	waitCore(t, h.core, func() bool {
		a.syncViews()
		ui.Frame()
		return ui.HasText("重新加载")
	})
	owner := a.mounted
	initial := owner.player.Panel.Result
	if err := ui.Click("重新加载"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool {
		a.syncViews()
		return calls.Load() >= 2
	})
	if initial.Error != catalog.Network || owner.player.Panel.Result != nil || calls.Load() != 2 {
		t.Fatal("retry mutated the previous result or duplicated the request")
	}
	if err := ui.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if owner.ctx.Err() == nil || videoDone(owner) {
		t.Fatal("back must cancel and wait for the in-flight panel request")
	}
	openCore(t, h, "BV0000000002")
	if videoDone(owner) || h.core.group.video == owner || len(h.core.group.retiredReads) == 0 {
		t.Fatal("retired panel blocked a new video or lost ownership")
	}
	release.Do(func() { close(gate) })
	waitCore(t, h.core, func() bool { return len(h.core.group.retiredReads) == 0 })
	a.syncViews()
	if a.mounted == owner || owner.player.Panel.Result != nil {
		t.Fatal("retired result reached the UI")
	}

}

func TestClientBackWhileDetailHeldAndStaleRetryCannotStealNewVisit(t *testing.T) {
	h := newCoreHarness(t, false)
	gate := make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	first := &coreSource{id: "BV0000000001", detailGate: gate}
	h.sources[string(first.id)] = first
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 800, 600)
	if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: string(first.id)}); err != nil {
		t.Fatal(err)
	}
	idA := h.core.lastRequest.id
	ui.Frame()
	if !ui.HasText("正在准备视频…") || a.mounted != nil {
		t.Fatal("accepted open did not select unmounted loading view synchronously")
	}
	waitCore(t, h.core, func() bool { return first.detailCalls.Load() == 1 })
	ownerA := h.core.group.video
	if err := ui.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if h.core.accepts(idA) || !ownerA.retiring || videoDone(ownerA) || !ui.HasText("搜索视频") {
		t.Fatal("Back lost or resurrected the still-draining owner")
	}
	if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000002"}); err != nil {
		t.Fatal(err)
	}
	idB := h.core.lastRequest.id
	a.syncViews()
	if a.mounted != nil || h.core.group.video != ownerA || h.core.pending.navigation != idB {
		t.Fatal("B mounted before A joined")
	}
	h.core.pending.deadline = time.Now().Add(-time.Second)
	release.Do(func() { close(gate) })
	waitCore(t, h.core, func() bool { return h.core.openError == catalog.Timeout })
	a.syncViews()
	ui.Frame()
	if h.core.retryOpen(idA) != catalog.Invalid || h.core.leave(idA) || h.core.lastRequest.id != idB || !ui.HasText("重试打开视频") {
		t.Fatal("stale A action modified B's failed visit")
	}
	if err := ui.Click("重试打开视频"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool {
		a.syncViews()
		return a.mounted != nil && a.mounted.session.State().PlaybackPart != ""
	})
	ui.Frame()
	if !a.shell.PlayerVisible() || h.core.lastRequest.id.Sequence <= idB.Sequence ||
		a.mounted.session.State().Video.ID != "BV0000000002" || len(h.opener.engines) != 1 {
		t.Fatal("retry mounted the wrong owner")
	}
}

func TestClientUnavailableInitialPageKeepsPartPickerInSameVisit(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	entry, err := catalog.ParseEntry("https://www.bilibili.com/video/BV0000000001?p=3")
	if err != nil {
		t.Fatal(err)
	}
	if err = h.core.OpenEntry(entry); err != nil {
		t.Fatal(err)
	}
	id := h.core.lastRequest.id
	waitCore(t, h.core, func() bool {
		a.syncViews()
		return h.core.group.video != nil && h.core.group.video.session.State().SelectionError == catalog.Unavailable
	})
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	if !a.shell.PlayerVisible() || !ui.HasText("分集") || len(h.opener.engines) != 0 {
		t.Fatal("unavailable initial page hid the part picker or started media")
	}
	if err = ui.Click("分集"); err != nil {
		t.Fatal(err)
	}
	if err = ui.Click("P2 · Second"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool {
		a.syncViews()
		return a.mounted != nil && a.mounted.session.State().PlaybackPart == "102"
	})
	if !h.core.accepts(id) || !a.shell.PlayerVisible() || len(h.opener.engines) != 1 {
		t.Fatal("part recovery replaced the accepted navigation")
	}
}

func TestTemporaryPaneCancelsContinueBeforeResolveOrResumeSettles(t *testing.T) {
	for _, step := range []string{"detail", "resolve", "resume"} {
		t.Run(step, func(t *testing.T) {
			h := newCoreHarness(t, false)
			gate := make(chan struct{})
			t.Cleanup(func() { close(gate) })
			source := &coreSource{id: "BV0000000001"}
			switch step {
			case "detail":
				source.detailGate = gate
			case "resolve":
				source.resolveGate = gate
			default:
				h.opener.holdNext = true
			}
			h.sources[string(source.id)] = source
			startCore(t, h)
			a := shellForCore(h)
			if err := h.core.Continue(history.Record{Ref: catalog.PartRef{Video: source.id, Part: "101"}, Position: 5 * time.Second}); err != nil {
				t.Fatal(err)
			}
			waitCore(t, h.core, func() bool {
				a.syncViews()
				if a.mounted == nil {
					return false
				}
				s := a.mounted.session.State()
				return step == "detail" && s.DetailPhase == app.DetailLoading && source.detailCalls.Load() != 0 ||
					step == "resolve" && s.DetailPhase == app.DetailReady && s.ResolvingPart != "" && source.resolveCalls.Load() != 0 ||
					step == "resume" && s.Resuming
			})
			id, owner := h.core.lastRequest.id, h.core.group.video
			a.suspend(id, desktop.HistoryPane, time.Now())
			if h.core.accepts(id) || !owner.retiring || a.suspension != nil || a.mounted != nil {
				t.Fatal("a latent Continue suspended instead of leaving")
			}
			if step == "resume" && (!h.opener.engines[0].closed || h.opener.engines[0].state.State == playback.Playing) {
				t.Fatal("cancelled resume retained a native engine")
			}
		})
	}
}

func TestTemporaryPaneWaitsForCurrentPauseAndRejectsLateWitness(t *testing.T) {
	h := newCoreHarness(t, true)
	startCore(t, h)
	a := shellForCore(h)
	openCore(t, h, "BV0000000001")
	a.syncViews()
	id := h.core.lastRequest.id
	visible := gui.NewTester(a.testView, 800, 600)
	witness := false
	h.core.config.pauseSettled = func(engine playback.Engine) bool {
		return engine == h.opener.engines[0] && witness
	}
	now := time.Now()
	a.suspend(id, desktop.AccountPane, now)
	visible.Frame()
	if a.suspension == nil || !a.shell.PlayerVisible() {
		t.Fatal("cached Ready snapshot hid the player")
	}
	a.advanceSuspension(now.Add(suspendTimeout))
	witness = true
	a.advanceSuspension(now.Add(suspendTimeout + time.Millisecond))
	visible.Frame()
	if !a.shell.PlayerVisible() || !visible.HasText("暂停尚未确认，播放器保持可见。") {
		t.Fatal("late witness committed an expired attempt")
	}
	witness = false
	a.suspend(id, desktop.AccountPane, now)
	h.core.account.SessionExpired(h.core.account.Snapshot().SessionEpoch)
	h.core.Tick()
	a.syncViews()
	witness = true
	a.advanceSuspension(now)
	visible.Frame()
	if a.suspension != nil || a.shell.PlayerVisible() || h.core.accepts(id) || !h.opener.engines[0].closed {
		t.Fatal("revocation retained a player or a pause attempt")
	}
}

func TestTemporaryPaneStaysVisibleUntilQueuedPlayAndPauseBothSettle(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	openCore(t, h, "BV0000000001")
	a.syncViews()
	visible := gui.NewTester(a.testView, 800, 600)
	owner, engine := h.core.group.video, h.opener.engines[0]
	engine.state.State, engine.holdTransport = playback.Paused, true
	h.core.Tick()
	h.core.config.pauseSettled = func(actual playback.Engine) bool {
		return actual == engine && engine.state.State == playback.Paused && len(engine.transport) == 0
	}
	if err := owner.session.Play(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	a.suspend(owner.navigation, desktop.HistoryPane, now)
	visible.Frame()
	if !a.shell.PlayerVisible() || len(engine.transport) != 2 || engine.transport[0].Kind != playback.Play ||
		engine.transport[1].Kind != playback.Pause || owner.session.State().DesiredPlaying {
		t.Fatal("parked Pause or cached snapshot committed early")
	}
	engine.transport, engine.state.State = engine.transport[1:], playback.Playing
	h.core.Tick()
	a.advanceSuspension(now)
	visible.Frame()
	if !a.shell.PlayerVisible() || a.suspension == nil {
		t.Fatal("releasing just Play released the pane")
	}
	engine.transport, engine.state.State = nil, playback.Paused
	h.core.Tick()
	a.advanceSuspension(now)
	visible.Frame()
	if a.shell.PlayerVisible() || a.suspension != nil || h.core.group.video != owner || engine.closed || !h.core.accepts(owner.navigation) {
		t.Fatal("same visit was not suspended after current pause settlement")
	}
}

func TestClientCloseBeforeFirstPaintDisposesAcceptedEngine(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	openCore(t, h, "BV0000000001")
	a.syncViews()
	if a.shell.PlayerVisible() {
		t.Fatal("expected an accepted engine with no paint")
	}
	a.requestClose(false)
	waitCore(t, h.core, func() bool { return h.core.closed })
	if len(h.opener.engines) != 1 || !h.opener.engines[0].closed || h.core.PendingOwners() != 0 || a.shell.PlayerVisible() {
		t.Fatal("pre-paint close leaked a native owner or mount")
	}
}

func TestBrowseResumesMostRecentPartUnlessExplicit(t *testing.T) {
	for _, tc := range []struct {
		name      string
		page      int
		saved     catalog.PartID
		completed bool
		want      time.Duration
	}{
		{"continue", 0, "102", false, 19 * time.Second}, {"explicit page", 1, "102", false, 0}, {"finished", 0, "102", true, 0}, {"removed", 0, "103", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newCoreHarness(t, false)
			const id = "BV0000000001"
			h.historyStore.records = []history.Record{{Ref: catalog.PartRef{Video: id, Part: tc.saved}, Title: "Video", PartTitle: "Second", Position: 19 * time.Second, Duration: 30 * time.Second, UpdatedAt: time.Now().UTC(), Completed: tc.completed}}
			startCore(t, h)
			if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: id, Page: tc.page}); err != nil {
				t.Fatal(err)
			}
			v := h.core.pending
			waitCore(t, h.core, func() bool { return v.session.State().Playback.State == playback.Playing })
			s := v.session.State()
			if s.Playback.Position != tc.want || (s.PlaybackPart == "102") != (tc.want > 0) {
				t.Fatalf("opened part %s at %v", s.PlaybackPart, s.Playback.Position)
			}
			h.core.leave(v.navigation)
			if tc.want > 0 && h.core.history.State().Records[0].Position != tc.want {
				t.Fatal("quick exit lost progress")
			}
		})
	}
}

func TestRelatedBackRetracesVideos(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	entry := func(id string) catalog.Entry { return catalog.Entry{Kind: catalog.BVEntry, ID: id} }
	const first, second, third = "BV0000000001", "BV0000000002", "BV0000000003"
	if err := h.core.Open(entry(first), app.Options{InitialPart: "102", StartAt: 19 * time.Second}); err != nil {
		t.Fatal(err)
	}
	ready := func(id string) {
		t.Helper()
		waitCore(t, h.core, func() bool {
			a.syncViews()
			ui.Frame()
			if a.mounted == nil {
				return false
			}
			s := a.mounted.session.State()
			return string(s.Video.ID) == id && s.PlaybackPart != "" && !s.Resuming && s.Playback.Duration > 0
		})
	}
	ready(first)
	showRelated := func(id string) gui.Rect {
		t.Helper()
		items := make([]catalog.Summary, 12)
		for i := range items {
			items[i] = catalog.Summary{ID: catalog.VideoID(fmt.Sprintf("BV%010d", i+10)), Title: fmt.Sprintf("相关 %d", i), Creator: "作者"}
		}
		items[7] = catalog.Summary{ID: catalog.VideoID(id), Title: "目标", Creator: "作者"}
		a.mounted.player.Panel.Result = &playerview.WatchResult{Videos: items}
		ui.Frame()
		card, ok := ui.Find("目标 · 作者")
		if !ok {
			t.Fatal("missing related card")
		}
		return card
	}
	positions := make(map[string]gui.Rect)
	for _, id := range []string{second, third} {
		showRelated(id)
		ui.Scroll(gui.Point{X: 954, Y: 546}, 0, 370+float32(len(positions))*76)
		ui.Frame()
		positions[id], _ = ui.Find("目标 · 作者")
		if err := ui.Click("目标 · 作者"); err != nil {
			t.Fatal(err)
		}
		if !ui.HasText("目标") || !ui.HasText("正在准备视频…") {
			t.Fatal("related navigation did not show the clicked title")
		}
		ready(id)
	}
	for _, id := range []string{second, first, ""} {
		child := h.core.lastRequest.entry.ID
		if err := ui.Click("返回"); err != nil {
			t.Fatal(err)
		}
		if id == "" {
			if h.core.lastRequest != nil || a.shell.PlayerVisible() {
				t.Fatal("did not return to list")
			}
			break
		}
		if req := h.core.lastRequest; req == nil || req.entry.ID != id {
			t.Fatalf("expected back to %s", id)
		}
		if !ui.HasText("Synthetic client video") {
			t.Fatal("previous title missing during return")
		}
		ready(id)
		if card := showRelated(child); card != positions[child] || !ui.Focused("目标 · 作者") {
			t.Fatalf("related return to %s: got %+v want %+v, focused=%v", id, card, positions[child], ui.Focused("目标 · 作者"))
		}
		if s := a.mounted.session.State(); id == first && (s.PlaybackPart != "102" || s.Playback.Position != 19*time.Second || s.DesiredPlaying) {
			t.Fatal("lost part, pause or progress")
		}
	}
}
