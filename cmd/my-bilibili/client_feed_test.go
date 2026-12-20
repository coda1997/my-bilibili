package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/previewbundle"
)

type feedReply struct {
	cards []catalog.Summary
	err   error
}
type feedCall struct {
	ctx   context.Context
	index uint64
}
type heldClientFeed struct {
	calls   chan feedCall
	replies chan feedReply
}

func (s *heldClientFeed) Recommendations(ctx context.Context, index uint64) ([]catalog.Summary, error) {
	s.calls <- feedCall{ctx, index}
	r := <-s.replies
	return r.cards, r.err
}
func feedCards(id string) []catalog.Summary {
	return []catalog.Summary{{ID: catalog.VideoID(id), Title: "合成推荐", Creator: "合成作者", CoverID: "synthetic-cover", Duration: 30 * time.Second}}
}
func configureHeldFeed(h *coreHarness) *heldClientFeed {
	s := &heldClientFeed{calls: make(chan feedCall, 8), replies: make(chan feedReply, 8)}
	h.core.config.newFeed = func(*transport.Scope, *catalogapi.Client) catalog.RecommendationSource { return s }
	return s
}
func receiveFeedCall(t *testing.T, s *heldClientFeed) feedCall {
	t.Helper()
	select {
	case call := <-s.calls:
		return call
	case <-time.After(time.Second):
		t.Fatal("feed admission missing")
		return feedCall{}
	}
}

func TestClientFeedMountWaitsForTickAfterRestore(t *testing.T) {
	h := newCoreHarness(t, false)
	source := configureHeldFeed(h)
	defer close(source.replies)
	// Let restore finish between the initial view sync and the first paint.
	h.accountStore.mu.Lock()
	err := h.core.Start(context.Background())
	a := shellForCore(h)
	h.accountStore.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for h.core.account.Snapshot().Busy && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !h.core.feedEligible() || !a.shell.RecommendationsVisible() {
		t.Fatal("guest restore did not settle on recommendations")
	}
	ui := gui.NewTester(a.render, 800, 600)
	defer ui.Close()
	ui.Frame()
	if h.core.group.feed.State().Phase != catalog.RecommendationInitial {
		t.Fatal("mounting the view started a feed request")
	}
	h.core.Tick()
	if receiveFeedCall(t, source).index != 1 {
		t.Fatal("the first tick did not load the first batch")
	}
}

func TestClientFeedRouteRevisionsReplacementRetryAndReturn(t *testing.T) {
	h := newCoreHarness(t, false)
	s := configureHeldFeed(h)
	startCore(t, h)
	a := &clientApplication{core: h.core, shell: &desktop.Client{}}
	a.wireShell()
	a.syncViews()
	if !a.shell.RecommendationsVisible() {
		t.Fatal("configured empty feed did not land on recommendations")
	}
	first := receiveFeedCall(t, s)
	if first.index != 1 {
		t.Fatal(first.index)
	}
	s.replies <- feedReply{cards: feedCards("BV0000000001")}
	waitCore(t, h.core, func() bool { return h.core.group.feed.State().Phase == catalog.RecommendationReady })
	g := h.core.group
	revision, scope := g.feed.State().LifecycleRevision, g.scope.State().Revision
	if err := h.core.refreshFeed(scope, revision); err != nil {
		t.Fatal(err)
	}
	if err := h.core.refreshFeed(scope, revision); err != nil {
		t.Fatal("duplicate did not coalesce", err)
	}
	if receiveFeedCall(t, s).index != 2 {
		t.Fatal("refresh appended/reused index")
	}
	s.replies <- feedReply{err: catalog.Network}
	waitCore(t, h.core, func() bool { return g.feed.State().Phase == catalog.RecommendationFailed })
	failed := g.feed.State()
	if !slices.Equal(failed.Videos, feedCards("BV0000000001")) || !failed.Retryable {
		t.Fatal("refresh failure lost batch")
	}
	if h.core.retryFeed(scope, revision) != catalog.Invalid {
		t.Fatal("old control accepted")
	}
	if err := h.core.retryFeed(scope, failed.LifecycleRevision); err != nil {
		t.Fatal(err)
	}
	if receiveFeedCall(t, s).index != 2 {
		t.Fatal("retry changed intent")
	}
	s.replies <- feedReply{cards: feedCards("BV0000000002")}
	waitCore(t, h.core, func() bool { return g.feed.State().Phase == catalog.RecommendationReady && !g.feed.State().Refreshing })
	a.syncViews()
	a.shell.ShowCatalog()
	a.shell.ShowRecommendations()
	a.syncViews()
	if g.feed.Metrics().Calls != 3 || g.feed.State().Videos[0].ID != "BV0000000002" {
		t.Fatal("route return reloaded batch")
	}
	if h.core.refreshFeed(scope, failed.LifecycleRevision) != catalog.Invalid {
		t.Fatal("prior route control admitted")
	}
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	data, _ := json.Marshal(a.clientObservation())
	if o, err := previewbundle.ParseClientObservation(data); err != nil || o.FeedCalls != 3 || o.FeedPhase != "ready" || o.FeedCount != 1 {
		t.Fatal("feed observation", o, err)
	}
}

func TestClientFeedHiddenCancellationScopeSwapAndCloseJoin(t *testing.T) {
	for _, transition := range []string{"route", "scope", "close", "account-busy"} {
		t.Run(transition, func(t *testing.T) {
			h := newCoreHarness(t, false)
			s := configureHeldFeed(h)
			// Always release before the harness's ownership cleanup, including failures.
			defer func() { s.replies <- feedReply{cards: feedCards("BV0000000001")} }()
			startCore(t, h)
			for range 3 {
				h.core.Tick()
			}
			if h.core.group.feed.Metrics().Calls != 0 {
				t.Fatal("hidden feed request")
			}
			h.core.recommendationRoute(true)
			call := receiveFeedCall(t, s)
			old := h.core.group
			switch transition {
			case "route":
				h.core.recommendationRoute(false)
				h.core.recommendationRoute(true)
			case "scope":
				if err := h.core.config.service.Activate(88, coreMaterial(t)); err != nil {
					t.Fatal(err)
				}
				h.core.Tick()
			case "close":
				h.core.RequestClose(false)
				h.core.Tick()
			case "account-busy":
				if err := h.core.account.Begin(); err != nil {
					t.Fatal(err)
				}
				h.core.Tick()
			}
			if call.ctx.Err() == nil {
				t.Fatal("transition did not cancel attempt")
			}
			if transition == "close" && (h.core.PendingOwners() == 0 || channelDone(old.feed.Done()) || h.core.closed) {
				t.Fatal("close skipped held feed owner")
			}
			if transition == "scope" && (!old.retiring || h.core.group != old || channelDone(old.feed.Done())) {
				t.Fatal("scope reused before old feed drained")
			}
			if old.feed.Metrics().Calls != 1 {
				t.Fatal("obsolete worker readmitted")
			}
			s.replies <- feedReply{cards: feedCards("BV0000000001")}
			if transition == "route" {
				waitCore(t, h.core, func() bool { return old.feed.Metrics().Calls == 2 })
				if len(old.feed.State().Videos) != 0 {
					t.Fatal("late result overwrote current route")
				}
				s.replies <- feedReply{cards: feedCards("BV0000000002")}
				waitCore(t, h.core, func() bool { return old.feed.State().Phase == catalog.RecommendationReady })
			} else if transition == "scope" {
				waitCore(t, h.core, func() bool { return h.core.group != old })
				if h.core.feedEligible() || h.core.group.feed.Metrics().Calls != 0 {
					t.Fatal("authenticated scope downgraded")
				}
			} else if transition == "close" {
				waitCore(t, h.core, func() bool { return h.core.closed })
			}
		})
	}
}

func TestClientFeedRequiresConfirmedAccountAndMatchingScope(t *testing.T) {
	guest := transport.SessionState{Revision: 1}
	signed := transport.SessionState{Revision: 2, Authenticated: true, AccountEpoch: 7}
	for _, test := range []struct {
		state account.State
		scope transport.SessionState
		want  bool
	}{
		{account.State{Phase: account.SignedOut}, guest, true},
		{account.State{Phase: account.SignedIn, Stored: true, SessionEpoch: 7}, signed, true},
		{account.State{Phase: account.SignedOut}, signed, false},
		{account.State{Phase: account.SignedOut, Stored: true}, guest, false},
		{account.State{Phase: account.SignedOut, Unsaved: true}, guest, false},
		{account.State{Phase: account.SignedOut, Busy: true}, guest, false},
		{account.State{Phase: account.SignedIn}, guest, false},
		{account.State{Phase: account.SignedIn, Stored: true, SessionEpoch: 6}, signed, false},
		{account.State{Phase: account.SignedIn, Stored: true, SessionEpoch: 7, Unsaved: true}, signed, false},
		{account.State{Phase: account.SignedIn, Stored: true, SessionEpoch: 7, Busy: true}, signed, false},
		{account.State{Phase: account.SignedIn, Stored: true, SessionEpoch: 7, CloseRequested: true}, signed, false},
		{account.State{Phase: account.Restoring}, guest, false},
		{account.State{Phase: account.VerifyFailed}, guest, false},
		{account.State{Phase: account.Failed, Error: account.Storage}, guest, false},
		{account.State{Phase: account.Expired}, guest, false},
	} {
		if got := feedAccountMatches(test.state, test.scope); got != test.want {
			t.Errorf("account %+v with scope %+v: eligible = %t", test.state, test.scope, got)
		}
	}
}

func TestClientFeedExpiresBeforeAcceptingQueuedBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newCoreHarness(t, true)
		source := configureHeldFeed(h)
		defer close(source.replies)
		startCore(t, h)
		old := h.core.group
		// Queue a successful result while the credential is still valid.
		time.Sleep(time.Hour - time.Second)
		h.core.recommendationRoute(true)
		receiveFeedCall(t, source)
		source.replies <- feedReply{cards: feedCards("BV0000000001")}
		synctest.Wait()
		time.Sleep(time.Second)
		h.core.Tick()
		if state := old.feed.State(); state.Phase != catalog.RecommendationClosed || len(state.Videos) != 0 || h.core.feedEligible() {
			t.Fatal("expired batch survived the first UI tick after its result was queued")
		}
	})
}

func TestClientFeedSignedInStopsOnLogoutBeforeNextTick(t *testing.T) {
	h := newCoreHarness(t, true)
	source := configureHeldFeed(h)
	defer close(source.replies)
	startCore(t, h)
	a := shellForCore(h)
	if !a.shell.RecommendationsVisible() || !h.core.feedEligible() {
		t.Fatal("restored account could not open recommendations")
	}
	old := h.core.group
	if receiveFeedCall(t, source).index != 1 {
		t.Fatal("first signed-in batch did not start at one")
	}
	source.replies <- feedReply{cards: feedCards("BV0000000001")}
	waitCore(t, h.core, func() bool { return old.feed.State().Phase == catalog.RecommendationReady })
	a.syncViews()
	ui := gui.NewTester(a.render, 800, 600)
	defer ui.Close()
	ui.Frame()
	if !ui.HasText("合成推荐") || !ui.HasText("换一换") || len(a.shell.VisibleCoverIDs()) != 1 {
		t.Fatal("signed-in batch did not show cards, covers and refresh")
	}
	a.shell.ShowAccount()
	ui.Frame()
	// Keep deletion in flight as the user immediately returns to the grid.
	h.accountStore.mu.Lock()
	defer h.accountStore.mu.Unlock()
	if err := (clientAccountController{h.core}).Logout(); err != nil {
		t.Fatal(err)
	}
	a.shell.DismissAccount()
	ui.Frame()
	if h.core.feedEligible() || !ui.HasText(h.core.feedNotice()) || ui.HasText("合成推荐") || ui.HasText("换一换") ||
		len(a.shell.VisibleCoverIDs()) != 0 || len(h.core.coverDemand) != 0 || old.feed.Metrics().Calls != 1 {
		t.Fatal("logout exposed the old account's feed or loaded a guest batch while deleting")
	}
}

type feedWaitingGateway struct{ coreGateway }

func (*feedWaitingGateway) Begin(context.Context) (account.Attempt, error) {
	return feedWaitingAttempt{}, nil
}

type feedWaitingAttempt struct{}

func (feedWaitingAttempt) QR() account.QR { return account.NewQR("SYNTHETIC_FEED_LOGIN") }
func (feedWaitingAttempt) Poll(ctx context.Context) (account.PollResult, error) {
	<-ctx.Done()
	return account.PollResult{}, ctx.Err()
}
func (feedWaitingAttempt) Close() {}

func TestClientFeedReturnBeforeNextTickHidesSignedOutCards(t *testing.T) {
	harness := newCoreHarness(t, false)
	source := configureHeldFeed(harness)
	defer close(source.replies)
	harness.core.account = account.NewWithPublisher(&feedWaitingGateway{}, harness.accountStore, harness.core.config.service)
	startCore(t, harness)
	client := shellForCore(harness)
	receiveFeedCall(t, source)
	source.replies <- feedReply{cards: feedCards("BV0000000001")}
	waitCore(t, harness.core, func() bool { return harness.core.group.feed.State().Phase == catalog.RecommendationReady })
	client.syncViews()
	ui := gui.NewTester(client.render, 800, 600)
	defer ui.Close()
	ui.Frame()
	if !ui.HasText("合成推荐") || !ui.HasText("换一换") || len(client.shell.VisibleCoverIDs()) != 1 {
		t.Fatal("guest feed did not mount")
	}
	client.shell.ShowAccount()
	ui.Frame()
	controller := clientAccountController{harness.core}
	if err := controller.Begin(); err != nil {
		t.Fatal(err)
	}
	client.shell.DismissAccount()
	ui.Frame()
	if !controller.Snapshot().Busy || !client.shell.RecommendationsVisible() || !ui.HasText(harness.core.feedNotice()) {
		t.Fatal("return during login did not show the pending account notice")
	}
	if _, found := ui.Find("视频搜索"); !found || !ui.HasText("「视频搜索」") {
		t.Fatal("pending account notice did not name the available search destination")
	}
	if ui.HasText("合成推荐") || ui.HasText("换一换") || len(client.shell.VisibleCoverIDs()) != 0 {
		t.Fatal("return to recommendations displayed the guest feed before the next tick")
	}
}

func TestClientFeedEligibilityLossClearsOldBatchAndPreservesScopeRestriction(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprint(blocked), func(t *testing.T) {
			h := newCoreHarness(t, false)
			s := configureHeldFeed(h)
			defer func() { s.replies <- feedReply{} }()
			h.core.account = account.NewWithPublisher(&feedWaitingGateway{}, h.accountStore, h.core.config.service)
			startCore(t, h)
			a := shellForCore(h)
			g := h.core.group
			receiveFeedCall(t, s)
			r := feedReply{cards: feedCards("BV0000000001")}
			if blocked {
				r = feedReply{err: catalog.RateLimited}
			}
			s.replies <- r
			waitCore(t, h.core, func() bool {
				return g.feed.State().Phase == catalog.RecommendationReady || g.feed.State().Phase == catalog.RecommendationFailed
			})
			a.syncViews()
			revision := g.feed.State().LifecycleRevision
			controller := clientAccountController{h.core}
			if err := controller.Begin(); err != nil {
				t.Fatal(err)
			}
			a.syncViews()
			if !g.feedReset || len(a.shell.VisibleCoverIDs()) != 0 || g.feed.State().Phase != catalog.RecommendationClosed {
				t.Fatal("eligibility loss retained old feed")
			}
			if err := controller.Cancel(); err != nil {
				t.Fatal(err)
			}
			waitCore(t, h.core, func() bool {
				return h.core.account.Snapshot().Phase == account.SignedOut && !h.core.account.Snapshot().Busy
			})
			if blocked {
				for range 3 {
					h.core.Tick()
				}
				a.syncViews()
				if g.feedBlocked != catalog.RateLimited || len(s.calls) != 0 {
					t.Fatal("scope restriction bypassed by account cancellation")
				}
			} else {
				waitCore(t, h.core, func() bool { return !g.feedReset && g.feed.Metrics().Calls == 1 })
				receiveFeedCall(t, s)
				a.syncViews()
				if len(g.feed.State().Videos) != 0 || g.feedControlBase <= revision || h.core.refreshFeed(g.scope.State().Revision, revision) != catalog.Invalid {
					t.Fatal("old cards or controls reappeared")
				}
				s.replies <- feedReply{cards: feedCards("BV0000000002")}
				waitCore(t, h.core, func() bool { return g.feed.State().Phase == catalog.RecommendationReady })
			}
		})
	}
}

type feedFailStore struct{ account.Store }

func (feedFailStore) Load() (account.Material, error) { return account.Material{}, account.Storage }

type feedFailGateway struct{ account.Gateway }

func (feedFailGateway) Verify(context.Context, account.Material) error { return account.Network }

func TestClientFeedUnresolvedAccountPhasesMakeNoRequests(t *testing.T) {
	for _, phase := range []account.Phase{account.VerifyFailed, account.Expired, account.Failed} {
		t.Run(string(phase), func(t *testing.T) {
			h := newCoreHarness(t, true)
			configureHeldFeed(h)
			var store account.Store = h.accountStore
			var gateway account.Gateway = h.gateway
			if phase == account.VerifyFailed {
				gateway = feedFailGateway{gateway}
			}
			if phase == account.Failed {
				store = feedFailStore{store}
			}
			h.core.account = account.NewWithPublisher(gateway, store, h.core.config.service)
			startCore(t, h)
			if phase == account.Expired {
				h.core.account.SessionExpired(h.core.account.Snapshot().SessionEpoch)
			}
			waitCore(t, h.core, func() bool {
				return h.core.account.Snapshot().Phase == phase && !h.core.account.Snapshot().Busy && h.core.group != nil && !h.core.group.retiring && !h.core.group.scope.State().Closed
			})
			a := shellForCore(h)
			ui := gui.NewTester(a.testView, 800, 600)
			ui.Frame()
			if !a.shell.RecommendationsVisible() || h.core.feedEligible() || h.core.group.feed.Metrics().Calls != 0 || len(a.shell.VisibleCoverIDs()) != 0 || h.core.config.metrics.cover.snapshot().calls != 0 {
				t.Fatal("ineligible account requested feed/cover", phase)
			}
			if _, shown := ui.Find("换一换"); shown {
				t.Fatal("ineligible account exposed actions")
			}
			if phase == account.Failed && !ui.HasText("「视频搜索」") {
				t.Fatal("storage error did not offer video search")
			}
		})
	}
}

type heldFeedCover struct {
	entered chan context.Context
	release chan struct{}
}

func (s heldFeedCover) Cover(ctx context.Context, _ string) (catalog.Cover, error) {
	s.entered <- ctx
	<-s.release
	return catalog.Cover{Width: 1, Height: 1, RGBA: []byte{1, 2, 3, 255}}, nil
}

func TestClientRecommendationCoverScopeSwapWaitsAndDropsLatePixels(t *testing.T) {
	h := newCoreHarness(t, false)
	s := configureHeldFeed(h)
	cover := heldFeedCover{make(chan context.Context, 1), make(chan struct{})}
	defer close(cover.release)
	h.core.config.newCoverSource = func(*transport.Scope, catalog.CoverSource) catalog.CoverSource { return cover }
	startCore(t, h)
	a := shellForCore(h)
	receiveFeedCall(t, s)
	s.replies <- feedReply{cards: feedCards("BV0000000001")}
	waitCore(t, h.core, func() bool { return h.core.group.feed.State().Phase == catalog.RecommendationReady })
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	old := h.core.group
	waitCore(t, h.core, func() bool { return len(cover.entered) > 0 })
	ctx := <-cover.entered
	if err := h.core.config.service.Activate(91, coreMaterial(t)); err != nil {
		t.Fatal(err)
	}
	h.core.Tick()
	a.syncViews()
	ui.Frame()
	if ctx.Err() == nil || !old.coverRetiring || channelDone(old.covers.Done()) || h.core.group != old || len(a.shell.VisibleCoverIDs()) != 0 || old.covers.State().Cached != 0 {
		t.Fatal("scope swap retained pixels or skipped held cover")
	}
	cover.release <- struct{}{}
	waitCore(t, h.core, func() bool { return h.core.group != old })
	a.syncViews()
	ui.Frame()
	if h.core.group.covers.State().Cached != 0 || len(a.shell.VisibleCoverIDs()) != 0 || h.core.group.feed.Metrics().Calls != 0 {
		t.Fatal("late old cover/feed appeared in authenticated scope")
	}
}

type transientVerifyGateway struct {
	account.Gateway
	attempts int
	failures int
}

func (g *transientVerifyGateway) Verify(context.Context, account.Material) error {
	g.attempts++
	if g.attempts <= g.failures {
		return account.Network
	}
	return nil
}

func TestHomeRecoversTransientRestoreAndOffersManualRetry(t *testing.T) {
	for _, failures := range []int{1, 2} {
		t.Run(fmt.Sprint(failures), func(t *testing.T) {
			h := newCoreHarness(t, true)
			source := configureHeldFeed(h)
			defer close(source.replies)
			gateway := &transientVerifyGateway{Gateway: h.gateway, failures: failures}
			c := h.core
			c.account = account.NewWithPublisher(gateway, h.accountStore, c.config.service)
			startCore(t, h)
			a := shellForCore(h)
			ui := gui.NewTester(a.testView, 800, 600)
			defer ui.Close()
			if failures == 2 {
				if !ui.HasText("重新检查登录") || len(source.calls) != 0 || c.feedEligible() {
					t.Fatal("unverified home requested a feed or omitted recovery")
				}
				if err := ui.Click("重新检查登录"); err != nil {
					t.Fatal(err)
				}
			}
			source.replies <- feedReply{cards: feedCards("BV0000000001")}
			waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return ui.HasText("合成推荐") })
			if c.account.Snapshot().Phase != account.SignedIn || gateway.attempts != failures+1 || len(source.calls) != 1 {
				t.Fatal("unexpected recovery state")
			}
		})
	}
}
