package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

func TestCloudHistoryHeartbeatAndTransitions(t *testing.T) {
	writes := make(chan historyProgress, 16)
	h := newCloudHistory(t.Context(), func(_ context.Context, aid, cid, seconds int64) error {
		writes <- historyProgress{aid, cid, seconds}
		return nil
	})
	defer h.cancel()
	start := time.Unix(100, 0)
	sample := func(at, position int, state playback.State, seek uint64) {
		p := playback.Snapshot{State: state, Position: time.Duration(position)*time.Second + 500*time.Millisecond, Duration: 60*time.Second + time.Millisecond}
		h.observe(start.Add(time.Duration(at)*time.Second), 1, 101, p, seek)
	}
	want := func(seconds int64) {
		t.Helper()
		select {
		case got := <-writes:
			if got != (historyProgress{1, 101, seconds}) {
				t.Fatalf("got %+v, want %ds", got, seconds)
			}
		case <-time.After(time.Second):
			t.Fatal("no report", seconds)
		}
	}
	sample(0, 0, playback.Playing, 0)
	sample(14, 14, playback.Playing, 0)
	if h.queued.aid != 0 {
		t.Fatal("reported before heartbeat")
	}
	sample(15, 15, playback.Playing, 0)
	want(15)
	sample(30, 15, playback.Playing, 0)
	sample(31, 16, playback.Paused, 0)
	want(16)
	sample(32, 16, playback.Paused, 0)
	sample(33, 18, playback.Playing, 1)
	want(18)
	sample(34, 0, playback.Playing, 2)
	want(0)
	sample(35, 2, playback.Playing, 2)
	h.finishVisit()
	want(2)
	// A new visit at the same whole second must refresh the watch time.
	sample(36, 2, playback.Paused, 0)
	want(2)
	h.finishVisit()
	sample(36, 7, playback.Ready, 1)
	want(7)
	sample(37, 59, playback.Ended, 1)
	want(61)
	sample(38, 59, playback.Ended, 1)
	h.finishVisit()
	close(h.wake)
	h.drain()
	if !channelDone(h.done) || len(writes) != 0 {
		t.Fatal("duplicate completion or unfinished worker")
	}
}

func TestCloudHistoryCoalescesBlockedWritesAndRecovers(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var got []historyProgress
	h := newCloudHistory(t.Context(), func(ctx context.Context, aid, cid, seconds int64) error {
		got = append(got, historyProgress{aid, cid, seconds})
		if len(got) == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return catalog.Network
		}
		return nil
	})
	defer h.cancel()
	p := playback.Snapshot{State: playback.Paused, Position: time.Second, Duration: time.Minute}
	h.observe(time.Now(), 1, 101, p, 0)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first write never started")
	}
	for i := 2; i <= 30; i++ {
		p.Position = time.Duration(i) * time.Second
		h.observe(time.Now(), 1, 101, p, 0)
	}
	h.finishVisit()
	h.observe(time.Now(), 1, 101, p, 0)
	h.finishVisit()
	p.Position = 5 * time.Second
	h.observe(time.Now(), 1, 102, p, 0)
	close(h.wake)
	close(release)
	h.drain()
	if !channelDone(h.done) {
		t.Fatal("worker did not drain")
	}
	if !slices.Equal(got, []historyProgress{{1, 101, 1}, {1, 101, 30}, {1, 101, 30}, {1, 102, 5}}) {
		t.Fatalf("writes: %+v", got)
	}
}

func TestCloudHistoryRequiresRemoteSignedInPlayback(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		signed, remote, fixedReads bool
		aid                        int64
		part                       catalog.PartID
	}{
		{"guest", false, true, false, 1, "101"},
		{"fixture", true, false, false, 1, "101"},
		{"verification", true, true, true, 1, "101"},
		{"missing archive", true, true, false, 0, "101"},
		{"invalid part", true, true, false, 1, "not-a-cid"},
		{"missing part", true, true, false, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newCoreHarness(t, tc.signed)
			h.core.config.reportHistory, h.core.config.fixedReads = tc.remote, tc.fixedReads
			startCore(t, h)
			h.core.observeCloudHistory(app.State{Video: catalog.Video{ArchiveID: tc.aid}, PlaybackPart: tc.part,
				Playback: playback.Snapshot{State: playback.Paused, Position: 5 * time.Second}}, time.Minute)
			if h.core.group.cloud != nil {
				t.Fatal("unexpected reporting worker")
			}
		})
	}
}
