//go:build e2e

package main

import (
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/desktop/pages/browse"
	"my-bilibili/internal/playback"
)

func playOffline(t *testing.T, c *clientCore, id string) *coreEngine {
	t.Helper()
	if err := c.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: id, Page: 1}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		v := c.group.video
		return v != nil && !v.retiring && v.session.State().Playback.State == playback.Playing
	})
	return c.group.video.session.Engine().(*coreEngine)
}

func assertCloudVisit(t *testing.T, api *catalogapi.Client, id catalog.VideoID, part catalog.PartID, seconds int, completed bool) {
	t.Helper()
	page, err := api.Library(t.Context(), catalog.LibraryRequest{Section: catalog.CloudHistory})
	if err != nil || len(page.Videos) == 0 {
		t.Fatal("cloud history unavailable", err)
	}
	got := page.Videos[0]
	if got.ID != id || got.Part != part || got.Position != time.Duration(seconds)*time.Second || got.Completed != completed {
		t.Fatalf("unexpected cloud visit: %+v", got)
	}
}

func TestFakeBiliCloudHistoryPlayback(t *testing.T) {
	s := offlineServer(t)
	a := offlineClient(t, s)
	c, g := a.core, a.core.group
	e := playOffline(t, c, offlineVideo)
	v := g.video
	updated := func() {
		t.Helper()
		waitCore(t, c, func() bool { return g.cloud != nil && g.cloud.changed.Swap(false) })
	}
	e.state.Position = 4200 * time.Millisecond
	if err := v.session.Pause(); err != nil {
		t.Fatal(err)
	}
	updated()
	assertCloudVisit(t, g.catalog, offlineVideo, "101", 4, false)
	if err := v.session.Play(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool { return v.session.State().Playback.State == playback.Playing })
	e.holdSeek = true
	if err := v.session.Seek(6100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	e.state.Position = 5900 * time.Millisecond
	waitCore(t, c, func() bool { return v.session.State().Playback.Position == 5900*time.Millisecond })
	if !v.session.State().Seeking {
		t.Fatal("pending seek accepted a nearby position before acknowledgment")
	}
	assertCloudVisit(t, g.catalog, offlineVideo, "101", 4, false)
	e.state.Position, e.state.SeekID = 6100*time.Millisecond, e.lastSeekID
	updated()
	assertCloudVisit(t, g.catalog, offlineVideo, "101", 6, false)
	e.state.Position = 12 * time.Second
	waitCore(t, c, func() bool { return v.session.State().Playback.Position == 12*time.Second })
	if err := v.session.SelectPart("102"); err != nil {
		t.Fatal(err)
	}
	updated()
	assertCloudVisit(t, g.catalog, offlineVideo, "101", 12, false)
	waitCore(t, c, func() bool {
		return v.session.State().PlaybackPart == "102" && v.session.State().Playback.State == playback.Playing
	})
	e = v.session.Engine().(*coreEngine)
	e.state.State, e.state.Position = playback.Ended, 29*time.Second
	updated()
	assertCloudVisit(t, g.catalog, offlineVideo, "102", 0, true)

	e = playOffline(t, c, "BV0000000002")
	e.state.Position = 7 * time.Second
	waitCore(t, c, func() bool { return g.video.session.State().Playback.Position == 7*time.Second })
	e = playOffline(t, c, "BV0000000003")
	updated()
	assertCloudVisit(t, g.catalog, "BV0000000002", "201", 7, false)
	e.state.Position = 8 * time.Second
	waitCore(t, c, func() bool { return g.video.session.State().Playback.Position == 8*time.Second })
	if !c.leave(g.video.navigation) {
		t.Fatal("could not leave player")
	}
	updated()
	assertCloudVisit(t, g.catalog, "BV0000000003", "301", 8, false)

	e = playOffline(t, c, "BV0000000004")
	e.state.Position = 13 * time.Second
	waitCore(t, c, func() bool { return g.video.session.State().Playback.Position == 13*time.Second })
	material, err := c.config.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	c.RequestClose()
	waitCore(t, c, func() bool { return c.closed })
	if c.PendingOwners() != 0 || !channelDone(g.cloud.done) {
		t.Fatal("worker still running after shutdown")
	}
	service := transport.New(s)
	defer service.Close()
	if err := service.Activate(1, material); err != nil {
		t.Fatal(err)
	}
	bound, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	api := catalogapi.New(bound, s)
	defer api.Close()
	assertCloudVisit(t, api, "BV0000000004", "401", 13, false)
}

func TestFakeBiliCloudResumeWaitsForPendingReport(t *testing.T) {
	checkCloudResumeAfterReport(t, false)
}

func pictureHistoryAfterReport(t *testing.T) (*clientApplication, *gui.Tester, *coreEngine) {
	t.Helper()
	server := offlineServer(t)
	a := offlineClient(t, server)
	a.newPictureWindow = func(*pictureVisit) pictureWindow { return &testPictureWindow{} }
	c, g := a.core, a.core.group
	ui := gui.NewTester(a.testView, 1120, 760)
	t.Cleanup(ui.Close)
	engine := playOffline(t, c, offlineVideo)
	a.syncViews()
	ui.Frame()
	a.beginPicture(g.video, time.Now())
	a.advancePicture(time.Now())
	if a.picture == nil || a.picture.window == nil {
		t.Fatal("missing floating window")
	}
	a.shell.ShowHistory()
	waitCore(t, c, func() bool {
		a.syncLibrary(g)
		return g.library.page != nil
	})
	state := browse.State{Section: catalog.CloudHistory, Page: g.library.page}
	if err := a.libraryAction(state, browse.Action{LoadMore: true}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		a.syncLibrary(g)
		return g.library.appended
	})
	l := &g.library
	rows, generation := len(l.page.Videos), l.generation
	started, release := make(chan struct{}, 1), make(chan struct{})
	server.SetFault(fakebili.HistoryReport, fakebili.Fault{Started: started, Block: release})
	engine.state.Position = 13 * time.Second
	if err := g.video.session.Pause(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool { return channelDone(started) })
	a.syncLibrary(g)
	ui.Frame()
	close(release)
	if _, ok := ui.Find("B 站历史列表"); !ok {
		t.Fatal("pending heartbeat replaced the visible history list with a skeleton")
	}
	waitCore(t, c, func() bool { return !g.cloud.writing.Load() })
	a.syncLibrary(g)
	if l.page == nil || len(l.page.Videos) != rows || l.generation != generation || l.pending != nil || l.page.Next.Section != 0 {
		t.Fatal("report discarded accumulated rows, moved the scroll generation or retained an old cursor")
	}
	ui.Frame()
	return a, ui, engine
}

func TestPictureCloseKeepsHistoryViewportUntilReentry(t *testing.T) {
	a, ui, _ := pictureHistoryAfterReport(t)
	g := a.core.group
	l := &g.library
	list, ok := ui.Find("B 站历史列表")
	if !ok {
		t.Fatal("history list missing")
	}
	ui.Scroll(list.Center(), 0, 6000)
	ui.Frame()
	page, generation := l.page, l.generation
	label := "更多 · " + page.Videos[len(page.Videos)-2].Title
	before, ok := ui.Find(label)
	if !ok || !list.Contains(before.Center()) {
		t.Fatal("appended history row is not in view", label, before)
	}
	a.picture.view.ClosePicture()
	a.syncViews()
	ui.Frame()
	if a.picture != nil || a.shell.LibrarySection() != catalog.CloudHistory || l.page != page || l.generation != generation || l.pending != nil {
		t.Fatal("closing the panel reloaded the current history page")
	}
	if after, ok := ui.Find(label); !ok || after != before {
		t.Fatal("closing the panel moved the visible row", before, after)
	}
	a.shell.ShowCatalog()
	a.shell.ShowHistory()
	waitCore(t, a.core, func() bool {
		a.syncViews()
		return l.pending == nil && l.page != nil && l.page != page
	})
	if l.appended || l.page.Videos[0].Position != 13*time.Second {
		t.Fatal("re-entering history did not load the updated first page")
	}
}

func TestPictureHistoryPreservesVisiblePagesUntilRefresh(t *testing.T) {
	a, _, engine := pictureHistoryAfterReport(t)
	c, g := a.core, a.core.group
	l := &g.library
	state := browse.State{Section: catalog.CloudHistory, Page: l.page}
	if err := a.libraryAction(state, browse.Action{Refresh: true}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		a.syncLibrary(g)
		return l.pending == nil && l.page != nil && l.page != state.Page
	})
	if l.page.Videos[0].ID != offlineVideo || l.page.Videos[0].Position != 13*time.Second {
		t.Fatal("explicit refresh did not read the confirmed server position")
	}
	state.Page = l.page
	if err := a.libraryAction(state, browse.Action{Video: offlineVideo}); err != nil || a.picture != nil || g.video.session.Engine() != engine {
		t.Fatal("selecting the floating video from history restarted playback", err)
	}
}

func TestFakeBiliHistoryPauseSettlesBeforeControllerPoll(t *testing.T) {
	checkCloudResumeAfterReport(t, true)
}

func checkCloudResumeAfterReport(t *testing.T, suspend bool) {
	t.Helper()
	server := offlineServer(t)
	a := offlineClient(t, server)
	c, g := a.core, a.core.group
	a.shell.ShowHistory()
	waitCore(t, c, func() bool {
		a.syncLibrary(g)
		return g.library.page != nil
	})
	stale := browse.State{Section: catalog.CloudHistory, Page: g.library.page}
	started, release := make(chan struct{}, 1), make(chan struct{})
	server.SetFault(fakebili.HistoryReport, fakebili.Fault{Started: started, Block: release})
	e := playOffline(t, c, offlineVideo)
	a.syncViews()
	v := g.video
	e.state.Position = 19 * time.Second
	if suspend {
		// The engine answers Pause immediately; no controller tick has run yet.
		c.config.pauseSettled = func(engine playback.Engine) bool {
			return engine == e && e.Snapshot().State == playback.Paused
		}
		a.suspend(v.navigation, desktop.HistoryPane, time.Now())
		if !c.config.pauseSettled(e) || v.session.State().Playback.State != playback.Playing {
			t.Fatal("expected native pause confirmation ahead of the controller poll")
		}
		if err := a.libraryAction(stale, browse.Action{Video: offlineVideo}); err != catalog.Canceled {
			t.Fatalf("opened cached history before sampling the pause: %v", err)
		}
		waitCore(t, c, func() bool {
			a.syncViews()
			a.advanceSuspension(time.Now())
			return a.shell.LibrarySection() == catalog.CloudHistory
		})
		if v.session.State().Playback.State != playback.Paused || !g.cloud.writing.Load() {
			t.Fatal("history opened before the paused position was queued")
		}
	} else {
		waitCore(t, c, func() bool { return v.session.State().Playback.Position == 19*time.Second })
		a.leave(v.navigation)
	}
	waitCore(t, c, func() bool { return channelDone(started) })
	if err := a.libraryAction(stale, browse.Action{Video: offlineVideo}); err != catalog.Canceled {
		t.Fatalf("opened stale row while a report was pending: %v", err)
	}
	close(release)
	waitCore(t, c, func() bool {
		a.syncLibrary(g)
		return g.library.page != nil && g.library.page != stale.Page
	})
	fresh := browse.State{Section: catalog.CloudHistory, Page: g.library.page}
	if err := a.libraryAction(fresh, browse.Action{Video: offlineVideo}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		return g.video != nil && !g.video.retiring && g.video.session.State().Playback.State == playback.Playing
	})
	if s := g.video.session.State(); s.PlaybackPart != "101" || s.Playback.Position != 19*time.Second {
		t.Fatalf("resumed %s at %s instead of the newly reported progress", s.PlaybackPart, s.Playback.Position)
	}
}

func TestFakeBiliGuestDoesNotReportOrResume(t *testing.T) {
	a := offlineClient(t, offlineServer(t))
	c := a.core
	if err := (clientAccountController{c}).Logout(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		return c.account.Snapshot().Phase == account.SignedOut && c.group != nil && !c.group.retiring && !c.group.scope.State().Authenticated
	})
	entry := catalog.Entry{Kind: catalog.BVEntry, ID: offlineVideo}
	for i := range 2 {
		if err := c.OpenEntry(entry); err != nil {
			t.Fatal(err)
		}
		v := c.pending
		waitCore(t, c, func() bool { return v.session.State().Playback.State == playback.Playing })
		e := v.session.Engine().(*coreEngine)
		if len(e.seeks) != 0 || v.session.State().Playback.Position != 0 || v.session.State().PlaybackPart != "101" {
			t.Fatalf("guest open %d resumed a previous visit", i)
		}
		if i == 0 {
			if err := v.session.SelectPart("102"); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool {
				s := v.session.State()
				return s.PlaybackPart == "102" && s.Playback.State == playback.Playing
			})
			e = v.session.Engine().(*coreEngine)
		}
		e.state.Position, e.state.State = 8*time.Second, playback.Paused
		waitCore(t, c, func() bool { return v.session.State().Playback.State == playback.Paused })
		if !c.leave(v.navigation) || c.group.cloud != nil {
			t.Fatal("guest playback started history reporting")
		}
	}
	signInOffline(t, c)
	assertCloudVisit(t, c.group.catalog, offlineVideo, "102", 11, false)
}

func TestFakeBiliCloudHistoryCancellation(t *testing.T) {
	for _, action := range []string{"logout", "close"} {
		t.Run(action, func(t *testing.T) {
			s := offlineServer(t)
			c := offlineClient(t, s).core
			g := c.group
			started, canceled := make(chan struct{}, 2), make(chan struct{}, 1)
			s.SetFault(fakebili.HistoryReport, fakebili.Fault{Started: started, Canceled: canceled, Block: make(chan struct{})})
			e := playOffline(t, c, offlineVideo)
			e.state.State, e.state.Position = playback.Paused, 8*time.Second
			waitCore(t, c, func() bool { return channelDone(started) })
			e.state.Position = 10 * time.Second
			waitCore(t, c, func() bool { return g.video.session.State().Playback.Position == 10*time.Second })
			if action == "close" {
				start := time.Now()
				c.RequestClose()
				if time.Since(start) >= historyDrainLimit {
					t.Fatal("shutdown blocked the UI")
				}
				waitCore(t, c, func() bool { return c.closed })
			} else {
				if err := (clientAccountController{c}).Logout(); err != nil {
					t.Fatal(err)
				}
				waitCore(t, c, func() bool {
					state := c.account.Snapshot()
					return !state.Busy && state.Phase == account.SignedOut && c.group != nil && c.group != g
				})
				signInOffline(t, c)
				assertCloudVisit(t, c.group.catalog, offlineVideo, "102", 11, false)
			}
			if !channelDone(g.cloud.done) {
				t.Fatal("reporting worker outlived its scope")
			}
			waitCore(t, c, func() bool { return channelDone(canceled) })
			if len(started) != 0 {
				t.Fatal("queued write survived cancellation")
			}
		})
	}
}

func TestFakeBiliCloudHistoryFailureRetriesOnlyOnNewEvent(t *testing.T) {
	s := offlineServer(t)
	a := offlineClient(t, s)
	c, g := a.core, a.core.group
	first, err := g.catalog.Library(t.Context(), catalog.LibraryRequest{Section: catalog.CloudHistory})
	if err != nil {
		t.Fatal(err)
	}
	last, err := g.catalog.Library(t.Context(), first.Next)
	if err != nil {
		t.Fatal(err)
	}
	g.library.section = catalog.CloudHistory
	g.library.accept(&libraryRead{page: first})
	g.library.accept(&libraryRead{page: last, request: first.Next, mode: libraryAppend})
	if len(g.library.page.Videos) <= len(first.Videos) {
		t.Fatal("history fixture did not append")
	}
	started := make(chan struct{}, 4)
	s.SetFault(fakebili.HistoryReport, fakebili.Fault{Status: 503, Started: started})
	e := playOffline(t, c, "BV0000000022")
	e.state.Position, e.state.State = 8*time.Second, playback.Paused
	waitCore(t, c, func() bool { return channelDone(started) })
	waitCore(t, c, func() bool {
		g.cloud.mu.Lock()
		defer g.cloud.mu.Unlock()
		return g.cloud.queued.aid == 0
	})
	s.SetFault(fakebili.HistoryReport, fakebili.Fault{Started: started})
	for range 10 {
		c.Tick()
	}
	if len(started) != 0 || c.navigationError != catalog.None || g.video.session.State().Playback.State != playback.Paused {
		t.Fatal("failed report retried without an event or interrupted playback")
	}
	if !c.leave(g.video.navigation) {
		t.Fatal("could not leave player")
	}
	waitCore(t, c, func() bool { return g.cloud.changed.Load() })
	assertCloudVisit(t, g.catalog, "BV0000000022", "2201", 8, false)
	a.syncLibrary(g)
	if g.library.page != nil || g.library.firstRequest().Max != 0 {
		t.Fatal("retained a stale cursor after reordering the cloud page")
	}
}
