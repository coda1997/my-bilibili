package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

type fakeLiveSource struct {
	mu           sync.Mutex
	status       catalog.LiveStatus
	resolveErr   error
	detailCalls  int
	resolveCalls []ResolveRequest
}

func (f *fakeLiveSource) Detail(context.Context) (catalog.Video, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.detailCalls++
	return catalog.Video{
		ID: "live:23058", Title: "直播间测试", Creator: "测试主播",
		Parts: []catalog.Part{{ID: "23058", Title: "直播间测试", Duration: 0}},
		Live:  &catalog.LiveInfo{RoomID: 23058, ShortID: 3, Status: f.status, Online: 5000, AreaName: "科技"},
	}, nil
}

func (f *fakeLiveSource) Resolve(_ context.Context, req ResolveRequest) (Resolution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolveCalls = append(f.resolveCalls, req)
	if f.resolveErr != nil {
		return Resolution{}, f.resolveErr
	}
	if f.status == catalog.LiveOffline {
		return Resolution{}, catalog.LiveOfflineCode
	}
	if f.status == catalog.LiveRound {
		return Resolution{}, catalog.LiveRoundCode
	}
	q := Quality{ID: "10000", Label: "原画"}
	if req.Quality == "150" {
		q = Quality{ID: "150", Label: "高清"}
	}
	line := StreamLine{ID: "hls-1", Label: "HLS 线路 1"}
	format := playback.FormatHLS
	if req.Line == "flv-1" {
		line = StreamLine{ID: "flv-1", Label: "FLV 线路 1"}
		format = playback.FormatFLV
	}
	return Resolution{
		Input: playback.Input{
			URL:     "http://127.0.0.1/live/" + string(line.ID) + "_" + string(q.ID),
			Live:    true,
			Format:  format,
			Headers: map[string]string{"Referer": playback.PublicLiveReferer, "User-Agent": playback.PublicUserAgent},
		},
		Quality:        q,
		Qualities:      []Quality{{ID: "10000", Label: "原画"}, {ID: "150", Label: "高清"}},
		Line:           line,
		Lines:          []StreamLine{{ID: "hls-1", Label: "HLS 线路 1"}, {ID: "flv-1", Label: "FLV 线路 1"}},
		RefreshOnRetry: true,
	}, nil
}

type liveOpenFunc func(context.Context, playback.Input) (playback.Engine, error)

func (f liveOpenFunc) Open(ctx context.Context, in playback.Input) (playback.Engine, error) {
	return f(ctx, in)
}

type liveStubEngine struct {
	mu   sync.Mutex
	s    playback.Snapshot
	cmds []playback.Command
}

func (e *liveStubEngine) Snapshot() playback.Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.s
}

func (e *liveStubEngine) set(s playback.Snapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.s = s
}

func (e *liveStubEngine) Command(c playback.Command) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cmds = append(e.cmds, c)
	return nil
}

func (e *liveStubEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.s.State = playback.Closed
	return nil
}

func TestLiveSessionOfflineRefreshControlsAndLineSwitch(t *testing.T) {
	src := &fakeLiveSource{status: catalog.LiveOffline}
	var engines []*liveStubEngine
	var opened []playback.Input
	clock := time.Unix(1700000000, 0)
	now := func() time.Time { return clock }
	ctrl := playback.New(liveOpenFunc(func(_ context.Context, in playback.Input) (playback.Engine, error) {
		e := &liveStubEngine{s: playback.Snapshot{State: playback.Ready}}
		engines = append(engines, e)
		opened = append(opened, in)
		return e, nil
	}), now)

	opts := Options{
		Autoplay: true,
		Settings: PlaybackSettings{Quality: "64", Rate: 1.5, Volume: 0.7, Modes: PlaybackModes{Loop: true, NextVideo: true}},
	}
	s, err := NewWithOptions(src, ctrl, opts)
	if err != nil {
		t.Fatal(err)
	}
	s.now = now
	defer func() { _ = s.Close(); <-s.Done() }()
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.DetailPhase == DetailReady })
	st := s.State()
	if !st.Video.IsLive() || st.Video.Live.Status != catalog.LiveOffline || len(engines) != 0 {
		t.Fatalf("offline room should not open engine: state=%+v engines=%d", st, len(engines))
	}

	// Streamer goes live -> RefreshLive re-fetches detail and starts playing without VOD quality/rate.
	src.mu.Lock()
	src.status = catalog.LiveStreaming
	src.mu.Unlock()
	if err := s.RefreshLive(); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.Playback.State == playback.Ready && st.PlaybackLine == "hls-1" })
	if len(opened) != 1 || opened[0].Format != playback.FormatHLS || !opened[0].Live {
		t.Fatalf("unexpected live open: %+v", opened)
	}
	// VOD saved rate (1.5x) must NOT be sent to live engine.
	for _, cmd := range engines[0].cmds {
		if cmd.Kind == playback.Rate {
			t.Fatalf("live session unexpectedly sent Rate command: %+v", cmd)
		}
	}
	if err := s.Seek(5 * time.Second); err != playback.Unsupported {
		t.Fatalf("live Seek = %v, want Unsupported", err)
	}
	if err := s.SetRate(1.5); err != playback.Unsupported {
		t.Fatalf("live SetRate = %v, want Unsupported", err)
	}
	if err := s.SetModes(PlaybackModes{Loop: true}); err != playback.Unsupported {
		t.Fatalf("live SetModes = %v, want Unsupported", err)
	}

	// Switch line to FLV and quality to 150 without recording VOD quality preference edits.
	if err := s.SelectLine("flv-1"); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.PlaybackLine == "flv-1" })
	if len(opened) != 2 || opened[1].Format != playback.FormatFLV {
		t.Fatalf("line switch did not open FLV: %+v", opened)
	}
	if err := s.SelectQuality("150"); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.PlaybackQuality == "150" && st.PlaybackLine == "flv-1" })
	if s.SettingsEdits()&EditedQuality != 0 {
		t.Fatalf("live quality change leaked into VOD EditedQuality: %v", s.SettingsEdits())
	}
}

func TestLiveSessionBoundedReconnectAndMidBroadcastOffline(t *testing.T) {
	src := &fakeLiveSource{status: catalog.LiveStreaming}
	var mu sync.Mutex
	var engines []*liveStubEngine
	clock := time.Unix(1700000000, 0)
	now := func() time.Time { return clock }
	ctrl := playback.New(liveOpenFunc(func(_ context.Context, _ playback.Input) (playback.Engine, error) {
		e := &liveStubEngine{s: playback.Snapshot{State: playback.Ready}}
		mu.Lock()
		engines = append(engines, e)
		mu.Unlock()
		return e, nil
	}), now)

	s, err := NewWithOptions(src, ctrl, Options{Autoplay: true})
	if err != nil {
		t.Fatal(err)
	}
	s.now = now
	defer func() { _ = s.Close(); <-s.Done() }()
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.Playback.State == playback.Ready })

	// Simulate unexpected stream drop (Ended on live) -> schedules attempt 1 (2s backoff).
	engines[0].set(playback.Snapshot{State: playback.Ended})
	clock = clock.Add(playback.PollInterval)
	s.Tick()
	st := s.State()
	if !st.Reconnecting || st.ReconnectAttempt != 1 || st.ReconnectExhausted || st.AwaitingNextVideo {
		t.Fatalf("expected reconnect attempt 1, got %+v", st)
	}

	// Make reconnect attempts fail transiently until exhausted (attempts 1, 2, 3).
	src.mu.Lock()
	src.resolveErr = catalog.Network
	src.mu.Unlock()
	for attempt, wait := range liveReconnectBackoff {
		clock = clock.Add(wait)
		s.Tick()
		awaitSession(t, s, func(st State) bool {
			if attempt < len(liveReconnectBackoff)-1 {
				return st.ReconnectAttempt == attempt+2 && st.Reconnecting
			}
			return st.ReconnectExhausted && !st.Reconnecting
		})
	}

	// Now streamer goes offline -> manual RetryPlayback detects LiveOfflineCode and stops cleanly.
	src.mu.Lock()
	src.resolveErr = nil
	src.status = catalog.LiveOffline
	src.mu.Unlock()
	if err := s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, s, func(st State) bool { return st.Video.Live.Status == catalog.LiveOffline })
	st = s.State()
	if st.Reconnecting || st.ReconnectExhausted || st.SelectionError != catalog.None {
		t.Fatalf("expected clean offline transition, got %+v", st)
	}
}

func awaitSession(t *testing.T, s *Session, pred func(State) bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.Tick()
		if pred(s.State()) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for session state: %+v", s.State())
}
