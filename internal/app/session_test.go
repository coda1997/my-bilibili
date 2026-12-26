package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

type fakeSource struct {
	mu        sync.Mutex
	video     catalog.Video
	detailErr error
	inputs    map[catalog.PartID]playback.Input
	errors    map[catalog.PartID]error
	resolved  []catalog.PartID
	expires   map[catalog.PartID]time.Time
	contexts  []context.Context
}

func (f *fakeSource) Detail(ctx context.Context) (catalog.Video, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.contexts = append(f.contexts, ctx)
	return cloneVideo(f.video), f.detailErr
}
func (f *fakeSource) Resolve(ctx context.Context, request ResolveRequest) (Resolution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := request.Part
	f.contexts = append(f.contexts, ctx)
	f.resolved = append(f.resolved, id)
	in := f.inputs[id]
	in.Headers = maps.Clone(in.Headers)
	return testResolution(in, f.expires[id]), f.errors[id]
}

func testResolution(input playback.Input, expires time.Time) Resolution {
	quality := Quality{ID: "fixture", Label: "Fixture", Width: 640, Height: 360}
	return Resolution{Input: input, ExpiresAt: expires, Quality: quality, Qualities: []Quality{quality}}
}

func (f *fakeSource) edit(change func(*fakeSource)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeSource) history() ([]catalog.PartID, []context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.resolved), slices.Clone(f.contexts)
}

type fakeEngine struct {
	deferCommands bool
	pending       []playback.Command
	snapshot      playback.Snapshot
	commands      []playback.Command
	closed        int
	failKind      playback.CommandKind
	failErr       error
}

func (e *fakeEngine) Snapshot() playback.Snapshot { return e.snapshot }
func (e *fakeEngine) Command(c playback.Command) error {
	e.commands = append(e.commands, c)
	if c.Kind == e.failKind {
		return e.failErr
	}
	if e.deferCommands {
		e.pending = append(e.pending, c)
		return nil
	}
	e.apply(c)
	return nil
}

func (e *fakeEngine) apply(c playback.Command) {
	switch c.Kind {
	case playback.Play:
		e.snapshot.State = playback.Playing
	case playback.Pause:
		e.snapshot.State = playback.Paused
	case playback.Seek:
		e.snapshot.Position, e.snapshot.SeekID = c.Position, c.SeekID
	case playback.Volume:
		e.snapshot.Volume = c.Value
	case playback.Rate:
		e.snapshot.Rate = c.Value
	}
}
func (e *fakeEngine) Close() error { e.closed++; return nil }

type fakeOpener struct {
	inputs   []playback.Input
	engines  []*fakeEngine
	contexts []context.Context
	err      error
}

func (o *fakeOpener) Open(ctx context.Context, in playback.Input) (playback.Engine, error) {
	o.inputs = append(o.inputs, in)
	o.contexts = append(o.contexts, ctx)
	if o.err != nil {
		return nil, o.err
	}
	e := &fakeEngine{snapshot: playback.Snapshot{State: playback.Loading, Duration: 30 * time.Second, Rate: 1, Volume: 1}}
	o.engines = append(o.engines, e)
	return e, nil
}

type harness struct {
	s      *Session
	source *fakeSource
	opener *fakeOpener
	now    time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{now: time.Unix(100, 0), opener: &fakeOpener{}, source: &fakeSource{
		video:  catalog.Video{ID: "video", Title: "Title", Creator: "Creator", Description: "Description", CoverID: "cover", Parts: []catalog.Part{{ID: "p1", Title: "One", Duration: 30 * time.Second}, {ID: "p2", Title: "Two", Duration: 30 * time.Second}}},
		inputs: map[catalog.PartID]playback.Input{"p1": {FilePath: "/fixture-one.mp4"}, "p2": {FilePath: "/fixture-two.mp4"}}, errors: map[catalog.PartID]error{}, expires: map[catalog.PartID]time.Time{},
	}}
	var err error
	h.s, err = New(h.source, playback.New(h.opener, func() time.Time { return h.now }))
	if err != nil {
		t.Fatal(err)
	}
	h.s.now = func() time.Time { return h.now }
	t.Cleanup(func() {
		_ = h.s.Close()
		waitDone(t, h.s.Done())
	})
	return h
}
func (h *harness) start(t *testing.T) {
	t.Helper()
	if err := h.s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
}

func (h *harness) settle(t *testing.T) {
	t.Helper()
	for h.s.pending != nil {
		resultReady(t, h.s)
		h.s.Tick()
	}
}

// Wait for publication, then leave the result for the real UI-thread pump.
// The worker cannot publish again until Tick acknowledges this exact result.
func resultReady(t *testing.T, session *Session) {
	t.Helper()
	select {
	case result := <-session.results:
		session.results <- result
	case <-time.After(5 * time.Second):
		t.Fatal("source did not publish its controlled result")
	}
}

func waitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("owned source worker did not stop")
	}
}
func (h *harness) engine() *fakeEngine { return h.opener.engines[len(h.opener.engines)-1] }
func (h *harness) tick(state playback.State) {
	h.engine().snapshot.State = state
	h.now = h.now.Add(playback.PollInterval)
	h.s.Tick()
}
func requireError(t *testing.T, err error, want error) {
	t.Helper()
	if err != want {
		t.Fatalf("error=%v want %v", err, want)
	}
}
func countKind(e *fakeEngine, kind playback.CommandKind) int {
	n := 0
	for _, c := range e.commands {
		if c.Kind == kind {
			n++
		}
	}
	return n
}

func TestConstructionAndCopyIsolation(t *testing.T) {
	h := newHarness(t)
	if len(h.opener.inputs) != 0 || h.s.Engine() != nil {
		t.Fatal("construction acquired playback")
	}
	if calls, contexts := h.source.history(); len(calls) != 0 || len(contexts) != 0 {
		t.Fatal("construction called Source")
	}
	state := h.s.State()
	if state.DetailPhase != DetailInitial || state.Video.Parts == nil || len(state.Video.Parts) != 0 {
		t.Fatal("initial state must have a nonnil empty catalog", state)
	}
	h.start(t)
	h.source.edit(func(src *fakeSource) { src.video.Parts[0].Title = "source mutation" })
	state = h.s.State()
	state.Video.Parts[0].Title = "state mutation"
	if h.s.State().Video.Parts[0].Title != "One" {
		t.Fatal("mutable catalog alias")
	}
	for _, change := range []func(*catalog.Video){
		func(v *catalog.Video) { v.ID = "" }, func(v *catalog.Video) { v.Title = " " }, func(v *catalog.Video) { v.Creator = "" }, func(v *catalog.Video) { v.Parts = nil }, func(v *catalog.Video) { v.Parts[1].ID = v.Parts[0].ID }, func(v *catalog.Video) { v.Parts[0].ID = " " }, func(v *catalog.Video) { v.Parts[0].Title = "" }, func(v *catalog.Video) { v.Parts[0].Duration = 0 },
	} {
		x := newHarness(t)
		x.source.edit(func(src *fakeSource) { change(&src.video) })
		x.start(t)
		state := x.s.State()
		if state.DetailPhase != DetailFailed || state.DetailError != catalog.Invalid || len(state.Video.Parts) != 0 || state.SelectedPart != "" || len(x.opener.inputs) != 0 {
			t.Fatal("invalid detail published metadata or playback", state)
		}
	}
	_, err := New(nil, h.s.controller)
	requireError(t, err, playback.Invalid)
	_, err = New(h.source, nil)
	requireError(t, err, playback.Invalid)
	for _, test := range []struct {
		err  error
		code catalog.Code
	}{
		{errors.New("private detail path"), catalog.Unavailable},
		{fmt.Errorf("private: %w", playback.Unsupported), catalog.Unsupported},
	} {
		x := newHarness(t)
		x.source.edit(func(src *fakeSource) { src.detailErr = test.err })
		x.start(t)
		if state := x.s.State(); state.DetailPhase != DetailFailed || state.DetailError != test.code {
			t.Fatal("detail error was not sanitized", state)
		}
	}
}

func TestStartupPausedOnceAndReadOnlyState(t *testing.T) {
	h := newHarness(t)
	requireError(t, h.s.Start(nil), playback.Invalid)
	h.start(t)
	h.start(t)
	if len(h.opener.inputs) != 1 || h.s.Engine() != h.engine() {
		t.Fatal("start reopened or wrapped engine")
	}
	if h.s.State().SelectedPart != "p1" || h.s.State().PlaybackPart != "p1" || h.s.State().DesiredPlaying {
		t.Fatal(h.s.State())
	}
	before := len(h.engine().commands)
	_ = h.s.State()
	if len(h.engine().commands) != before {
		t.Fatal("State issued commands")
	}
	h.tick(playback.Ready)
	want := []playback.Command{{Kind: playback.Volume, Value: 1}, {Kind: playback.Rate, Value: 1}}
	if !reflect.DeepEqual(h.engine().commands, want) {
		t.Fatal(h.engine().commands)
	}
	h.tick(playback.Paused)
	h.tick(playback.Paused)
	if !reflect.DeepEqual(h.engine().commands, want) {
		t.Fatal("poll repeated initialization")
	}
}

func TestLoadingIntentSettingsAndReplacement(t *testing.T) {
	for _, finishPlaying := range []bool{false, true} {
		t.Run(fmt.Sprint(finishPlaying), func(t *testing.T) {
			h := newHarness(t)
			h.start(t)
			if err := h.s.SelectPart("p1"); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			if err := h.s.SelectPart("p1"); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			if !finishPlaying {
				if err := h.s.Pause(); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.s.SetRate(1.5); err != nil {
				t.Fatal(err)
			}
			if err := h.s.SetVolume(.4); err != nil {
				t.Fatal(err)
			}
			if err := h.s.RetryPlayback(); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			if len(h.opener.inputs) != 1 || len(h.engine().commands) != 0 {
				t.Fatal("loading reopened or commanded")
			}
			h.tick(playback.Ready)
			h.tick(h.engine().snapshot.State)
			wantPlay := 0
			if finishPlaying {
				wantPlay = 1
			}
			if countKind(h.engine(), playback.Play) != wantPlay || countKind(h.engine(), playback.Rate) != 1 || countKind(h.engine(), playback.Volume) != 1 {
				t.Fatal(h.engine().commands)
			}
			if h.engine().snapshot.Volume != .4 || h.engine().snapshot.Rate != 1.5 {
				t.Fatal(h.engine().snapshot)
			}
		})
	}
	h := newHarness(t)
	h.start(t)
	old := h.engine()
	_ = h.s.Play()
	_ = h.s.SetRate(2)
	_ = h.s.SetVolume(.3)
	if err := h.s.SelectPart("p2"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if old.closed != 1 || len(old.commands) != 0 || h.s.State().Playback.Generation != 2 || h.s.State().PlaybackPart != "p2" {
		t.Fatal("replacement lifetime/identity")
	}
	old.snapshot.State = playback.Ready
	h.tick(playback.Ready)
	if len(old.commands) != 0 || countKind(h.engine(), playback.Play) != 1 || h.engine().snapshot.Rate != 2 || h.engine().snapshot.Volume != .3 {
		t.Fatal("stale intent or lost settings")
	}
}

func TestCurrentPartAndEndedReplay(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	h.tick(playback.Paused)
	if err := h.s.SelectPart("p1"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Playing)
	if err := h.s.SelectPart("p1"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if len(h.opener.inputs) != 1 || countKind(h.engine(), playback.Play) != 1 {
		t.Fatal("current part reopened or duplicate play")
	}
	for _, action := range []string{"play", "toggle", "select"} {
		t.Run(action, func(t *testing.T) {
			x := newHarness(t)
			x.start(t)
			_ = x.s.Play()
			x.tick(playback.Ready)
			x.engine().snapshot.Position = 30 * time.Second
			x.tick(playback.Ended)
			if x.s.State().DesiredPlaying || x.s.State().PlaybackPart != "p1" || len(x.opener.inputs) != 1 {
				t.Fatal("completion advanced or kept intent")
			}
			var err error
			switch action {
			case "play":
				err = x.s.Play()
			case "toggle":
				err = x.s.Toggle()
			case "select":
				err = x.s.SelectPart("p1")
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(x.opener.inputs) != 2 || x.s.State().Playback.Position != 0 || !x.s.State().DesiredPlaying {
				t.Fatal("ended replay did not reopen at zero")
			}
		})
	}
	if err := h.s.NextPart(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if err := h.s.NextPart(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if len(h.opener.inputs) != 2 || h.s.State().SelectedPart != "p2" {
		t.Fatal("last-part next not no-op")
	}
}

func TestSelectionFailureAndSeparateRetries(t *testing.T) {
	h := newHarness(t)
	h.source.edit(func(src *fakeSource) {
		src.inputs["p1"] = playback.Input{URL: "http://127.0.0.1:8080/a", Headers: map[string]string{"X-Test": "original"}}
	})
	h.start(t)
	_ = h.s.Play()
	h.tick(playback.Ready)
	h.tick(playback.Playing)
	old := h.engine()
	h.source.edit(func(src *fakeSource) { src.errors["p2"] = errors.New("secret source URL") })
	requireError(t, h.s.SelectPart("p2"), nil)
	h.settle(t)
	requireError(t, h.s.State().SelectionError, catalog.Unavailable)
	state := h.s.State()
	if state.SelectedPart != "p2" || state.PlaybackPart != "p1" || !state.DesiredPlaying || old.closed != 0 {
		t.Fatal(state)
	}
	requireError(t, h.s.SelectPart("unknown"), playback.Invalid)
	if h.s.State().SelectedPart != "p2" {
		t.Fatal("unknown selection changed identity")
	}
	h.source.edit(func(src *fakeSource) { src.inputs["p1"].Headers["X-Test"] = "changed" })
	if err := h.s.Pause(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if h.s.State().SelectedPart != "p2" || h.s.State().PlaybackPart != "p1" || h.s.State().SelectionError != catalog.Unavailable || h.opener.inputs[1].Headers["X-Test"] != "original" {
		t.Fatal("retry targets or input aliased")
	}
	if h.s.State().DesiredPlaying {
		t.Fatal("playback retry lost its latest pause intent")
	}
	h.source.edit(func(src *fakeSource) { delete(src.errors, "p2") })
	if err := h.s.RetrySelection(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if h.s.State().SelectedPart != "p2" || h.s.State().PlaybackPart != "p2" || h.s.State().SelectionError != catalog.None || !h.s.State().DesiredPlaying {
		t.Fatal(h.s.State())
	}
	requireError(t, h.s.RetrySelection(), playback.Invalid)
}

func TestInvalidResolvedInputPreservesEngineAndFailedOpenAdvancesIdentity(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	old := h.engine()
	h.source.edit(func(src *fakeSource) { src.inputs["p2"] = playback.Input{URL: "https://unapproved.invalid/video"} })
	requireError(t, h.s.SelectPart("p2"), nil)
	h.settle(t)
	requireError(t, h.s.State().SelectionError, catalog.Invalid)
	if old.closed != 0 || h.s.State().PlaybackPart != "p1" || h.s.State().Playback.Generation != 1 {
		t.Fatal("validation replaced playback")
	}
	h.source.edit(func(src *fakeSource) { src.inputs["p2"] = playback.Input{FilePath: "/fixture-two.mp4"} })
	h.opener.err = errors.New("private decoder details")
	requireError(t, h.s.RetrySelection(), nil)
	h.settle(t)
	requireError(t, h.s.State().Playback.Error, playback.Media)
	if old.closed != 1 || h.s.State().PlaybackPart != "p2" || h.s.State().Playback.Generation != 2 || h.s.State().DesiredPlaying || h.s.State().SelectionError != catalog.None {
		t.Fatal(h.s.State())
	}
	h.opener.err = nil
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Ready)
	if countKind(h.engine(), playback.Play) != 1 {
		t.Fatal("failed playback lost retry intent")
	}
}

func TestStartupSelectionRetryKeepsPausedIntent(t *testing.T) {
	h := newHarness(t)
	h.source.edit(func(src *fakeSource) { src.errors["p1"] = playback.Media })
	requireError(t, h.s.Start(context.Background()), nil)
	h.settle(t)
	requireError(t, h.s.State().SelectionError, catalog.Unavailable)
	if len(h.opener.inputs) != 0 || h.s.State().PlaybackPart != "" {
		t.Fatal("failed resolve acquired playback")
	}
	h.source.edit(func(src *fakeSource) { delete(src.errors, "p1") })
	if err := h.s.RetrySelection(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Ready)
	if countKind(h.engine(), playback.Play) != 0 || h.s.State().DesiredPlaying {
		t.Fatal("startup retry autoplays")
	}
}

func TestDelayedNearSeekNeedsNewPosition(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	e := h.engine()
	e.deferCommands = true
	e.snapshot.Position = 5900 * time.Millisecond
	h.tick(playback.Playing)
	requireError(t, h.s.Seek(6100*time.Millisecond), nil)
	for range 3 {
		h.tick(playback.Playing)
		if state := h.s.State(); !state.Seeking || state.SeekSequence != 0 {
			t.Fatal("unchanged pre-command position confirmed nearby seek")
		}
	}
	e.apply(e.pending[len(e.pending)-1])
	h.tick(playback.Playing)
	if state := h.s.State(); state.Seeking || state.SeekSequence != 1 || state.Playback.Position != 6100*time.Millisecond {
		t.Fatal("did not confirm updated position")
	}
}

func TestOnlyLatestConfirmedSeekAdvancesSequence(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	h.tick(playback.Playing)
	h.engine().deferCommands = true
	requireError(t, h.s.Seek(8900*time.Millisecond), nil)
	requireError(t, h.s.Seek(9*time.Second), nil)
	h.engine().apply(h.engine().pending[0])
	h.tick(playback.Playing)
	if state := h.s.State(); !state.Seeking || state.SeekSequence != 0 {
		t.Fatal("confirmed superseded seek")
	}
	h.engine().apply(h.engine().pending[1])
	h.engine().snapshot.Position = 9100 * time.Millisecond
	h.tick(playback.Playing)
	h.tick(playback.Playing)
	if state := h.s.State(); state.Seeking || state.SeekSequence != 1 {
		t.Fatal("latest seek did not settle exactly once")
	}
	requireError(t, h.s.Seek(0), nil)
	h.now = h.now.Add(5 * time.Second)
	h.tick(playback.Playing)
	if state := h.s.State(); state.Seeking || state.SeekSequence != 1 {
		t.Fatal("timed out seek counted as settled")
	}
	requireError(t, h.s.SelectPart("p2"), nil)
	h.settle(t)
	if state := h.s.State(); state.Seeking || state.SeekSequence != 0 {
		t.Fatal("new part inherited a seek from the previous watch")
	}
}

func TestSeekValidationAndSettings(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	requireError(t, h.s.Seek(time.Second), playback.Invalid)
	if len(h.engine().commands) != 0 || h.s.State().Playback.State == playback.Failed {
		t.Fatal("unusable seek harmed loading")
	}
	h.tick(playback.Paused)
	requireError(t, h.s.Seek(-time.Second), playback.Invalid)
	if err := h.s.Seek(time.Minute); err != nil {
		t.Fatal(err)
	}
	if h.engine().snapshot.Position != 30*time.Second {
		t.Fatal("seek not clamped")
	}
	h.engine().snapshot.Duration = 0
	h.tick(playback.Paused)
	requireError(t, h.s.Seek(0), playback.Invalid)
	if h.s.State().Playback.State == playback.Failed {
		t.Fatal("invalid seek failed healthy session")
	}
	before := len(h.engine().commands)
	for _, v := range []float64{-1, 1.1, math.NaN(), math.Inf(1)} {
		requireError(t, h.s.SetVolume(v), playback.Invalid)
	}
	for _, v := range []float64{0, 3.1, math.NaN(), math.Inf(-1)} {
		requireError(t, h.s.SetRate(v), playback.Invalid)
	}
	if len(h.engine().commands) != before || h.s.State().Volume != 1 || h.s.State().Rate != 1 {
		t.Fatal("invalid settings mutated state")
	}
	_ = h.s.SetVolume(.35)
	_ = h.s.ToggleMute()
	if h.s.State().Volume != 0 {
		t.Fatal("mute")
	}
	_ = h.s.ToggleMute()
	if h.s.State().Volume != .35 {
		t.Fatal("mute restore")
	}
	_ = h.s.SetVolume(0)
	_ = h.s.ToggleMute()
	if h.s.State().Volume != .35 {
		t.Fatal("zero overwrote restore volume")
	}
}

func TestCommandFailureClearsIntentAndInitialCommandsStop(t *testing.T) {
	for _, kind := range []playback.CommandKind{playback.Volume, playback.Rate, playback.Play} {
		t.Run(string(kind), func(t *testing.T) {
			h := newHarness(t)
			h.start(t)
			_ = h.s.Play()
			e := h.engine()
			e.failKind = kind
			e.failErr = errors.New("private native error")
			h.tick(playback.Ready)
			if h.s.State().Playback.State != playback.Failed || h.s.State().Playback.Error != playback.Media || h.s.State().DesiredPlaying || e.closed != 1 {
				t.Fatal(h.s.State())
			}
			n := len(e.commands)
			h.s.Tick()
			h.s.Tick()
			if len(e.commands) != n {
				t.Fatal("retried initialization after failure")
			}
			if err := h.s.RetryPlayback(); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			h.tick(playback.Ready)
			if countKind(h.engine(), playback.Play) != 1 {
				t.Fatal("retry lost requested play intent")
			}
		})
	}
}

func TestFirstPictureBoundsAutoplayAndRetry(t *testing.T) {
	h := optionsHarness(t, Options{Autoplay: true})
	var painted playback.Engine
	h.s.controller.SetStartupCheck(func(e playback.Engine) bool { return e == painted })
	h.start(t)
	first := h.engine()
	watch := h.s.State().WatchSequence
	h.tick(playback.Ready)
	if h.s.State().Playback.State != playback.Loading || countKind(first, playback.Play) != 0 {
		t.Fatal("autoplay started before the first picture")
	}
	if countKind(first, playback.Volume) != 1 || countKind(first, playback.Rate) != 1 {
		t.Fatal("waiting for the picture delayed initial audio and speed settings")
	}
	h.now = h.now.Add(10 * time.Second)
	h.tick(playback.Playing)
	if got := h.s.State().Playback; got.State != playback.Failed || got.Error != playback.Timeout || first.closed != 1 {
		t.Fatal("missing first picture did not release the engine for retry", got)
	}
	requireError(t, h.s.RetryPlayback(), nil)
	h.settle(t)
	painted = first
	h.tick(playback.Ready)
	if h.s.State().Playback.State != playback.Loading {
		t.Fatal("the previous engine's picture released the replacement")
	}
	requireError(t, h.s.SetVolume(.4), nil)
	painted = h.engine()
	h.tick(playback.Ready)
	if h.engine().snapshot.Volume != .4 || countKind(h.engine(), playback.Rate) != 1 || countKind(h.engine(), playback.Volume) != 2 {
		t.Fatal("startup repeated settings or lost the user's volume change")
	}
	if countKind(h.engine(), playback.Play) != 1 || h.s.State().WatchSequence != watch {
		t.Fatal("retry lost autoplay intent or created a second visit")
	}
	painted = nil
	h.now = h.now.Add(15 * time.Second)
	h.tick(playback.Playing)
	if h.s.State().Playback.State != playback.Playing {
		t.Fatal("first-picture timeout interrupted established playback")
	}
}

func TestTimeoutCancellationAndTerminalClose(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	old := h.engine()
	h.now = h.now.Add(10 * time.Second)
	h.s.Tick()
	if h.s.State().Playback.Error != playback.Timeout || old.closed != 1 {
		t.Fatal("readiness timeout")
	}
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if len(h.opener.inputs) != 2 || h.s.State().DesiredPlaying {
		t.Fatal("timeout retry startup intent")
	}
	x := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	if err := x.s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	x.settle(t)
	cancel()
	x.s.Tick()
	if x.s.State().Playback.Error != playback.Canceled || x.engine().closed != 1 || x.s.Engine() != nil {
		t.Fatal("cancel disposal")
	}
	requireError(t, x.s.Play(), playback.IsClosed)
	if err := h.s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.Close(); err != nil {
		t.Fatal(err)
	}
	if h.engine().closed != 1 || h.s.Engine() != nil || h.s.State().DesiredPlaying {
		t.Fatal("close lifetime")
	}
	for name, action := range map[string]func() error{
		"start": func() error { return h.s.Start(context.Background()) }, "select": func() error { return h.s.SelectPart("p1") }, "next": h.s.NextPart, "selection retry": h.s.RetrySelection, "playback retry": h.s.RetryPlayback, "play": h.s.Play, "pause": h.s.Pause, "toggle": h.s.Toggle, "seek": func() error { return h.s.Seek(0) }, "volume": func() error { return h.s.SetVolume(.5) }, "rate": func() error { return h.s.SetRate(1) }, "mute": h.s.ToggleMute,
	} {
		t.Run(name, func(t *testing.T) { requireError(t, action(), playback.IsClosed) })
	}
	h.s.Tick()
}

func TestActionAtFirstReadinessDoesNotDuplicatePendingPlay(t *testing.T) {
	for _, action := range []string{"play", "select-current"} {
		t.Run(action, func(t *testing.T) {
			h := newHarness(t)
			h.start(t)
			if err := h.s.Play(); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			h.engine().snapshot.State = playback.Ready
			h.now = h.now.Add(playback.PollInterval)
			var err error
			if action == "play" {
				err = h.s.Play()
			} else {
				err = h.s.SelectPart("p1")
			}
			if err != nil {
				t.Fatal(err)
			}
			if countKind(h.engine(), playback.Play) != 1 {
				t.Fatalf("first-ready action sent duplicate play: %v", h.engine().commands)
			}
		})
	}
}

func TestCompletionClearsRetryIntentButExplicitReplayPlays(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	if err := h.s.Play(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Ready)
	h.tick(playback.Ended)
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Ready)
	if h.s.State().DesiredPlaying || countKind(h.engine(), playback.Play) != 0 {
		t.Fatal("playback retry restored stale pre-completion intent")
	}
	if err := h.s.Play(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if countKind(h.engine(), playback.Play) != 1 {
		t.Fatal("explicit play did not request playback")
	}
}

// Keep command acceptance separate from engine consumption, as in the native
// adapter. Advancing the controller clock still sees the old engine snapshot.
func deferredPlaybackHarness(t *testing.T, playing bool) *harness {
	t.Helper()
	h := newHarness(t)
	h.start(t)
	t.Cleanup(func() { _ = h.s.Close() })
	h.tick(playback.Paused)
	if playing {
		if err := h.s.Play(); err != nil {
			t.Fatal(err)
		}
		h.settle(t)
		h.tick(playback.Playing)
	}
	h.engine().commands = nil
	h.engine().deferCommands = true
	return h
}

func TestPlaybackIntentWithDeferredCommands(t *testing.T) {
	for _, playing := range []bool{false, true} {
		for _, toggle := range []bool{false, true} {
			t.Run(fmt.Sprintf("playing=%v/toggle=%v", playing, toggle), func(t *testing.T) {
				h := deferredPlaybackHarness(t, playing)
				e := h.engine()
				initial := e.snapshot.State
				for i, intent := range []bool{!playing, !playing, playing, playing} {
					h.now = h.now.Add(playback.PollInterval)
					action := h.s.Pause
					if intent {
						action = h.s.Play
					}
					if toggle && i%2 == 0 {
						action = h.s.Toggle
					}
					if err := action(); err != nil {
						t.Fatal(err)
					}
					if h.s.State().DesiredPlaying != intent {
						t.Fatal("lost requested intent")
					}
				}
				want := []playback.Command{{Kind: playback.Play}, {Kind: playback.Pause}}
				if playing {
					want[0], want[1] = want[1], want[0]
				}
				if !reflect.DeepEqual(e.commands, want) {
					t.Errorf("accepted commands=%v, want %v", e.commands, want)
				}
				if e.snapshot.State != initial {
					t.Fatal("engine consumed commands before explicit drain")
				}
				for _, cmd := range e.pending {
					e.apply(cmd)
				}
				e.pending = nil
				h.tick(e.snapshot.State)
				state := h.s.State()
				if state.DesiredPlaying != playing || state.Playback.State != initial {
					t.Errorf("after consumption: desired=%v state=%v, want desired=%v state=%v", state.DesiredPlaying, state.Playback.State, playing, initial)
				}
				if e.closed != 0 || h.s.Engine() != e || len(h.opener.inputs) != 1 || state.Playback.Generation != 1 {
					t.Fatal("intent change disposed or reopened playback")
				}
			})
		}
	}
}

func TestOppositePlaybackIntentFailure(t *testing.T) {
	for _, playing := range []bool{false, true} {
		t.Run(fmt.Sprintf("playing=%v", playing), func(t *testing.T) {
			h := deferredPlaybackHarness(t, playing)
			e := h.engine()
			first, second := h.s.Play, h.s.Pause
			failKind := playback.Pause
			if playing {
				first, second, failKind = h.s.Pause, h.s.Play, playback.Play
			}
			if err := first(); err != nil {
				t.Fatal(err)
			}
			e.failKind, e.failErr = failKind, errors.New("private native failure")
			h.now = h.now.Add(playback.PollInterval)
			requireError(t, second(), playback.Media)
			state := h.s.State()
			if state.Playback.State != playback.Failed || state.Playback.Error != playback.Media || state.DesiredPlaying || h.s.Engine() != nil || e.closed != 1 {
				t.Fatal("opposite command failure did not clear intent and dispose", state)
			}
			if len(e.commands) != 2 || e.commands[1].Kind != failKind {
				t.Fatal(e.commands)
			}
			h.s.Tick()
			if err := h.s.Close(); err != nil {
				t.Fatal(err)
			}
			if e.closed != 1 || len(e.commands) != 2 {
				t.Fatal("failure cleanup repeated commands or disposal")
			}
		})
	}
}

type ctxKey struct{}

func TestExpiringResolutionIsReusedUntilMarginThenResolvedAgain(t *testing.T) {
	h := newHarness(t)
	one, refreshed := playback.Input{URL: "http://127.0.0.1:1/one"}, playback.Input{URL: "http://127.0.0.1:1/one-refreshed"}
	h.source.edit(func(src *fakeSource) { src.inputs["p1"], src.expires["p1"] = one, h.now.Add(10*time.Minute) })
	startCtx := context.WithValue(context.Background(), ctxKey{}, "start")
	if err := h.s.Start(startCtx); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if _, contexts := h.source.history(); contexts[len(contexts)-1].Value(ctxKey{}) != "start" {
		t.Fatal("Resolve did not inherit the session context")
	}
	h.tick(playback.Failed)
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if len(h.source.resolved) != 1 || !reflect.DeepEqual(h.opener.inputs[1], one) {
		t.Fatalf("unexpired input not reused: resolved=%v inputs=%v", h.source.resolved, h.opener.inputs)
	}

	// At exactly ExpiresAt-ResolutionMargin the cached input is no longer usable.
	h.now = h.source.expires["p1"].Add(-ResolutionMargin)
	h.source.edit(func(src *fakeSource) { src.inputs["p1"], src.expires["p1"] = refreshed, h.now.Add(10*time.Minute) })
	h.tick(playback.Failed)
	if err := h.s.RetryPlayback(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if len(h.source.resolved) != 2 || !reflect.DeepEqual(h.opener.inputs[2], refreshed) || h.s.State().PlaybackPart != "p1" {
		t.Fatalf("expired input not resolved again: resolved=%v inputs=%v", h.source.resolved, h.opener.inputs)
	}

	// A failed re-resolution keeps the current engine and becomes a selection retry.
	h.tick(playback.Ended)
	engines := len(h.opener.engines)
	h.now = h.source.expires["p1"]
	h.source.edit(func(src *fakeSource) { src.errors["p1"] = errors.New("private signed URL") })
	requireError(t, h.s.Play(), nil)
	h.settle(t)
	requireError(t, h.s.State().SelectionError, catalog.Unavailable)
	if len(h.opener.engines) != engines || h.engine().closed != 0 || h.s.State().SelectionError != catalog.Unavailable || h.s.State().PlaybackPart != "p1" {
		t.Fatal(h.s.State())
	}
	h.source.edit(func(src *fakeSource) { delete(src.errors, "p1") })
	h.source.edit(func(src *fakeSource) { src.expires["p1"] = h.now.Add(10 * time.Minute) })
	if err := h.s.RetrySelection(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	h.tick(playback.Ready)
	if len(h.opener.engines) != engines+1 || h.s.State().SelectionError != catalog.None || countKind(h.engine(), playback.Play) != 1 {
		t.Fatal("selection retry after failed re-resolution did not replay")
	}
}

func TestReplayResolutionExpiry(t *testing.T) {
	reselect := func(s *Session) error { return s.SelectPart("p2") }
	for _, action := range []struct {
		name   string
		state  playback.State
		replay func(*Session) error
	}{
		{"toggle-ended", playback.Ended, (*Session).Toggle},
		{"reselect-ended", playback.Ended, reselect},
		{"reselect-failed", playback.Failed, reselect},
	} {
		for _, timing := range []struct {
			name         string
			untilExpiry  time.Duration
			reuse, retry bool
		}{
			{"valid", ResolutionMargin + time.Nanosecond, true, false},
			{"at-margin", ResolutionMargin, false, false},
			{"expired", -time.Nanosecond, false, false},
			{"expired-retry", -time.Nanosecond, false, true},
		} {
			t.Run(action.name+"/"+timing.name, func(t *testing.T) {
				h := newHarness(t)
				h.start(t)
				expires := h.now.Add(10 * time.Minute)
				original := playback.Input{URL: "http://127.0.0.1:1/second"}
				fresh := playback.Input{URL: "http://127.0.0.1:1/second-refreshed"}
				h.source.edit(func(src *fakeSource) { src.inputs["p2"], src.expires["p2"] = original, expires })
				requireError(t, h.s.SelectPart("p2"), nil)
				h.settle(t)
				h.tick(playback.Ready)
				h.tick(action.state)
				old := h.s.Engine()
				h.now = expires.Add(-timing.untilExpiry)
				h.source.edit(func(src *fakeSource) {
					src.inputs["p2"], src.expires["p2"] = fresh, h.now.Add(10*time.Minute)
					if timing.retry {
						src.errors["p2"] = errors.New("refresh failed")
					}
				})
				requireError(t, action.replay(h.s), nil)
				h.settle(t)
				wantCalls := []catalog.PartID{"p1", "p2"}
				wantInput := original
				if !timing.reuse {
					wantCalls = append(wantCalls, "p2")
					wantInput = fresh
				}
				if timing.retry {
					state := h.s.State()
					requireError(t, state.SelectionError, catalog.Unavailable)
					if state.SelectedPart != "p2" || state.PlaybackPart != "p2" || h.s.Engine() != old || len(h.opener.inputs) != 2 {
						t.Fatal("failed refresh replaced playback", state, h.opener.inputs)
					}
					h.source.edit(func(src *fakeSource) { delete(src.errors, "p2") })
					requireError(t, h.s.RetrySelection(), nil)
					h.settle(t)
					wantCalls = append(wantCalls, "p2")
				}
				if calls, _ := h.source.history(); !slices.Equal(calls, wantCalls) {
					t.Fatalf("resolved %v, want %v", calls, wantCalls)
				}
				if inputs := h.opener.inputs; len(inputs) != 3 || !reflect.DeepEqual(inputs[2], wantInput) {
					t.Fatalf("opened %v, want replay with %v", inputs, wantInput)
				}
				state := h.s.State()
				if state.SelectedPart != "p2" || state.PlaybackPart != "p2" || !state.DesiredPlaying || state.SelectionError != catalog.None {
					t.Fatal("lost replay target or intent", state)
				}
				h.tick(playback.Ready)
				if countKind(h.engine(), playback.Play) != 1 {
					t.Fatal("expected one play on ready", h.engine().commands)
				}
			})
		}
	}
}

func TestResolutionAlreadyInsideMarginIsRejectedWithoutOpening(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	old := h.engine()
	h.source.edit(func(src *fakeSource) { src.expires["p2"] = h.now.Add(ResolutionMargin) })
	requireError(t, h.s.SelectPart("p2"), nil)
	h.settle(t)
	requireError(t, h.s.State().SelectionError, catalog.Unavailable)
	if len(h.opener.engines) != 1 || old.closed != 0 || h.s.State().PlaybackPart != "p1" || h.s.State().SelectionError != catalog.Unavailable {
		t.Fatal(h.s.State())
	}
	h.source.edit(func(src *fakeSource) { src.expires["p2"] = h.now.Add(ResolutionMargin + time.Nanosecond) })
	if err := h.s.RetrySelection(); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if h.s.State().PlaybackPart != "p2" || old.closed != 1 {
		t.Fatal(h.s.State())
	}
}

func TestStartPassesContextToDetailAndResolve(t *testing.T) {
	h := newHarness(t)
	ctx := context.WithValue(context.Background(), ctxKey{}, "session")
	requireError(t, h.s.Start(nil), playback.Invalid)
	if err := h.s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	calls, contexts := h.source.history()
	if len(calls) != 1 || len(contexts) != 2 {
		t.Fatal("missing detail/resolve calls", calls, len(contexts))
	}
	for _, got := range contexts {
		if got.Value(ctxKey{}) != "session" {
			t.Fatal("source did not inherit Start values")
		}
		if deadline, ok := got.Deadline(); !ok || deadline.After(time.Now().Add(10*time.Second)) {
			t.Fatal("source request lacked its ten-second deadline")
		}
	}
	if h.opener.contexts[0].Err() != nil || h.opener.contexts[0].Value(ctxKey{}) != "session" {
		t.Fatal("request cleanup canceled or replaced the engine lifetime")
	}
}

func TestExpiredPlaybackRetryKeepsPendingSelectionOfAnotherPart(t *testing.T) {
	for _, reresolveFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("reresolveFails=%v", reresolveFails), func(t *testing.T) {
			h := newHarness(t)
			h.source.edit(func(src *fakeSource) { src.expires["p1"] = h.now.Add(10 * time.Minute) })
			h.start(t)
			if err := h.s.Play(); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			h.tick(playback.Ready)
			h.tick(playback.Playing)
			h.source.edit(func(src *fakeSource) { src.errors["p2"] = errors.New("private p2 failure") })
			requireError(t, h.s.SelectPart("p2"), nil)
			h.settle(t)
			requireError(t, h.s.State().SelectionError, catalog.Unavailable)
			h.tick(playback.Failed)
			h.now = h.now.Add(20 * time.Minute)
			h.source.edit(func(src *fakeSource) { src.expires["p1"] = h.now.Add(10 * time.Minute) })
			engines := len(h.opener.engines)
			if reresolveFails {
				h.source.edit(func(src *fakeSource) { src.errors["p1"] = errors.New("private p1 failure") })
				requireError(t, h.s.RetryPlayback(), nil)
				h.settle(t)
				requireError(t, h.s.State().PlaybackRetryError, catalog.Unavailable)
				if len(h.opener.engines) != engines {
					t.Fatal("failed re-resolution opened media")
				}
			} else {
				if err := h.s.RetryPlayback(); err != nil {
					t.Fatal(err)
				}
				h.settle(t)
				if len(h.opener.engines) != engines+1 || h.s.State().PlaybackPart != "p1" {
					t.Fatal("expired playback was not resolved again")
				}
			}
			state := h.s.State()
			if state.SelectedPart != "p2" || state.SelectionError != catalog.Unavailable || h.s.selectionRetry != "p2" {
				t.Fatalf("pending p2 selection changed: %+v retry=%q", state, h.s.selectionRetry)
			}
			h.source.edit(func(src *fakeSource) { delete(src.errors, "p2") })
			if err := h.s.RetrySelection(); err != nil {
				t.Fatal(err)
			}
			h.settle(t)
			if h.s.State().PlaybackPart != "p2" || h.s.State().SelectionError != catalog.None {
				t.Fatal(h.s.State())
			}
		})
	}
}
