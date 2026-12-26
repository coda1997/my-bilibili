package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

const offlineVideo = "BV0000000001"

func offlineServer(t *testing.T) *fakebili.Server {
	t.Helper()
	s := fakebili.New(os.DirFS("../../internal/fixture/assets"))
	t.Cleanup(s.Close)
	return s
}

// Keep the real login, scope, catalog, playback and danmaku adapters. Only
// persistence, the native engine and the remote service are test doubles.
func offlineClient(t *testing.T, rt http.RoundTripper, records ...history.Record) *clientApplication {
	t.Helper()
	return offlineClientWithHistory(t, rt, &coreHistoryStore{records: records}, history.Ready)
}

func offlineClientWithHistory(t *testing.T, rt http.RoundTripper, store history.Store, phase history.Phase) *clientApplication {
	t.Helper()
	gateway := accountapi.New(rt)
	h := &coreHarness{accountStore: &coreAccountStore{}, opener: &coreOpener{}}
	c, err := newClientCore(clientConfig{
		gateway: gateway, closeGateway: gateway.Close, store: h.accountStore, historyStore: store,
		service: transport.New(rt), coverTransport: rt, opener: h.opener, policy: playback.HTTPSPolicy{}, reportHistory: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.core = c
	t.Cleanup(func() {
		c.RequestClose(false)
		waitCore(t, c, func() bool { return c.closed })
	})
	startCoreWithHistoryPhase(t, h, phase)
	signInOffline(t, c)
	return shellForCore(h)
}

func signInOffline(t *testing.T, c *clientCore) {
	t.Helper()
	if err := (clientAccountController{c}).Begin(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		state := c.account.Snapshot()
		return !state.Busy && state.Phase == account.SignedIn && c.group != nil && !c.group.retiring &&
			c.group.scope.State().AccountEpoch == state.SessionEpoch && c.group.scope.VerifiedMID() != 0
	})
}

func TestFakeBiliSwitchRetiresPendingAndLateReads(t *testing.T) {
	s := offlineServer(t)
	ready, release := make(chan struct{}), make(chan struct{})
	// Model a response that has left the network and cannot be canceled.
	rt := metricsRoundTripper(func(r *http.Request) (*http.Response, error) {
		resp, err := s.RoundTrip(r)
		if err != nil || r.URL.Path != fakebili.CloudHistory {
			return resp, err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		resp.Body = io.NopCloser(bytes.NewReader(data))
		close(ready)
		<-release
		return resp, nil
	})
	a := offlineClient(t, rt)
	c := a.core
	old := c.group
	mid, epoch := old.scope.VerifiedMID(), old.scope.State().AccountEpoch
	if err := old.scope.SetSaved(t.Context(), catalog.WatchLater, 1, 0, true); err != nil {
		t.Fatal(err)
	}
	first, err := old.catalog.Library(t.Context(), catalog.LibraryRequest{Section: catalog.WatchLater})
	if err != nil || len(first.Videos) != 1 {
		t.Fatalf("first account watch list: %d, %v", len(first.Videos), err)
	}
	late := make(chan error, 1)
	go func() {
		body, err := old.scope.JSON(t.Context(), transport.CloudHistory, nil)
		if len(body) != 0 {
			t.Error("retired account returned private history")
		}
		late <- err
	}()
	t.Cleanup(func() {
		if !channelDone(release) {
			close(release)
			<-late
		}
	})
	waitCore(t, c, func() bool { return channelDone(ready) })
	started, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	s.SetFault(fakebili.Following, fakebili.Fault{Started: started, Canceled: canceled, Block: make(chan struct{})})
	old.library.load(old, catalog.LibraryRequest{Section: catalog.Following}, 0)
	read := old.library.pending
	waitCore(t, c, func() bool { return channelDone(started) })
	if err := (clientAccountController{c}).Logout(); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		state := c.account.Snapshot()
		return !state.Busy && state.Phase == account.SignedOut && c.group != nil && c.group != old
	})
	waitCore(t, c, func() bool { return channelDone(canceled) })
	if !channelDone(read.done) || read.code != catalog.Canceled || !old.scope.State().Closed || old.scope.VerifiedMID() != 0 {
		t.Fatal("retired scope retained its account or did not cancel and join the library read")
	}
	signInOffline(t, c)
	close(release)
	if err := <-late; err != catalog.Canceled {
		t.Fatalf("late history: %v", err)
	}
	if c.group.scope.VerifiedMID() == mid || c.group.scope.State().AccountEpoch == epoch || c.account.SessionExpired(epoch) {
		t.Fatal("old epoch could affect the replacement account")
	}
	second, err := c.group.catalog.Library(t.Context(), catalog.LibraryRequest{Section: catalog.WatchLater})
	if err != nil || len(second.Videos) != 0 || c.group.library.page != nil {
		t.Fatalf("second account inherited a list: %d, %v", len(second.Videos), err)
	}
}

func TestFakeBiliCloudResume(t *testing.T) {
	for _, tc := range []struct {
		name     string
		offset   int64
		part     catalog.PartID
		position time.Duration
	}{
		{"cloud newer", -1, "102", 11 * time.Second},
		{"device newer", 1, "101", 17 * time.Second},
		{"equal favors device", 0, "101", 17 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local := history.Record{
				Ref: catalog.PartRef{Video: offlineVideo, Part: "101"}, Title: "Offline 1", PartTitle: "Pink signal",
				Duration: 30 * time.Second, Position: 17 * time.Second, UpdatedAt: time.Unix(fakebili.CloudViewedAt+tc.offset, 0).UTC(),
			}
			c := offlineClient(t, offlineServer(t), local).core
			page, err := c.group.catalog.Library(t.Context(), catalog.LibraryRequest{Section: catalog.CloudHistory})
			if err != nil || len(page.Videos) == 0 {
				t.Fatalf("cloud history: %v", err)
			}
			item := page.Videos[0]
			if item.ID != offlineVideo || item.Part != "102" || item.PartTitle != "Blue signal" || item.WatchedAt != fakebili.CloudViewedAt {
				t.Fatalf("unexpected cloud record: %+v", item)
			}
			if err := c.openWithProgress(catalog.Entry{Kind: catalog.BVEntry, ID: string(item.ID)}, item); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool {
				return c.group.video != nil && c.group.video.session.State().Playback.State == playback.Playing
			})
			state := c.group.video.session.State()
			if state.PlaybackPart != tc.part || state.Playback.Position != tc.position || state.Resuming {
				t.Fatalf("resumed %s at %v, want %s at %v", state.PlaybackPart, state.Playback.Position, tc.part, tc.position)
			}
			records := c.history.State().Records
			if len(records) == 0 || records[0].Ref.Part != tc.part || records[0].Position != tc.position {
				t.Fatalf("device history lost the winning visit: %+v", records)
			}
		})
	}
}

func TestFakeBiliSaveRoundTrip(t *testing.T) {
	a := offlineClient(t, offlineServer(t))
	g := a.core.group
	for _, section := range []catalog.LibrarySection{catalog.Favorites, catalog.WatchLater} {
		target := &desktop.SaveTarget{Scope: g.scope.State().Revision, Section: section, Video: offlineVideo}
		var previous *desktop.SaveStatus
		var folder int64
		for _, saved := range []bool{false, true, false} {
			if err := a.saveAction(target, previous, folder); err != nil {
				t.Fatal(err)
			}
			op := g.saving
			waitCore(t, a.core, func() bool {
				a.syncSaved(g)
				return g.saving == nil
			})
			if g.saved == nil || len(g.saved.Item.Destinations) != 1 || g.saved.Item.Destinations[0].Saved != saved {
				t.Fatalf("section %v membership should be %t: %+v", section, saved, op.result)
			}
			previous, folder = g.saved, g.saved.Item.Destinations[0].ID
			page, err := g.catalog.Library(t.Context(), catalog.LibraryRequest{Section: section})
			found := slices.ContainsFunc(page.Videos, func(v catalog.LibraryVideo) bool { return v.ID == offlineVideo })
			if err != nil || found != saved || page.Folder != folder {
				t.Fatalf("section %v library membership %t, want %t: %v", section, found, saved, err)
			}
		}
	}
}

func TestFakeBiliLibraryRecovery(t *testing.T) {
	s := offlineServer(t)
	c := offlineClient(t, s).core
	for _, tc := range []struct {
		fault fakebili.Fault
		want  catalog.Code
	}{
		{fakebili.Fault{Code: -352}, catalog.VerificationRequired},
		{fakebili.Fault{Code: -412}, catalog.VerificationRequired},
		{fakebili.Fault{Code: -509}, catalog.RateLimited},
		{fakebili.Fault{Status: http.StatusTooManyRequests}, catalog.RateLimited},
		{fakebili.Fault{Malformed: true}, catalog.InvalidResponse},
		{fakebili.Fault{Code: -101}, catalog.SessionExpired},
		{fakebili.Fault{Status: http.StatusUnauthorized}, catalog.SessionExpired},
	} {
		g := c.group
		s.SetFault(fakebili.Following, tc.fault)
		req := catalog.LibraryRequest{Section: catalog.Following}
		g.library.load(g, req, 0)
		read := g.library.pending
		waitCore(t, c, func() bool { return channelDone(read.done) })
		g.library.cancel()
		if read.code != tc.want || len(read.page.Videos) != 0 {
			t.Fatalf("fault %+v: got %v, want %v", tc.fault, read.code, tc.want)
		}
		s.SetFault(fakebili.Following, fakebili.Fault{})
		if tc.want == catalog.SessionExpired {
			waitCore(t, c, func() bool { return c.account.Snapshot().Phase == account.Expired && c.group != nil && c.group != g })
			if _, err := c.group.catalog.Library(t.Context(), req); err != catalog.LoginRequired {
				t.Fatalf("guest library: %v", err)
			}
			signInOffline(t, c)
		} else if c.group != g || c.account.Snapshot().Phase != account.SignedIn {
			t.Fatal("non-session error revoked account")
		}
		page, err := c.group.catalog.Library(t.Context(), req)
		if err != nil || len(page.Videos) != 1 {
			t.Fatalf("recovery after %+v: %d rows, %v", tc.fault, len(page.Videos), err)
		}
	}
}
