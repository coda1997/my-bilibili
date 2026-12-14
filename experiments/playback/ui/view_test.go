package ui

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

type testEngine struct {
	state    playback.State
	commands []playback.Command
	closed   bool
	closes   int
	sample   *playback.Snapshot
}

func (e *testEngine) Snapshot() playback.Snapshot {
	if e.sample != nil {
		return *e.sample
	}
	return playback.Snapshot{State: e.state, Duration: 8 * time.Second, Rate: 1, Volume: 1}
}
func (e *testEngine) Command(c playback.Command) error {
	e.commands = append(e.commands, c)
	return nil
}
func (e *testEngine) Close() error { e.closed = true; e.closes++; return nil }

type testOpener struct{ engine *testEngine }

func (o testOpener) Open(context.Context, playback.Input) (playback.Engine, error) {
	return o.engine, nil
}

func TestHeadlessChineseCommandsAndStates(t *testing.T) {
	now := time.Unix(1, 0)
	e := &testEngine{state: playback.Loading}
	v := &View{Controller: playback.New(testOpener{e}, func() time.Time { return now }), Sources: []Source{{"local", "Local fixture", playback.Input{FilePath: "synthetic.mp4"}}}}
	defer v.Close()
	tt := gui.NewTester(v.Render, 720, 780)
	if err := tt.Click("Chinese input (injected, not IME)"); err != nil {
		t.Fatal(err)
	}
	tt.Type("哔哩哔哩 测试")
	if v.Text != "哔哩哔哩 测试" {
		t.Fatalf("Chinese insertion failed: %q", v.Text)
	}
	if err := tt.Click("Local fixture"); err != nil {
		t.Fatal(err)
	}
	if v.Controller.Snapshot().State != playback.Loading {
		t.Fatal("loading not observable")
	}
	v.open(playback.Input{})
	v.Controller.Tick()
	if !v.Controller.Active() || e.closed {
		t.Fatal("invalid view input canceled current session")
	}
	for _, label := range []string{"Play", "Pause", "Seek 3s", "Volume 25%", "Rate 1.5x"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.commands) != 5 || e.commands[0].Kind != playback.Play || e.commands[2].Position != 3*time.Second {
		t.Fatal("control command delivery")
	}
	e.state = playback.Failed
	now = now.Add(time.Second)
	tt.Advance(playback.PollInterval)
	if v.Controller.Snapshot().Error != playback.Media || !e.closed {
		t.Fatal("error not presented/cleaned")
	}
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	if v.lastError != playback.IsClosed {
		t.Fatal("closed command not visible")
	}
}

func TestHeadlessCancelAndQuit(t *testing.T) {
	e := &testEngine{state: playback.Loading}
	quit := false
	v := &View{Controller: playback.New(testOpener{e}, nil), Sources: []Source{{"local", "Local fixture", playback.Input{FilePath: "a"}}}, Quit: func() { quit = true }}
	tt := gui.NewTester(v.Render, 720, 780)
	if err := tt.Click("Local fixture"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if v.Controller.Snapshot().Error != playback.Canceled || !e.closed {
		t.Fatal("cancel failed")
	}
	if err := tt.Click("Quit lab"); err != nil {
		t.Fatal(err)
	}
	if !quit || v.Controller.Active() {
		t.Fatal("quit failed")
	}
}

func access(t *testing.T, tt *gui.Tester, label string, disabled bool) gui.AccessInfo {
	t.Helper()
	a, ok := tt.AccessNamed(label)
	if !ok || a.Disabled != disabled {
		t.Fatalf("%q accessible=%t disabled=%t want=%t", label, ok, a.Disabled, disabled)
	}
	return a
}

func click(t *testing.T, tt *gui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitProbeWarningPreservesDefault(t *testing.T) {
	for _, warning := range []string{"", "EXPERIMENTAL replacement fixture probe"} {
		v := &View{Controller: playback.New(testOpener{&testEngine{}}, nil), Warning: warning}
		tt := gui.NewTester(v.Render, 760, 1200)
		label := warning
		if label == "" {
			label = ProvisionalWarning
		}
		access(t, tt, label, false)
		v.Close()
	}
}

func TestSampledTransportInteractionsAndNoFeedback(t *testing.T) {
	now := time.Unix(1, 0)
	sample := playback.Snapshot{State: playback.Ready, Duration: 8 * time.Second, Position: time.Second, Volume: .5, Rate: 1}
	e := &testEngine{sample: &sample}
	v := &View{Controller: playback.New(testOpener{e}, func() time.Time { return now })}
	v.open(playback.Input{FilePath: "synthetic.mp4"})
	defer v.Close()
	tt := gui.NewTester(v.Render, 760, 1200)
	access(t, tt, ProvisionalWarning, false)
	a := access(t, tt, "Seek position (seconds)", false)
	if a.Now != 1 || a.Max != 8 || a.Min != 0 {
		t.Fatalf("seek is not sampled in seconds: %+v", a)
	}
	click(t, tt, "Seek position (seconds)")
	if len(e.commands) != 1 || e.commands[0] != (playback.Command{Kind: playback.Seek, Position: 4 * time.Second}) {
		t.Fatalf("midpoint click did not seek4s: %+v", e.commands)
	}
	tt.Key(0, gui.KeyPageUp)
	if len(e.commands) != 2 || e.commands[1] != (playback.Command{Kind: playback.Seek, Position: 1750 * time.Millisecond}) {
		t.Fatalf("seek page increment did not snap one tenth of the duration from the sample: %+v", e.commands)
	}
	tt.Key(0, gui.KeyEnd)
	if len(e.commands) == 0 || e.commands[len(e.commands)-1] != (playback.Command{Kind: playback.Seek, Position: 8 * time.Second}) {
		t.Fatalf("seek did not clamp at duration: %+v", e.commands)
	}
	if v.Controller.Snapshot().Position != time.Second {
		t.Fatal("command echoed into sampled position")
	}
	click(t, tt, "Playback volume")
	tt.Key(0, gui.KeyHome)
	tt.Key(0, gui.KeyRight)
	last := e.commands[len(e.commands)-1]
	if last.Kind != playback.Volume || last.Value <= 0 || last.Value >= 1 {
		t.Fatalf("continuous volume interaction missing: %+v", last)
	}
	for i, label := range []string{"0.5x", "1x", "2x"} {
		click(t, tt, label)
		last = e.commands[len(e.commands)-1]
		if last.Kind != playback.Rate || last.Value != []float64{.5, 1, 2}[i] {
			t.Fatalf("preset %s: %+v", label, last)
		}
	}
	count := len(e.commands)
	sample.Position, sample.Volume, sample.Rate = 2500*time.Millisecond, .75, .5
	now = now.Add(time.Second)
	tt.Advance(playback.PollInterval)
	tt.Frame()
	if len(e.commands) != count || access(t, tt, "Seek position (seconds)", false).Now != 2.5 || access(t, tt, "Playback volume", false).Now != .75 {
		t.Fatal("sample update did not update controls or replayed a command")
	}
}

func TestRetainedSurfaceAndDiagnosticsFollowPollAndReplacement(t *testing.T) {
	now := time.Unix(1, 0)
	controller := playback.New(openFunc(func(context.Context, playback.Input) (playback.Engine, error) {
		return &testEngine{state: playback.Paused}, nil
	}), func() time.Time { return now })
	view := &View{Controller: controller}
	defer view.Close()
	var mounted []playback.Engine
	var unmounted, resources int
	view.Surface = func(_ *gui.Context, engine playback.Engine) {
		mounted = append(mounted, engine)
		gui.OnCleanup(func() { unmounted++ })
	}
	tester := gui.NewTester(func() {
		view.Render()
		view.Diagnostic("resources", func() any { return resources })
	}, 760, 840)
	defer tester.Close()
	input := playback.Input{FilePath: "synthetic.mp4"}
	view.open(input)
	tester.Frame()
	first := controller.Engine()
	resources++
	now = now.Add(playback.PollInterval)
	tester.Advance(playback.PollInterval)
	if !tester.HasExactText("resources 1") || !tester.HasText(`"owned":true`) || !tester.HasText(`"window_hidden":false`) {
		t.Fatal("unchanged paused sample stranded diagnostic updates")
	}
	tester.SetWindowHidden(true)
	if !tester.HasText(`"window_hidden":true`) {
		t.Fatal("hidden state not observable")
	}
	tester.SetWindowHidden(false)
	if len(mounted) != 1 || mounted[0] != first || unmounted != 0 {
		t.Fatal("poll or visibility change remounted the surface")
	}
	view.open(input)
	tester.Frame()
	if len(mounted) != 2 || mounted[1] != controller.Engine() || mounted[1] == first || unmounted != 1 {
		t.Fatal("replacement did not release and replace its surface")
	}
	view.Close()
	tester.Frame()
	resources++
	tester.Advance(playback.PollInterval * 2)
	if unmounted != 2 || !tester.HasText(`"owned":false`) || !tester.HasExactText("resources 1") {
		t.Fatal("closed view retained a surface or poll timer")
	}
	if len(tester.Untracked()) != 0 || len(tester.OwnedWrites()) != 0 {
		t.Fatalf("invalid reactive access: reads=%v writes=%v", tester.Untracked(), tester.OwnedWrites())
	}
}

func TestVolumeKeyboardPlanFollowsSampledValues(t *testing.T) {
	now := time.Unix(1, 0)
	sample := playback.Snapshot{State: playback.Paused, Volume: 1, Rate: 1}
	engine := &testEngine{sample: &sample}
	view := &View{Controller: playback.New(testOpener{engine}, func() time.Time { return now })}
	view.open(playback.Input{FilePath: "synthetic.mp4"})
	defer view.Close()
	tester := gui.NewTester(view.Render, 760, 840)
	defer tester.Close()
	if err := tester.Focus("Playback volume"); err != nil {
		t.Fatal(err)
	}
	for index, key := range []gui.Key{gui.KeyHome, gui.KeyPageUp, gui.KeyPageUp, gui.KeyPageUp, gui.KeyPageUp, gui.KeyPageUp, gui.KeyLeft} {
		tester.Key(0, key)
		want := []float64{0, .1, .2, .3, .4, .5, .49}[index]
		if len(engine.commands) != index+1 || engine.commands[index].Kind != playback.Volume || math.Abs(engine.commands[index].Value-want) > 1e-9 {
			t.Fatalf("volume key %d: want %v, commands=%+v", index, want, engine.commands)
		}
		sample.Volume = engine.commands[index].Value
		now = now.Add(playback.PollInterval)
		tester.Advance(playback.PollInterval)
	}
}

func TestTransportDisabledStates(t *testing.T) {
	for _, state := range []playback.State{playback.Idle, playback.Loading, playback.Ready, playback.Paused, playback.Playing, playback.Ended, playback.Failed, playback.Closed} {
		for _, duration := range []time.Duration{0, -time.Second, 8 * time.Second} {
			t.Run(string(state)+"/"+duration.String(), func(t *testing.T) {
				e := &testEngine{sample: &playback.Snapshot{State: state, Duration: duration, Volume: 1, Rate: 1}}
				v := &View{Controller: playback.New(testOpener{e}, nil)}
				if state != playback.Idle && state != playback.Closed {
					v.open(playback.Input{FilePath: "a"})
				}
				defer v.Close()
				tt := gui.NewTester(v.Render, 760, 1200)
				usable := state == playback.Ready || state == playback.Paused || state == playback.Playing || state == playback.Ended
				seekDisabled := !usable || duration <= 0
				access(t, tt, "Seek position (seconds)", seekDisabled)
				access(t, tt, "Playback volume", !usable)
				for _, label := range []string{"0.5x", "1x", "2x"} {
					access(t, tt, label, !usable)
					if !usable {
						_ = tt.Click(label)
					}
				}
				if seekDisabled {
					_ = tt.Click("Seek position (seconds)")
					tt.Key(0, gui.KeyEnd)
				}
				if !usable {
					_ = tt.Click("Playback volume")
					tt.Key(0, gui.KeyHome)
				}
				if len(e.commands) != 0 {
					t.Fatalf("disabled controls emitted %+v", e.commands)
				}
			})
		}
	}
}

func TestHeldSlidersDoNotReplayOnNativeSampleChanges(t *testing.T) {
	for _, label := range []string{"Seek position (seconds)", "Playback volume"} {
		t.Run(label, func(t *testing.T) {
			now := time.Unix(1, 0)
			sample := playback.Snapshot{State: playback.Paused, Duration: 8 * time.Second, Position: time.Second, Volume: .2, Rate: 1}
			e := &testEngine{sample: &sample}
			v := &View{Controller: playback.New(testOpener{e}, func() time.Time { return now })}
			v.open(playback.Input{FilePath: "synthetic.mp4"})
			defer v.Close()
			tt := gui.NewTester(v.Render, 760, 1200)
			r, ok := tt.Find(label)
			if !ok {
				t.Fatal("slider missing")
			}
			tt.Press(r.Center(), 0)
			if len(e.commands) != 1 {
				t.Fatalf("held gesture emitted %d commands", len(e.commands))
			}
			sample.Position, sample.Volume = 2*time.Second, .8
			now = now.Add(time.Second)
			tt.Advance(playback.PollInterval)
			tt.Frame()
			if len(e.commands) != 1 || v.Controller.Snapshot().Position != sample.Position {
				t.Fatal("held sample update replayed a command or hid native state")
			}
			tt.Release(r.Center())
			tt.Frame()
			want := 2.0
			if label == "Playback volume" {
				want = .8
			}
			if a := access(t, tt, label, false); a.Now != want || len(e.commands) != 1 {
				t.Fatalf("release did not restore sampled control: %+v commands=%+v", a, e.commands)
			}
		})
	}
}

func TestCapturedSlidersOutsideBoundsDoNotReplay(t *testing.T) {
	for _, label := range []string{"Seek position (seconds)", "Playback volume"} {
		for _, releaseOutside := range []bool{false, true} {
			name := label + "/release-inside"
			if releaseOutside {
				name = label + "/release-outside"
			}
			t.Run(name, func(t *testing.T) {
				now := time.Unix(1, 0)
				sample := playback.Snapshot{State: playback.Paused, Duration: 8 * time.Second, Position: time.Second, Volume: .2, Rate: 1}
				e := &testEngine{sample: &sample}
				v := &View{Controller: playback.New(testOpener{e}, func() time.Time { return now })}
				v.open(playback.Input{FilePath: "synthetic.mp4"})
				defer v.Close()
				tt := gui.NewTester(v.Render, 760, 1200)
				r, ok := tt.Find(label)
				if !ok {
					t.Fatal("slider missing")
				}
				inside, outside := r.Center(), gui.Point{X: r.Center().X, Y: r.Y + r.H + 25}
				tt.Press(inside, 0)
				tt.MoveTo(outside)
				if len(e.commands) != 1 {
					t.Fatalf("vertical departure replayed commands: %d", len(e.commands))
				}
				sample.Position, sample.Volume = 2*time.Second, .8
				now = now.Add(time.Second)
				tt.Advance(playback.PollInterval)
				tt.Frame()
				held := 4.0
				if label == "Playback volume" {
					held = .5
				}
				if a := access(t, tt, label, false); a.Now != held || len(e.commands) != 1 || v.Controller.Snapshot().Position != sample.Position {
					t.Fatalf("outside held sample replayed or hid native state: %+v commands=%d", a, len(e.commands))
				}
				tt.MoveTo(inside)
				tt.Frame()
				if len(e.commands) != 1 {
					t.Fatal("re-entry replayed stationary gesture")
				}
				if releaseOutside {
					tt.MoveTo(outside)
					tt.Release(outside)
				} else {
					tt.Release(inside)
				}
				tt.Frame()
				want := 2.0
				if label == "Playback volume" {
					want = .8
				}
				if a := access(t, tt, label, false); a.Now != want || len(e.commands) != 1 {
					t.Fatalf("release did not restore native sample: %+v commands=%d", a, len(e.commands))
				}
			})
		}
	}
}

func TestCapturedSlidersDisableAndReplacement(t *testing.T) {
	for _, label := range []string{"Seek position (seconds)", "Playback volume"} {
		t.Run(label, func(t *testing.T) {
			now := time.Unix(1, 0)
			sample := playback.Snapshot{State: playback.Paused, Duration: 8 * time.Second, Position: time.Second, Volume: .2, Rate: 1}
			e := &testEngine{sample: &sample}
			v := &View{Controller: playback.New(testOpener{e}, func() time.Time { return now })}
			v.open(playback.Input{FilePath: "synthetic.mp4"})
			defer v.Close()
			tt := gui.NewTester(v.Render, 760, 1200)
			r, ok := tt.Find(label)
			if !ok {
				t.Fatal("slider missing")
			}
			outside := gui.Point{X: r.Center().X, Y: r.Y + r.H + 25}
			tt.Press(r.Center(), 0)
			tt.MoveTo(outside)
			count := len(e.commands)
			generation := v.Controller.Snapshot().Generation
			v.Close()
			tt.Frame()
			tt.Frame()
			access(t, tt, label, true)
			tt.Release(outside)
			if len(e.commands) != count || v.seekUI.pressed || v.volumeUI.pressed {
				t.Fatal("disabled captured slider retained interaction or emitted command")
			}
			sample.Position, sample.Volume = 3*time.Second, .7
			v.open(playback.Input{FilePath: "replacement.mp4"})
			now = now.Add(time.Second)
			tt.Frame()
			want := 3.0
			if label == "Playback volume" {
				want = .7
			}
			if a := access(t, tt, label, false); a.Now != want || len(e.commands) != count || v.Controller.Snapshot().Generation <= generation {
				t.Fatalf("replacement did not show new generation sample: %+v commands=%d", a, len(e.commands))
			}
		})
	}
}

func TestDurationCorrectionRetiresCapturedSeek(t *testing.T) {
	const label = "Seek position (seconds)"
	now := time.Unix(1, 0)
	sample := playback.Snapshot{State: playback.Playing, Duration: 8 * time.Second, Position: time.Second, Volume: 1, Rate: 1}
	engine := &testEngine{sample: &sample}
	view := &View{Controller: playback.New(testOpener{engine}, func() time.Time { return now })}
	view.open(playback.Input{FilePath: "synthetic.mp4"})
	defer view.Close()
	tester := gui.NewTester(view.Render, 760, 840)
	defer tester.Close()
	generation := view.Controller.Snapshot().Generation
	bounds := access(t, tester, label, false).Bounds
	point := bounds.Center()
	tester.Press(point, 0)
	if len(engine.commands) != 1 || engine.commands[0] != (playback.Command{Kind: playback.Seek, Position: 4 * time.Second}) {
		t.Fatalf("expected a midpoint seek, got %+v", engine.commands)
	}
	sample.Duration, sample.Position = 6*time.Second, 2*time.Second
	now = now.Add(playback.PollInterval)
	tester.Advance(playback.PollInterval)
	point.X += bounds.W / 4
	tester.MoveTo(point)
	tester.Release(point)
	if slider := access(t, tester, label, false); slider.Max != 6 || slider.Now != 2 || len(engine.commands) != 1 {
		t.Fatalf("duration correction kept the old gesture: max=%v position=%v commands=%+v", slider.Max, slider.Now, engine.commands)
	}
	sample.Position = 3 * time.Second
	now = now.Add(playback.PollInterval)
	tester.Advance(playback.PollInterval)
	if slider := access(t, tester, label, false); slider.Now != 3 || len(engine.commands) != 1 || view.Controller.Snapshot().Generation != generation {
		t.Fatalf("seek stopped following samples: position=%v commands=%+v", slider.Now, engine.commands)
	}
}

func TestCapturedSlidersDoNotControlAReplacement(t *testing.T) {
	for _, label := range []string{"Seek position (seconds)", "Playback volume"} {
		t.Run(label, func(t *testing.T) {
			controller := playback.New(openFunc(func(context.Context, playback.Input) (playback.Engine, error) {
				return &testEngine{state: playback.Paused}, nil
			}), nil)
			view := &View{Controller: controller}
			view.open(playback.Input{FilePath: "synthetic.mp4"})
			defer view.Close()
			tester := gui.NewTester(view.Render, 760, 840)
			defer tester.Close()
			bounds := access(t, tester, label, false).Bounds
			tester.Press(bounds.Center(), 0)
			if len(controller.Engine().(*testEngine).commands) != 1 {
				t.Fatal("slider was not held")
			}
			view.open(playback.Input{FilePath: "replacement.mp4"})
			tester.Frame()
			point := bounds.Center()
			point.X += bounds.W / 4
			tester.MoveTo(point)
			tester.Release(point)
			if got := controller.Engine().(*testEngine).commands; len(got) != 0 {
				t.Fatalf("stale gesture sent commands to the replacement: %+v", got)
			}
		})
	}
}

func TestSliderSampleResetsOnNewGeneration(t *testing.T) {
	s := sliderState{value: gui.NewSignal(4.0), generation: 1, pressed: true}
	s.sample(1, 2)
	if s.value.Peek() != 4 {
		t.Fatal("held sample overwrote interaction")
	}
	s.sample(2, 3)
	if s.value.Peek() != 3 || s.generation != 2 || s.pressed {
		t.Fatal("new generation retained prior slider value")
	}
}

type openFunc func(context.Context, playback.Input) (playback.Engine, error)

func (f openFunc) Open(ctx context.Context, in playback.Input) (playback.Engine, error) {
	return f(ctx, in)
}

func TestRetryCopiesValidInputPreservesUnsupportedAndIgnoresInvalid(t *testing.T) {
	for _, in := range []playback.Input{
		{URL: "http://127.0.0.1:1234/protected", Headers: map[string]string{"X-Test": "original"}},
		{URL: "http://127.0.0.1:1234/video", AudioURL: "http://127.0.0.1:1234/audio"},
	} {
		t.Run(in.URL, func(t *testing.T) {
			var inputs []playback.Input
			v := &View{Controller: playback.New(openFunc(func(_ context.Context, got playback.Input) (playback.Engine, error) {
				inputs = append(inputs, got)
				return nil, playback.Unsupported
			}), nil)}
			defer v.Close()
			tt := gui.NewTester(v.Render, 760, 1200)
			access(t, tt, "Retry last input", true)
			v.retry()
			v.open(in)
			first := inputs[0]
			if in.Headers != nil {
				in.Headers["X-Test"] = "mutated"
			}
			v.open(playback.Input{})
			tt.Frame()
			generation := v.Controller.Snapshot().Generation
			access(t, tt, "Retry last input", false)
			click(t, tt, "Retry last input")
			if len(inputs) != 2 || !reflect.DeepEqual(inputs[1], first) || v.Controller.Snapshot().Generation <= generation || v.lastError != playback.Unsupported {
				t.Fatalf("retry lost valid unsupported input: %+v", inputs)
			}
		})
	}
}

func TestRetryLifecycleFailureRecoveryCloseAndEnded(t *testing.T) {
	now := time.Unix(1, 0)
	var engines []*testEngine
	var contexts []context.Context
	v := &View{Controller: playback.New(openFunc(func(ctx context.Context, _ playback.Input) (playback.Engine, error) {
		contexts = append(contexts, ctx)
		e := &testEngine{state: playback.Ready}
		engines = append(engines, e)
		if len(engines) == 1 {
			return e, playback.Media
		}
		return e, nil
	}), func() time.Time { return now })}
	defer v.Close()
	tt := gui.NewTester(v.Render, 760, 1200)
	v.open(playback.Input{FilePath: "synthetic.mp4"})
	tt.Frame()
	if !engines[0].closed || contexts[0].Err() == nil {
		t.Fatal("failed opener left owned engine/context")
	}
	generation := v.Controller.Snapshot().Generation
	click(t, tt, "Retry last input")
	if v.lastError != playback.NoError || v.Controller.Snapshot().Generation <= generation || !v.Controller.Active() {
		t.Fatal("explicit retry did not recover fake failure")
	}
	v.open(playback.Input{})
	if contexts[1].Err() != nil || engines[1].closed {
		t.Fatal("invalid input canceled active retry")
	}
	v.Controller.Tick()
	click(t, tt, "Retry last input")
	if !engines[1].closed || contexts[1].Err() == nil || engines[1].closes != 1 || v.lastError != playback.NoError {
		t.Fatal("replacement retry did not dispose/reset control error")
	}
	v.Close()
	generation = v.Controller.Snapshot().Generation
	tt.Frame()
	click(t, tt, "Retry last input")
	if v.Controller.Snapshot().Generation <= generation || !v.Controller.Active() || v.lastError != playback.NoError {
		t.Fatal("close erased retry input")
	}
	engines[len(engines)-1].state = playback.Ended
	now = now.Add(time.Second)
	tt.Advance(playback.PollInterval)
	if v.Controller.Snapshot().State != playback.Ended {
		t.Fatal("ended state not observed before retry")
	}
	generation = v.Controller.Snapshot().Generation
	click(t, tt, "Retry last input")
	if v.Controller.Snapshot().Generation <= generation {
		t.Fatal("ended retry did not start a new generation")
	}
}

func TestRetryDisabledDuringLoadingAndDesktopScroll(t *testing.T) {
	e := &testEngine{state: playback.Loading}
	v := &View{Controller: playback.New(testOpener{e}, nil)}
	v.open(playback.Input{FilePath: "a"})
	defer v.Close()
	tt := gui.NewTester(v.Render, 760, 840)
	access(t, tt, "Retry last input", true)
	generation := v.Controller.Snapshot().Generation
	v.retry()
	if e.closed || v.Controller.Snapshot().Generation != generation {
		t.Fatal("loading retry replaced ownership")
	}
	// The warning is visible initially; the lower controls remain reachable.
	if a := access(t, tt, ProvisionalWarning, false); a.Offscreen || a.Bounds.Y < 0 || a.Bounds.Y >= 840 {
		t.Fatal("provisional warning is not initially visible")
	}
	click(t, tt, "Close media")
	if v.Controller.Active() {
		t.Fatal("close control not usable in desktop scroll view")
	}
}
