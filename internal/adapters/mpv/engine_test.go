package mpv

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

type fakeNative struct {
	a        *nativeAPI
	events   chan *event
	sent     chan uint64
	empty    event
	mu       sync.Mutex
	order    []string
	release  <-chan struct{}
	rendered chan struct{}
}

func fake() *fakeNative {
	f := &fakeNative{events: make(chan *event, 300), sent: make(chan uint64, 40), rendered: make(chan struct{}, 20)}
	f.a = &nativeAPI{
		create: func() uintptr { return 1 }, option: func(uintptr, string, string) int32 { return 0 },
		optionNode: func(uintptr, string, int32, unsafe.Pointer) int32 { return 0 },
		getProperty: func(_ uintptr, name string, _ int32, p unsafe.Pointer) int32 {
			if name == "pause" {
				*(*int32)(p) = 1
				return 0
			}
			*(*nodeValue)(p) = nodeValue{Format: 7}
			return -1
		},
		freeNode:   func(unsafe.Pointer) {},
		initialize: func(uintptr) int32 { return 0 }, observe: func(uintptr, uint64, string, int32) int32 { return 0 },
		command: func(_ uintptr, id uint64, p unsafe.Pointer) int32 {
			args := commandArgs(p)
			if len(args) == 3 && args[0] == "set" && args[1] == "vid" && args[2] == "no" {
				f.events <- &event{ID: 5, Reply: id}
				return 0
			}
			f.sent <- id
			return 0
		},
		wait: func(_ uintptr, timeout float64) unsafe.Pointer {
			if timeout > 0 {
				select {
				case ev := <-f.events:
					return unsafe.Pointer(ev)
				case <-time.After(time.Duration(timeout * float64(time.Second))):
					return unsafe.Pointer(&f.empty)
				}
			}
			select {
			case ev := <-f.events:
				return unsafe.Pointer(ev)
			default:
				return unsafe.Pointer(&f.empty)
			}
		},
		destroy: func(uintptr) { f.add("destroy") }, unload: func() { f.add("unload") },
		renderCreate: func(result *uintptr, _ uintptr, _ unsafe.Pointer) int32 { *result = 2; return 0 },
		renderUpdate: func(uintptr) uint64 { return 1 },
		render: func(_ uintptr, p unsafe.Pointer) int32 {
			if (*renderParam)(p).Kind == 13 {
				return 0 // MPV_RENDER_PARAM_SKIP_RENDERING has no target pixels.
			}
			params := unsafe.Slice((*renderParam)(p), 6)
			pixels := unsafe.Slice((*byte)(params[3].Data), width*height*4)
			for i := range pixels {
				pixels[i] = 33
			}
			select {
			case f.rendered <- struct{}{}:
			default:
			}
			return 0
		},
		renderFree: func(uintptr) {
			if f.release != nil {
				<-f.release
			}
			f.add("render-free")
		},
	}
	return f
}

func (f *fakeNative) add(s string) { f.mu.Lock(); f.order = append(f.order, s); f.mu.Unlock() }

func openFake(t *testing.T, f *fakeNative) *engine {
	t.Helper()
	plain, err := (Opener{loader: func(string) (*nativeAPI, error) { return f.a, nil }}).Open(context.Background(), playback.Input{FilePath: "synthetic.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	e := plain.(*engine)
	t.Cleanup(func() { _ = e.Close() })
	select {
	case <-f.sent:
	case <-time.After(time.Second):
		t.Fatal("load was not queued")
	}
	return e
}

func await(t *testing.T, predicate func() bool) {
	t.Helper()
	end := time.Now().Add(time.Second)
	for !predicate() {
		if time.Now().After(end) {
			t.Fatal("condition not observed")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestABIAndLoaderSafeRejection(t *testing.T) {
	if unsafe.Sizeof(event{}) != 24 || unsafe.Offsetof(event{}.Data) != 16 || unsafe.Sizeof(property{}) != 24 || unsafe.Offsetof(property{}.Data) != 16 || unsafe.Sizeof(renderParam{}) != 16 {
		t.Fatal("unexpected C ABI layout")
	}
	if _, err := load("/absent-synthetic-libmpv.dylib"); err != playback.Unsupported {
		t.Fatal(err)
	}
	called := false
	o := Opener{loader: func(string) (*nativeAPI, error) { called = true; return nil, errors.New("must not load") }}
	for _, in := range []playback.Input{{}, {FilePath: "synthetic", Headers: map[string]string{"X-Test": "value"}}, {URL: "https://example.invalid/video"}} {
		if _, err := o.Open(context.Background(), in); err == nil {
			t.Fatal("invalid/unsupported input accepted")
		}
	}
	if called {
		t.Fatal("native loader invoked for rejected input")
	}
}

func TestTransportInputAcceptedWithoutDroppingFields(t *testing.T) {
	f := fake()
	entered, release := make(chan struct{}), make(chan struct{})
	in := playback.Input{URL: "http://127.0.0.1/video", AudioURL: "http://127.0.0.1/audio", Headers: map[string]string{"X-Test": "one,two"}}
	e, err := (Opener{loader: func(string) (*nativeAPI, error) { close(entered); <-release; return f.a, nil }}).Open(context.Background(), in)
	if err != nil {
		t.Fatalf("valid transport input rejected: %v", err)
	}
	<-entered
	// Mutating caller-owned metadata after Open must not race native setup.
	in.Headers["X-Test"] = "changed"
	close(release)
	defer e.Close()
}

func TestOpenIsAsyncAndCloseWaitsForRealDisposal(t *testing.T) {
	f := fake()
	blocked, entered := make(chan struct{}), make(chan struct{})
	plain, err := (Opener{loader: func(string) (*nativeAPI, error) { close(entered); <-blocked; return f.a, nil }}).Open(context.Background(), playback.Input{FilePath: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	e := plain.(*engine)
	<-entered
	if e.Snapshot().State != playback.Loading {
		t.Fatal("Open waited for initialization")
	}
	finished := make(chan struct{})
	go func() { _ = e.Close(); close(finished) }()
	select {
	case <-finished:
		t.Fatal("Close returned with initialization owned")
	case <-time.After(20 * time.Millisecond):
	}
	close(blocked)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("Close failed to join")
	}
	if Owned() != (Resources{}) {
		t.Fatal(Owned())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.order) != 3 || f.order[0] != "render-free" || f.order[1] != "destroy" || f.order[2] != "unload" {
		t.Fatal(f.order)
	}
	if e.Command(playback.Command{Kind: playback.Play}) != playback.IsClosed {
		t.Fatal("closed command accepted")
	}
	_ = e.Close()
}

func TestSaturatedQueueCannotSuppressShutdownAndRenderIsFreedFirst(t *testing.T) {
	f := fake()
	release := make(chan struct{})
	f.release = release
	e := openFake(t, f)
	for i := 0; i < 32; i++ {
		if e.Command(playback.Command{Kind: playback.Play}) != nil {
			t.Fatal(i)
		}
	}
	if e.Command(playback.Command{Kind: playback.Play}) != playback.Media {
		t.Fatal("queue overflow not rejected")
	}
	finished := make(chan struct{})
	go func() { _ = e.Close(); close(finished) }()
	select {
	case <-finished:
		t.Fatal("Close returned while render was owned")
	case <-time.After(20 * time.Millisecond):
	}
	if Owned().Renderers != 1 || Owned().Cores != 1 {
		t.Fatal(Owned())
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("full queue suppressed stop")
	}
	if Owned() != (Resources{}) {
		t.Fatal(Owned())
	}
}

func TestTransportDispatchDoesNotWaitForNextPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := fake()
		e := openFake(t, f)
		f.events <- &event{ID: 5, Reply: 1}
		time.Sleep(playback.PollInterval)
		synctest.Wait()
		for i, cmd := range []playback.Command{{Kind: playback.Play}, {Kind: playback.Pause}} {
			if err := e.Command(cmd); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			select {
			case id := <-f.sent:
				if id != uint64(i+2) {
					t.Fatalf("unexpected command ID %d", id)
				}
				f.events <- &event{ID: 5, Reply: id}
			default:
				t.Fatalf("%v still waiting for a polling tick", cmd.Kind)
			}
			time.Sleep(playback.PollInterval)
			synctest.Wait()
		}
	})
}

func TestStopDuringPollDiscardsQueuedPlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := fake()
		wait := f.a.wait
		var player *engine
		f.a.wait = func(core uintptr, timeout float64) unsafe.Pointer {
			p := wait(core, timeout)
			if ev := (*event)(p); ev.ID == 5 && ev.Reply == 1 {
				player.requestStop()
			}
			return p
		}
		player = openFake(t, f)
		if err := player.Command(playback.Command{Kind: playback.Play}); err != nil {
			t.Fatal(err)
		}
		f.events <- &event{ID: 5, Reply: 1}
		<-player.done
		if len(f.sent) != 1 || <-f.sent != 0 {
			t.Fatal("expected only quit after stop")
		}
	})
}

func TestAsyncOrderingAndNativeFailureDisposal(t *testing.T) {
	f := fake()
	e := openFake(t, f)
	_ = e.Command(playback.Command{Kind: playback.Play})
	select {
	case id := <-f.sent:
		t.Fatalf("command %d overtook load reply", id)
	case <-time.After(70 * time.Millisecond):
	}
	f.events <- &event{ID: 5, Reply: 1}
	select {
	case id := <-f.sent:
		if id != 2 {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("reply did not release next command")
	}
	f.events <- &event{ID: 5, Reply: 2, Error: -1}
	await(t, func() bool { return e.Snapshot().State == playback.Failed })
	select {
	case <-e.done:
	case <-time.After(time.Second):
		t.Fatal("failure did not dispose native resources")
	}
	if e.Snapshot().Error != playback.Media || Owned() != (Resources{}) {
		t.Fatal(e.Snapshot(), Owned())
	}
}

func TestPartialInitializationAndRenderFailuresDisposeOwnership(t *testing.T) {
	for _, phase := range []string{"initialize", "render-create", "render-frame", "required-option"} {
		t.Run(phase, func(t *testing.T) {
			f := fake()
			switch phase {
			case "initialize":
				f.a.initialize = func(uintptr) int32 { return -1 }
			case "render-create":
				f.a.renderCreate = func(*uintptr, uintptr, unsafe.Pointer) int32 { return -1 }
			case "render-frame":
				f.a.render = func(uintptr, unsafe.Pointer) int32 { return -1 }
			case "required-option":
				f.a.option = func(uintptr, string, string) int32 { return -5 }
			}
			plain, err := (Opener{loader: func(string) (*nativeAPI, error) { return f.a, nil }}).Open(context.Background(), playback.Input{FilePath: "synthetic"})
			if err != nil {
				t.Fatal(err)
			}
			e := plain.(*engine)
			defer e.Close()
			select {
			case <-e.done:
			case <-time.After(time.Second):
				t.Fatal("failure did not release all workers")
			}
			if e.Snapshot().Error != playback.Media || Owned() != (Resources{}) {
				t.Fatal(e.Snapshot(), Owned())
			}
		})
	}
}

func TestOpenRequestsAutomaticHardwareDecoding(t *testing.T) {
	f := fake()
	var hwdec string
	f.a.option = func(_ uintptr, name, value string) int32 {
		if name == "hwdec" {
			hwdec = value
		}
		return 0
	}
	openFake(t, f)
	if hwdec != "auto" {
		t.Fatalf("hwdec = %q, want auto", hwdec)
	}
}

func TestCompiledOutScriptOptionsAreDisabled(t *testing.T) {
	f := fake()
	f.a.option = func(_ uintptr, name, _ string) int32 {
		if name == "ytdl" || name == "load-scripts" {
			return -5
		}
		return 0
	}
	e := openFake(t, f)
	if e.Snapshot().Error != playback.NoError {
		t.Fatal(e.Snapshot())
	}
}

func TestFailureIsNotPublishedUntilNativeDisposalCompletes(t *testing.T) {
	f := fake()
	release := make(chan struct{})
	f.release = release
	entered := make(chan struct{})
	free := f.a.renderFree
	f.a.renderFree = func(handle uintptr) { close(entered); free(handle) }
	e := openFake(t, f)
	f.events <- &event{ID: 5, Reply: 1, Error: -1}
	// The native destructor is held at its entry. A terminal snapshot
	// must not imply that this still-owned surface/core has been released.
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("destructor not reached")
	}
	if e.Snapshot().State == playback.Failed || Owned().Renderers != 1 {
		close(release)
		t.Fatal("terminal failure published before disposal")
	}
	close(release)
	await(t, func() bool { return e.Snapshot().State == playback.Failed })
	if Owned() != (Resources{}) {
		t.Fatal(Owned())
	}
}

func TestDisplayedPixelsAreNotRecycledAndDrawDoesNotWait(t *testing.T) {
	// NewTester eagerly invokes the callback. Keep Draw disabled until the
	// test can place every draw of the held render inside its timed boundary.
	var drawEngine playback.Engine
	revision := gui.NewSignal(0)
	tt := gui.NewTester(func() {
		gui.DynamicOn(revision.Get, func(int) {
			if drawEngine != nil {
				Draw(gui.Current(), drawEngine)
			}
		})
	}, 640, 360)
	defer tt.Close()
	assertDrawReturns := func(unblock func(), message string) {
		t.Helper()
		finished := make(chan struct{})
		go func() {
			revision.Set(revision.Peek() + 1)
			tt.Frame()
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(100 * time.Millisecond):
			// The assertion has failed. Unblock and join the UI work before
			// engine cleanup; this is cleanup time, not an extended draw bound.
			unblock()
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Error("draw work did not finish after releasing test barrier")
			}
			t.Fatal(message)
		}
	}
	f := fake()
	entered, release := make(chan struct{}), make(chan struct{})
	releaseRender := sync.OnceFunc(func() { close(release) })
	render, first := f.a.render, true
	f.a.render = func(handle uintptr, params unsafe.Pointer) int32 {
		result := render(handle, params)
		if first {
			first = false
			close(entered)
			<-release
		}
		return result
	}
	e := openFake(t, f)
	drawEngine = e
	// Registered after engine cleanup so the barrier opens before Close even
	// when an assertion fails while the fake native render is held.
	t.Cleanup(releaseRender)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no frame")
	}
	assertDrawReturns(releaseRender, "Draw waited for incomplete first render")
	if e.bitmap != nil {
		t.Fatal("Draw published incomplete first render")
	}
	releaseRender()
	// A render-entry signal precedes alpha normalization and publication.
	// Draw may legitimately miss a busy render mutex; await actual promotion.
	await(t, func() bool { tt.Frame(); return e.bitmap != nil })
	var front int
	func() {
		e.framesMu.Lock()
		defer e.framesMu.Unlock()
		front = e.front
		if e.frames[front].Pix[3] != 255 {
			t.Fatal("rgb0 garbage treated as alpha")
		}
		e.frames[front].Pix[0] = 77
		// Only a render begun after this retained-buffer mark can establish
		// that a subsequent native frame does not recycle the displayed pixels.
		for len(f.rendered) > 0 {
			<-f.rendered
		}
	}()
	select {
	case <-f.rendered:
	case <-time.After(time.Second):
		t.Fatal("no next frame")
	}
	func() {
		e.framesMu.Lock()
		unlock := sync.OnceFunc(e.framesMu.Unlock)
		defer unlock()
		if e.frames[front].Pix[0] != 77 {
			t.Fatal("renderer overwrote retained display buffer")
		}
		// Simulate a renderer waiting inside native code while owning its target.
		assertDrawReturns(unlock, "Draw waited for render mutex")
	}()
	if unsafe.Pointer(&e.frames[0].Pix[0]) == unsafe.Pointer(&e.frames[1].Pix[0]) || e.frames[0].Rect != image.Rect(0, 0, width, height) {
		t.Fatal("bad frame ownership")
	}
}
