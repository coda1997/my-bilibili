//go:build e2e

package main

import (
	"testing"
	"time"

	"my-bilibili/internal/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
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
	c.RequestClose(false)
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
				c.RequestClose(false)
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

type failingHistoryLoad struct{ coreHistoryStore }

func (*failingHistoryLoad) Load() ([]history.Record, error) { return nil, history.Storage }

func TestFakeBiliCloudHistoryPartSwitchAfterInitialReadFailure(t *testing.T) {
	c := offlineClientWithHistory(t, offlineServer(t), &failingHistoryLoad{}, history.Failed).core
	if err := c.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: offlineVideo}); err != nil {
		t.Fatal(err)
	}
	g := c.group
	waitCore(t, c, func() bool {
		return g.video != nil && g.video.session.State().Playback.State == playback.Playing
	})
	session := g.video.session
	e := session.Engine().(*coreEngine)
	e.state.State, e.state.Position = playback.Paused, 5*time.Second
	waitCore(t, c, func() bool { return session.State().Playback.State == playback.Paused })
	if g.cloud != nil {
		t.Fatal("initial visit did not wait for device progress")
	}
	if err := session.SelectPart("102"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		state := session.State()
		return state.PlaybackPart == "102" && state.Playback.State == playback.Playing
	})
	e = session.Engine().(*coreEngine)
	e.state.State, e.state.Position = playback.Paused, 7*time.Second
	waitCore(t, c, func() bool { return g.cloud != nil && g.cloud.changed.Load() })
	assertCloudVisit(t, g.catalog, offlineVideo, "102", 7, false)
	if c.history.Loaded() || c.history.Status().Phase != history.Failed {
		t.Fatal("report required local history recovery")
	}
}

type failingHistorySave struct{ coreHistoryStore }

func (*failingHistorySave) Save([]history.Record) error { return history.Storage }

func TestFakeBiliCloudHistorySurvivesLocalSaveFailure(t *testing.T) {
	c := offlineClientWithHistory(t, offlineServer(t), &failingHistorySave{}, history.Ready).core
	e := playOffline(t, c, offlineVideo)
	waitCore(t, c, func() bool { return c.history.Status().Phase == history.Failed })
	defer c.RequestClose(true)
	e.state.Position, e.state.State = 8*time.Second, playback.Paused
	waitCore(t, c, func() bool { return c.group.cloud != nil && c.group.cloud.changed.Load() })
	assertCloudVisit(t, c.group.catalog, offlineVideo, "101", 8, false)
}

func TestFakeBiliCloudHistoryProtectsLateDeviceVisit(t *testing.T) {
	s := offlineServer(t)
	local := history.Record{Ref: catalog.PartRef{Video: offlineVideo, Part: "101"}, Title: "Offline 1", PartTitle: "Pink signal",
		Position: 19 * time.Second, Duration: 30 * time.Second, UpdatedAt: time.Now().UTC()}
	c := offlineClient(t, s, local).core
	if err := c.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: offlineVideo, Page: 1}); err != nil {
		t.Fatal(err)
	}
	c.pending.lateHistory = true
	c.pending.cloudWatchedAt = fakebili.CloudViewedAt
	waitCore(t, c, func() bool {
		return c.group.video != nil && c.group.video.session.State().Playback.State == playback.Playing
	})
	v := c.group.video
	e := v.session.Engine().(*coreEngine)
	e.state.State, e.state.Position = playback.Paused, 3*time.Second
	waitCore(t, c, func() bool { return v.session.State().Playback.State == playback.Paused })
	if c.group.cloud != nil || c.history.State().Records[0].Position != local.Position {
		t.Fatal("early playback replaced protected progress")
	}
	e.state.Position = 20 * time.Second
	waitCore(t, c, func() bool { return c.group.cloud != nil && c.group.cloud.changed.Load() })
	assertCloudVisit(t, c.group.catalog, offlineVideo, "101", 20, false)
}
