package mpv

import (
	"context"
	"reflect"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"my-bilibili/internal/playback"
)

type queuedNativeCommand struct {
	id   uint64
	args []string
}

// The real adapter owns the queue and native loop. Only native replies and
// property observations are controlled, so a held reply models a slow consumer.
func seekController(t *testing.T) (*playback.Controller, *engine, *fakeNative, <-chan queuedNativeCommand) {
	t.Helper()
	return seekControllerWithNative(t, nil)
}

func seekControllerWithNative(t *testing.T, configure func(*fakeNative)) (*playback.Controller, *engine, *fakeNative, <-chan queuedNativeCommand) {
	t.Helper()
	f := fake()
	tracks := trackNode(true, false, false)
	f.a.getProperty = func(_ uintptr, name string, _ int32, p unsafe.Pointer) int32 {
		if name == "pause" {
			*(*int32)(p) = 1
			return 0
		}
		*(*nodeValue)(p) = tracks.root
		return 0
	}
	if configure != nil {
		configure(f)
	}
	sent := make(chan queuedNativeCommand, 40)
	command := f.a.command
	f.a.command = func(core uintptr, id uint64, p unsafe.Pointer) int32 {
		args := commandArgs(p)
		result := command(core, id, p)
		if len(args) == 3 && (args[0] == "seek" || args[0] == "set" && args[1] != "vid") {
			sent <- queuedNativeCommand{id, args}
		}
		return result
	}
	c := playback.New(Opener{loader: func(string) (*nativeAPI, error) { return f.a, nil }}, nil)
	if err := c.Open(context.Background(), playback.Input{FilePath: "synthetic.mp4"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		runtime.KeepAlive(tracks)
	})
	e := c.Engine().(*engine)
	select {
	case <-f.sent:
	case <-time.After(time.Second):
		t.Fatal("load was not sent")
	}
	duration := float64(600)
	p := property{Format: 5, Data: unsafe.Pointer(&duration)}
	f.events <- &event{ID: 5, Reply: 1}
	f.events <- &event{ID: 8}
	f.events <- &event{ID: 22, Reply: 2, Data: unsafe.Pointer(&p)}
	await(t, func() bool { c.Tick(); return c.Snapshot().State == playback.Ready })
	return c, e, f, sent
}

func receiveQueuedCommand(t *testing.T, sent <-chan queuedNativeCommand, want []string) queuedNativeCommand {
	t.Helper()
	select {
	case got := <-sent:
		if !reflect.DeepEqual(got.args, want) {
			t.Fatalf("native command = %v, want %v", got.args, want)
		}
		return got
	case <-time.After(time.Second):
		t.Fatalf("native command not sent: %v", want)
		return queuedNativeCommand{}
	}
}

func TestSeekBurstKeepsControllerAndLatestPosition(t *testing.T) {
	c, e, f, sent := seekController(t)
	generation := c.Snapshot().Generation
	if err := c.Command(playback.Command{Kind: playback.Seek, Position: time.Second, SeekID: 1}); err != nil {
		t.Fatal(err)
	}
	pending := receiveQueuedCommand(t, sent, []string{"seek", "1.000000000", "absolute+exact"})
	// Each burst arrives while an actual native command reply is held. The
	// first already-sent target must remain intact while unsent targets merge.
	for _, burst := range []struct {
		start, end int
		want       string
	}{{2, 101, "101.000000000"}, {102, 202, "202.000000000"}} {
		for i := burst.start; i <= burst.end; i++ {
			if err := c.Command(playback.Command{Kind: playback.Seek, Position: time.Duration(i) * time.Second, SeekID: uint64(i)}); err != nil {
				t.Fatalf("seek %d: %v; controller=%+v active=%v owned=%+v", i, err, c.Snapshot(), c.Active(), Owned())
			}
		}
		if c.Engine() != e || c.Snapshot().Generation != generation || !c.Active() {
			t.Fatal("seek burst replaced or disposed the engine", c.Snapshot())
		}
		select {
		case got := <-sent:
			t.Fatal("command overtook pending reply", got)
		default:
		}
		f.events <- &event{ID: 5, Reply: pending.id}
		pending = receiveQueuedCommand(t, sent, []string{"seek", burst.want, "absolute+exact"})
	}
	// A following control proves the reply was handled, but neither it nor
	// the reply can relabel a position observed before the reply.
	if err := c.Command(playback.Command{Kind: playback.Pause}); err != nil {
		t.Fatal(err)
	}
	position := func(seconds float64) {
		p := property{Format: 5, Data: unsafe.Pointer(&seconds)}
		f.events <- &event{ID: 22, Reply: 1, Data: unsafe.Pointer(&p)}
	}
	position(201.875)
	f.events <- &event{ID: 5, Reply: pending.id}
	pause := receiveQueuedCommand(t, sent, []string{"set", "pause", "yes"})
	if got := e.Snapshot(); got.SeekID != 101 || got.Position != 201875*time.Millisecond {
		t.Fatal("reply confirmed a pre-reply position", got)
	}
	f.events <- &event{ID: 5, Reply: pause.id}
	position(202)
	await(t, func() bool { c.Tick(); return c.Snapshot().Position == 202*time.Second })
	if c.Snapshot().SeekID != 202 {
		t.Fatal("position did not confirm the last coalesced seek", c.Snapshot())
	}
	if c.Engine() != e || c.Snapshot().Generation != generation || c.Snapshot().Error != playback.NoError {
		t.Fatal("final target did not preserve the live engine", c.Snapshot())
	}
	if err := c.Close(); err != nil || Owned() != (Resources{}) {
		t.Fatal("close retained ownership", err, Owned())
	}
	if e.Command(playback.Command{Kind: playback.Seek, Position: time.Second}) != playback.IsClosed {
		t.Fatal("closed engine accepted Seek")
	}
}

func TestSeekQueuePreservesControlBarriers(t *testing.T) {
	c, _, f, sent := seekController(t)
	if err := c.Command(playback.Command{Kind: playback.Seek, Position: time.Second}); err != nil {
		t.Fatal(err)
	}
	pending := receiveQueuedCommand(t, sent, []string{"seek", "1.000000000", "absolute+exact"})
	controls := []playback.Command{
		{Kind: playback.Pause}, {Kind: playback.Volume, Value: .4},
		{Kind: playback.Rate, Value: 1.5}, {Kind: playback.Play},
	}
	wantControls := [][]string{
		{"set", "pause", "yes"}, {"set", "volume", "40"},
		{"set", "speed", "1.5"}, {"set", "pause", "no"},
	}
	var want [][]string
	for _, control := range controls {
		for i := 2; i <= 50; i++ {
			if err := c.Command(playback.Command{Kind: playback.Seek, Position: time.Duration(i) * time.Second}); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Command(control); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < len(controls); i++ {
		want = append(want, []string{"seek", "50.000000000", "absolute+exact"}, wantControls[i])
	}
	if err := c.Command(playback.Command{Kind: playback.Seek, Position: 55 * time.Second}); err != nil {
		t.Fatal(err)
	}
	want = append(want, []string{"seek", "55.000000000", "absolute+exact"})
	for _, args := range want {
		f.events <- &event{ID: 5, Reply: pending.id}
		pending = receiveQueuedCommand(t, sent, args)
	}
	// A native error from the last coalesced path still disposes instead of
	// being swallowed as successful input handling.
	f.events <- &event{ID: 5, Reply: pending.id, Error: -1}
	await(t, func() bool { c.Tick(); return !c.Active() })
	if c.Snapshot().State != playback.Failed || c.Snapshot().Error != playback.Media || Owned() != (Resources{}) {
		t.Fatal("native failure was hidden or retained resources", c.Snapshot(), Owned())
	}
}

func TestSeekQueueFullTailReplacementAndBound(t *testing.T) {
	for _, seekTail := range []bool{false, true} {
		t.Run(map[bool]string{false: "control-tail", true: "seek-tail"}[seekTail], func(t *testing.T) {
			f := fake()
			e := openFake(t, f) // Hold load reply so all 32 entries remain unsent.
			for i := 0; i < 31; i++ {
				if err := e.Command(playback.Command{Kind: playback.Play}); err != nil {
					t.Fatal(err)
				}
			}
			tail := playback.Command{Kind: playback.Pause}
			if seekTail {
				tail = playback.Command{Kind: playback.Seek, Position: time.Second}
			}
			if err := e.Command(tail); err != nil {
				t.Fatal(err)
			}
			want := error(playback.Media)
			if seekTail {
				want = nil
			}
			if err := e.Command(playback.Command{Kind: playback.Seek, Position: 2 * time.Second}); err != want {
				t.Fatalf("full queue Seek = %v, want %v", err, want)
			}
			if err := e.Command(playback.Command{Kind: playback.Seek, Position: -time.Second}); err != playback.Invalid {
				t.Fatal("invalid target accepted", err)
			}
			if err := e.Command(playback.Command{Kind: playback.Volume, Value: .5}); err != playback.Media {
				t.Fatal("queue bound changed or a control was silently dropped", err)
			}
			if err := e.Close(); err != nil || Owned() != (Resources{}) {
				t.Fatal("full queue suppressed cleanup", err, Owned())
			}
		})
	}
}
