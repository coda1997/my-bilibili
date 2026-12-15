package mpv

import (
	"image"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

func (e *engine) renderLoop(a *nativeAPI, core uintptr, stop <-chan struct{}, done chan<- struct{}, created chan<- bool) {
	workers.Add(1)
	defer func() { workers.Add(-1); close(done) }()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var render uintptr
	sw := []byte{'s', 'w', 0}
	params := []renderParam{{Kind: 1, Data: unsafe.Pointer(&sw[0])}, {}}
	result := a.renderCreate(&render, core, unsafe.Pointer(&params[0]))
	runtime.KeepAlive(sw)
	runtime.KeepAlive(params)
	if result < 0 || render == 0 {
		created <- false
		return
	}
	renderers.Add(1)
	defer func() { a.renderFree(render); renderers.Add(-1) }()
	created <- true
	// No callbacks are registered: bounded polling avoids permanent purego
	// callback slots and retained per-session callback state entirely.
	interval := time.Second / 30
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var rendered image.Point
	discard := false
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		snapshot := e.Snapshot()
		size := image.Pt(snapshot.DisplayWidth, snapshot.DisplayHeight)
		if size == (image.Point{}) {
			size = image.Pt(width, height)
		}
		next := time.Second / 30
		if snapshot.State == playback.Playing {
			next = time.Second / 60
		}
		if next != interval {
			ticker.Reset(next)
			interval = next
		}
		// Metadata can arrive after the only frame of a paused video. During
		// playback, wait for the first picture after a video reconfiguration.
		paused := snapshot.State == playback.Ready || snapshot.State == playback.Paused
		resize := paused && !discard && rendered != (image.Point{}) && rendered != size
		if a.renderUpdate(render)&1 == 0 && !resize {
			continue
		}
		if discard {
			// A failed target must not strand the VO during control-side teardown.
			// The public skip parameter consumes the frame without using pixels.
			skip, block := int32(1), int32(0)
			params := []renderParam{{Kind: 13, Data: unsafe.Pointer(&skip)}, {Kind: 12, Data: unsafe.Pointer(&block)}, {}}
			if a.render(render, unsafe.Pointer(&params[0])) < 0 {
				e.fail(playback.Media)
			}
			runtime.KeepAlive(params)
			continue
		}
		if !e.renderFrame(a, render, size) {
			e.fail(playback.Media)
			discard = true
			continue
		}
		rendered = size
		e.wakeSurface()
	}
}

// The render worker only posts to the UI thread. Coalesce notifications until
// the mounted surface can acquire the newest frame.
type surfaceWake struct {
	scheduled atomic.Bool
	post      func()
}

func (e *engine) wakeSurface() {
	if surface := e.surface.Load(); surface != nil && surface.scheduled.CompareAndSwap(false, true) {
		surface.post()
	}
}

// consumePending is UI-thread-only. Keep the displayed bitmap while the renderer
// owns the back buffer and retry on a later frame.
func (e *engine) consumePending() (retry bool) {
	if !e.framesMu.TryLock() {
		return true
	}
	if e.pending {
		e.front = 1 - e.front
		if e.bitmap == nil {
			e.bitmap = gui.NewBitmap(e.frames[e.front])
		} else {
			e.bitmap.Update(e.frames[e.front])
		}
		e.pending = false
	}
	e.framesMu.Unlock()
	return false
}

// Draw is UI-thread-only. It never waits for native rendering or decoding.
func Draw(c *gui.Context, plain playback.Engine) {
	DrawSized(c, plain, width, height)
}

// DrawSized scales presentation only. Native buffers follow the video size.
func DrawSized(c *gui.Context, plain playback.Engine, displayWidth, displayHeight float32) {
	drawSurface(c, plain, displayWidth, displayHeight, "replacement-video", "Synthetic replacement fixture video")
}

// DrawTargetSized changes presentation size only; native frame ownership is
// identical to DrawSized. It presents the accepted real target without capture.
func DrawTargetSized(c *gui.Context, plain playback.Engine, displayWidth, displayHeight float32) {
	drawSurface(c, plain, displayWidth, displayHeight, "target-video", "Authorized target video")
}

func drawSurface(c *gui.Context, plain playback.Engine, displayWidth, displayHeight float32, key, label string) {
	e, ok := plain.(*engine)
	if !ok || e == nil || !presentationSize(displayWidth, displayHeight) {
		return
	}
	e.mu.RLock()
	closed := e.closed
	e.mu.RUnlock()
	if closed {
		return
	}
	box := gui.Box().Style(style.Width(displayWidth), style.Height(displayHeight))
	surface := &surfaceWake{}
	var refresh, cancelRetry func()
	var prepared bool
	refresh = func() {
		if e.surface.Load() != surface || !box.Valid() {
			return
		}
		e.mu.RLock()
		closed := e.closed
		e.mu.RUnlock()
		if closed {
			return
		}
		if prepared {
			box.Repaint()
			return
		}
		surface.scheduled.Store(false)
		retry := e.consumePending()
		if e.bitmap == nil {
			if retry && surface.scheduled.CompareAndSwap(false, true) {
				cancelRetry = c.After(time.Second/60, refresh)
			}
			return
		}
		prepared = true
		box.Key(key).Role(gui.RoleImage).Label(label).Draw(e.paintCallback(e.bitmap, surface))
	}
	surface.post = func() { c.Post(refresh) }
	e.surface.Store(surface)
	gui.OnCleanup(func() {
		e.surface.CompareAndSwap(surface, nil)
		if cancelRetry != nil {
			cancelRetry()
		}
	})
	refresh()
}
