package mpv

import (
	"image"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo/native"
	"my-bilibili/internal/playback"
)

type frameResult uint8

const (
	frameFailed frameResult = iota
	frameReady
	frameBusy
)

// One render context per core. Creation, drawing and destruction all run on
// the same OS thread, including when mpv uses the current CGL context.
type renderContext struct {
	handle  uintptr
	texture *native.Texture
	draw    func(image.Point) frameResult
	free    func()
}

type renderWorker struct {
	stop, done chan struct{}
	drain      chan struct{}
	hasFrame   atomic.Bool
	fallback   atomic.Bool
}

func (e *engine) startRenderer(a *nativeAPI, core uintptr, preferGPU bool) *renderWorker {
	w := &renderWorker{stop: make(chan struct{}), done: make(chan struct{}), drain: make(chan struct{}, 1)}
	created := make(chan bool, 1)
	go func() {
		workers.Add(1)
		defer func() { workers.Add(-1); close(w.done) }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var render *renderContext
		if preferGPU && a.openGPU != nil {
			render = a.openGPU(core)
		}
		if render == nil {
			render = e.openSoftware(a, core)
		}
		if render == nil {
			created <- false
			return
		}
		renderers.Add(1)
		defer func() { render.free(); renderers.Add(-1) }()
		created <- true
		e.renderLoop(a, render, w)
	}()
	if !<-created {
		<-w.done
		return nil
	}
	return w
}

func (w *renderWorker) close() {
	if w != nil {
		close(w.stop)
		<-w.done
	}
}

func (e *engine) renderLoop(a *nativeAPI, render *renderContext, w *renderWorker) {
	var painted <-chan struct{}
	if render.texture != nil {
		painted = e.painted
	}
	interval := time.Second / 30
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var rendered image.Point
	var busySince time.Time
	discard := false
	draining := false
	for {
		fromPaint := false
		select {
		case <-w.stop:
			return
		case <-painted:
			fromPaint = true
		case <-w.drain:
			// The asynchronous disable command can queue a final frame even
			// while paused. Poll at the playing cadence until the reply.
			draining = true
			painted = nil
		case <-ticker.C:
		}
		snapshot := e.Snapshot()
		size := image.Pt(snapshot.DisplayWidth, snapshot.DisplayHeight)
		if size == (image.Point{}) {
			size = image.Pt(width, height)
		}
		// An active GPU window sets the pace. Give it two display ticks
		// before resuming polling for an occluded or unmounted surface.
		next := time.Second / 30
		if draining || !fromPaint && snapshot.State == playback.Playing {
			next = time.Second / 60
		}
		if fromPaint || next != interval {
			ticker.Reset(next)
			interval = next
		}
		// Metadata can arrive after the only frame of a paused video. During
		// playback, wait for the first picture after a video reconfiguration.
		paused := snapshot.State == playback.Ready || snapshot.State == playback.Paused
		resize := paused && rendered != (image.Point{}) && rendered != size
		pending := a.renderUpdate(render.handle)&1 != 0
		if discard || draining {
			// Consume the VO's last frame without writing a retired surface.
			if pending && !a.skipFrame(render.handle) {
				e.fail(playback.Media)
			}
			continue
		}
		if !pending && !resize && busySince.IsZero() {
			continue
		}
		switch render.draw(size) {
		case frameReady:
			busySince = time.Time{}
			if render.texture == nil {
				e.wakeSurface()
			} else if rendered == (image.Point{}) {
				// The first paint registers MyGo for subsequent Present calls.
				e.texture.Store(render.texture)
				e.wakeSurface()
			}
			rendered = size
			w.hasFrame.Store(true)
			continue
		case frameBusy:
			// Skip consumes the pending frame but mpv keeps it for a redraw,
			// even if playback pauses before another frame arrives.
			if busySince.IsZero() {
				busySince = time.Now()
			}
			if (!pending || a.skipFrame(render.handle)) && time.Since(busySince) < time.Second {
				continue
			}
		}
		discard = true
		if render.texture != nil {
			w.fallback.Store(true)
		} else {
			e.fail(playback.Media)
		}
	}
}

func (a *nativeAPI) skipFrame(render uintptr) bool {
	skip, block := int32(1), int32(0)
	params := []renderParam{{Kind: 13, Data: unsafe.Pointer(&skip)}, {Kind: 12, Data: unsafe.Pointer(&block)}, {}}
	result := a.render(render, unsafe.Pointer(&params[0]))
	runtime.KeepAlive(params)
	return result >= 0
}
