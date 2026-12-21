package main

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"my-bilibili/internal/catalog"
)

func TestOpeningVideoBrieflyAdvancesClientBeforeNormalPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newCoreHarness(t, false)
		startCore(t, h)
		a := shellForCore(h)
		queued := make(chan func(), 1)
		const every = 40 * time.Millisecond
		a.pump = startClientPump(func(fn func()) { queued <- fn }, a.tick, every)
		defer a.pump.Stop()
		(<-queued)()
		if !a.pump.idle {
			t.Fatal("expected an idle browsing window")
		}
		if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000001"}); err != nil {
			t.Fatal(err)
		}
		(<-queued)()
		for i := range 3 {
			synctest.Wait()
			last := time.Now()
			(<-queued)()
			if elapsed := time.Since(last); elapsed != time.Second/60 {
				t.Fatalf("opening interval %d took %v", i+1, elapsed)
			}
			if i == 0 && (a.mounted == nil || a.mounted.session.State().Video.Title == "") {
				t.Fatal("ready title waited for the regular poll")
			}
		}
		last := time.Now()
		(<-queued)()
		if elapsed := time.Since(last); elapsed != every {
			t.Fatal("regular playback cadence was not restored", elapsed)
		}
	})
}

func TestIdlePumpWakesOnceForInput(t *testing.T) {
	queued := make(chan func(), 2)
	var pump *clientPump
	pump = startClientPump(func(fn func()) { queued <- fn }, func() { pump.idle = true }, time.Millisecond)
	defer pump.Stop()
	(<-queued)()
	select {
	case <-queued:
		t.Fatal("idle pump kept polling at the active rate")
	case <-time.After(30 * time.Millisecond):
	}
	for range 10 {
		pump.Wake()
	}
	select {
	case next := <-queued:
		next()
	case <-time.After(250 * time.Millisecond):
		t.Fatal("input waited for the idle timer")
	}
	select {
	case <-queued:
		t.Fatal("input burst was not coalesced")
	case <-time.After(30 * time.Millisecond):
	}
}

func TestClientPumpBoundsQueuedUpdatesAndRetiresWithoutPaint(t *testing.T) {
	queued := make(chan func(), 16)
	var ticks atomic.Int32
	pump := startClientPump(func(fn func()) { queued <- fn }, func() { ticks.Add(1) }, time.Millisecond)
	defer pump.Stop()
	var first func()
	select {
	case first = <-queued:
	case <-time.After(time.Second):
		t.Fatal("no UI update")
	}
	time.Sleep(15 * time.Millisecond)
	if len(queued) != 0 || ticks.Load() != 0 {
		t.Fatal("unacknowledged UI work grew or ran off UI")
	}
	first()
	if ticks.Load() != 1 {
		t.Fatal("update failed to pump without rendering")
	}
	var stale func()
	select {
	case stale = <-queued:
	case <-time.After(time.Second):
		t.Fatal("no next UI update")
	}
	pump.Stop()
	select {
	case <-pump.Done():
	case <-time.After(time.Second):
		t.Fatal("stop waited on a paint or queued callback")
	}
	stale()
	if ticks.Load() != 1 {
		t.Fatal("retained callback ran domain work after pump stop")
	}
	if len(queued) != 0 {
		t.Fatal("another update survived stop")
	}
}
