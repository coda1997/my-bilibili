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

// Keep the last GPU picture during recovery until a software frame is ready.
func (e *engine) picture() gui.ImageSource {
	if e.bitmap != nil {
		return e.bitmap
	}
	if texture := e.texture.Load(); texture != nil {
		return texture
	}
	return nil
}

func (e *engine) clearTexture() {
	if texture := e.texture.Swap(nil); texture != nil {
		texture.Clear()
	}
}

func (e *engine) presentationCallback(prepared gui.ImageSource) func(*gui.Painter, gui.Rect) {
	return func(_ *gui.Painter, r gui.Rect) {
		if !presentationSize(r.W, r.H) {
			return
		}
		e.mu.RLock()
		if !e.closed && prepared != nil && e.picture() == prepared {
			e.picturePresented = true
		}
		e.mu.RUnlock()
	}
}

// MyGo watches presented textures itself. Software frames wake the retained
// view explicitly and retry if the render thread still owns the back buffer.
func (e *engine) paintCallback(surface *surfaceWake) func(*gui.Painter, gui.Rect) {
	return func(p *gui.Painter, r gui.Rect) {
		if !presentationSize(r.W, r.H) || r.Intersect(p.Visible()).Empty() {
			return
		}
		e.mu.RLock()
		closed := e.closed
		playing := e.s.State == playback.Playing
		e.mu.RUnlock()
		if closed || e.surface.Load() != surface {
			return
		}
		surface.scheduled.Store(false)
		retry := e.consumePending()
		if prepared := e.picture(); prepared != nil {
			p.Image(prepared, r, gui.Contain)
			e.presentationCallback(prepared)(p, r)
			if playing && e.texture.Load() != nil {
				// The window has taken its frame. Let mpv prepare the next
				// one now instead of racing the display's next refresh.
				select {
				case e.painted <- struct{}{}:
				default:
				}
				p.AnimationFrameRate(60)
			}
		}
		if retry {
			p.AnimationFrameRate(60)
		}
	}
}

// PreparePicture runs on the UI thread during startup. A hidden or scrolled
// out surface can have a decoded frame without ever receiving a paint pass.
func PreparePicture(plain playback.Engine, visible bool) bool {
	e, ok := plain.(*engine)
	if !ok || e == nil {
		return false
	}
	e.mu.RLock()
	closed := e.closed
	e.mu.RUnlock()
	if closed {
		return false
	}
	if e.picturePresented {
		return true
	}
	if e.picture() == nil {
		if !e.framesMu.TryLock() {
			return false
		}
		pending := e.pending
		e.framesMu.Unlock()
		if !pending {
			return false
		}
	}
	surface := e.surface.Load()
	if surface == nil {
		return !visible
	}
	// Recover a missed notification even when hidden. Startup checks end
	// once playback begins and the GPU only posts its first texture once.
	needsPaint := visible && surface.visible()
	if !surface.prepared || needsPaint {
		e.wakeSurface()
	}
	return !needsPaint
}

// PicturePresented is UI-thread-only. It proves that this engine's image
// reached MyGo's paint pass, not compositor completion or audio.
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
