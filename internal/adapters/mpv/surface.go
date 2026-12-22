package mpv

import (
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

// The render worker only posts to the UI thread. Coalesce notifications until
// the mounted surface can acquire the newest frame.
type surfaceWake struct {
	scheduled atomic.Bool
	post      func()
	visible   func() bool
	prepared  bool // UI thread only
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
			e.clearTexture()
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
	surface := &surfaceWake{visible: func() bool { return !box.Shown().Empty() }}
	var refresh, cancelRetry func()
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
		surface.scheduled.Store(false)
		// Consume on the notification too. At 60 Hz the later paint may
		// otherwise always coincide with the next software render's lock.
		retry := e.consumePending()
		if surface.prepared {
			box.Repaint()
			return
		}
		if e.picture() == nil {
			if retry && surface.scheduled.CompareAndSwap(false, true) {
				cancelRetry = c.After(time.Second/60, refresh)
			}
			return
		}
		surface.prepared = true
		box.Key(key).Role(gui.RoleImage).Label(label).Draw(e.paintCallback(surface))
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
