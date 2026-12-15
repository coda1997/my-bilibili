package mpv

import (
	"math"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

func presentationSize(width, height float32) bool {
	return width > 0 && height > 0 && !math.IsInf(float64(width), 0) &&
		!math.IsInf(float64(height), 0) && !math.IsNaN(float64(width)) && !math.IsNaN(float64(height))
}

// Bitmap creation belongs only to consumption of a successful pending render.
// Capturing that bitmap here ties a retained paint callback to its own engine.
func (e *engine) presentationCallback(prepared *gui.Bitmap) func(*gui.Painter, gui.Rect) {
	return func(_ *gui.Painter, r gui.Rect) {
		if !presentationSize(r.W, r.H) {
			return
		}
		e.mu.RLock()
		if !e.closed && prepared != nil && e.bitmap == prepared {
			e.picturePresented = true
		}
		e.mu.RUnlock()
	}
}

// The worker wakes the retained surface for each new frame. Request another
// paint only if the native renderer still owns the back buffer.
func (e *engine) paintCallback(prepared *gui.Bitmap, surface *surfaceWake) func(*gui.Painter, gui.Rect) {
	mark := e.presentationCallback(prepared)
	return func(p *gui.Painter, r gui.Rect) {
		if !presentationSize(r.W, r.H) || r.Intersect(p.Visible()).Empty() {
			return
		}
		e.mu.RLock()
		closed := e.closed
		e.mu.RUnlock()
		if closed || prepared == nil || e.bitmap != prepared || e.surface.Load() != surface {
			return
		}
		surface.scheduled.Store(false)
		retry := e.consumePending()
		if e.bitmap != prepared {
			return
		}
		p.Image(e.bitmap, r, gui.Contain)
		mark(p, r)
		if retry {
			p.AnimationFrameRate(60)
		}
	}
}

// PicturePresented is UI-thread-only. It proves that this engine's prepared
// bitmap reached mygo's image paint pass, not compositor completion or audio.
// Consumers must separately establish current-generation and visible-window
// readiness. No native state or pixels are retained by this observation.
func PicturePresented(plain playback.Engine) bool {
	e, ok := plain.(*engine)
	if !ok || e == nil {
		return false
	}
	e.mu.RLock()
	closed := e.closed
	e.mu.RUnlock()
	return !closed && e.picturePresented
}
