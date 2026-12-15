package mpv

import (
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/egoist/mygo/native"
	"my-bilibili/internal/playback"
)

func TestGPUPreparesOneFramePerPaintAndResumesWhenHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := &engine{s: playback.Snapshot{State: playback.Playing}, painted: make(chan struct{}, 1)}
		var draws atomic.Int32
		a := &nativeAPI{
			openGPU: func(uintptr) *renderContext {
				return &renderContext{
					handle: 1, texture: native.NewTexture(), free: func() {},
					draw: func(image.Point) frameResult {
						draws.Add(1)
						return frameReady
					},
				}
			},
			renderUpdate: func(uintptr) uint64 { return 1 },
		}
		worker := e.startRenderer(a, 1, true)
		defer worker.close()
		// At 60 Hz an independent polling clock can overwrite a frame just
		// before the window takes it. Vary paint timing around that interval.
		for i, delay := range []time.Duration{12, 18, 15, 22} {
			time.Sleep(delay * time.Millisecond)
			e.painted <- struct{}{}
			synctest.Wait()
			if got := draws.Load(); int(got) != i+1 {
				t.Fatalf("after %d paints the worker prepared %d frames", i+1, got)
			}
		}
		time.Sleep(55 * time.Millisecond)
		synctest.Wait()
		if got := draws.Load(); got != 6 {
			t.Fatalf("expected two more frames after paints stopped, got %d total", got)
		}
	})
}

func TestBusyTargetRetriesOnlyPausedFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := &engine{s: playback.Snapshot{State: playback.Paused}}
		var draws, skips int
		a := &nativeAPI{
			openGPU: func(uintptr) *renderContext {
				return &renderContext{
					handle: 1, texture: native.NewTexture(), free: func() {},
					draw: func(image.Point) frameResult {
						draws++
						if draws == 1 {
							return frameBusy
						}
						return frameReady
					},
				}
			},
			renderUpdate: func(uintptr) uint64 {
				if skips == 0 {
					return 1
				}
				return 0
			},
			render: func(_ uintptr, params unsafe.Pointer) int32 {
				if (*renderParam)(params).Kind != 13 {
					t.Error("expected skip instead of overwriting an in-use surface")
				}
				skips++
				return 0
			},
		}
		worker := e.startRenderer(a, 1, true)
		time.Sleep(200 * time.Millisecond)
		worker.close()
		if draws != 2 || skips != 1 || !worker.hasFrame.Load() || worker.fallback.Load() {
			t.Fatalf("paused picture did not recover after one skip: draws=%d skips=%d", draws, skips)
		}
	})
}

func TestCloseDuringGPUFallbackDoesNotRestartVideo(t *testing.T) {
	f := fake()
	selected, disabled := trackNode(true, true, false), trackNode(false, true, false)
	defer runtime.KeepAlive(selected)
	defer runtime.KeepAlive(disabled)
	tracks := selected
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	f.a.openGPU = func(uintptr) *renderContext {
		return &renderContext{
			handle: 2, texture: native.NewTexture(),
			draw: func(image.Point) frameResult { return frameFailed },
			free: func() { close(entered); <-release },
		}
	}
	f.a.render = func(uintptr, unsafe.Pointer) int32 { return 0 }
	f.a.getProperty = func(_ uintptr, name string, _ int32, p unsafe.Pointer) int32 {
		switch name {
		case "vid":
			*(*int64)(p) = 3
		case "track-list":
			*(*nodeValue)(p) = tracks.root
		default:
			return -1
		}
		return 0
	}
	var restarted atomic.Bool
	command := f.a.command
	f.a.command = func(core uintptr, id uint64, p unsafe.Pointer) int32 {
		args := commandArgs(p)
		if len(args) == 3 && args[1] == "vid" {
			if args[2] == "no" {
				tracks = disabled
			} else {
				restarted.Store(true)
			}
		}
		return command(core, id, p)
	}
	e := openFake(t, f)
	defer unblock()
	f.events <- &event{ID: 5, Reply: 1}
	f.events <- &event{ID: 8}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("did not reach renderer replacement")
	}
	done := make(chan struct{})
	go func() { _ = e.Close(); close(done) }()
	<-e.stop
	unblock()
	<-done
	if restarted.Load() || Owned() != (Resources{}) {
		t.Fatal("closing playback restarted video or retained resources", Owned())
	}
}
