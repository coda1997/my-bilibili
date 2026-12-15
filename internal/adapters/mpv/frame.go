package mpv

import (
	"image"
	"math"
	"runtime"
	"unsafe"
)

func (e *engine) openSoftware(a *nativeAPI, core uintptr) *renderContext {
	var handle uintptr
	sw := []byte{'s', 'w', 0}
	params := []renderParam{{Kind: 1, Data: unsafe.Pointer(&sw[0])}, {}}
	result := a.renderCreate(&handle, core, unsafe.Pointer(&params[0]))
	runtime.KeepAlive(params)
	if result < 0 || handle == 0 {
		return nil
	}
	return &renderContext{
		handle: handle,
		draw: func(size image.Point) frameResult {
			if !e.renderFrame(a, handle, size) {
				return frameFailed
			}
			return frameReady
		},
		free: func() { a.renderFree(handle) },
	}
}

// Read aspect-corrected dimensions on the control thread. The render thread
// must not call mpv_get_property. Keep the last size while the VO is unavailable.
func (a *nativeAPI) displaySize(core uintptr) image.Point {
	var w, h int64
	if a.getProperty(core, "dwidth", 4, unsafe.Pointer(&w)) < 0 ||
		a.getProperty(core, "dheight", 4, unsafe.Pointer(&h)) < 0 ||
		w <= 0 || h <= 0 || w > math.MaxInt32 || h > math.MaxInt32 {
		return image.Point{}
	}
	// Retain source detail up to a full HD pixel budget in either orientation.
	scale := min(1, 1920/float64(max(w, h)), math.Sqrt(1920*1080/float64(w*h)))
	return image.Pt(max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale)))
}

// Only the back buffer can be reused. libmpv may write the padding after the
// last row, so allocate the whole aligned stride for every row.
func prepareFrame(target *image.RGBA, size image.Point) *image.RGBA {
	if target == nil {
		target = new(image.RGBA)
	}
	target.Rect = image.Rectangle{Max: size}
	target.Stride = (size.X*4 + 63) &^ 63
	n := target.Stride * size.Y
	if cap(target.Pix) < n {
		b := make([]byte, n+63)
		offset := int((64 - uintptr(unsafe.Pointer(&b[0]))%64) % 64)
		target.Pix = b[offset:]
	}
	target.Pix = target.Pix[:n]
	return target
}

func (e *engine) renderFrame(a *nativeAPI, render uintptr, size image.Point) bool {
	e.framesMu.Lock()
	defer e.framesMu.Unlock()
	back := 1 - e.front
	target := prepareFrame(e.frames[back], size)
	e.frames[back] = target
	dims, stride, block := [2]int32{int32(size.X), int32(size.Y)}, uintptr(target.Stride), int32(0)
	format := []byte{'r', 'g', 'b', '0', 0}
	params := []renderParam{{Kind: 17, Data: unsafe.Pointer(&dims[0])},
		{Kind: 18, Data: unsafe.Pointer(&format[0])}, {Kind: 19, Data: unsafe.Pointer(&stride)},
		{Kind: 20, Data: unsafe.Pointer(&target.Pix[0])}, {Kind: 12, Data: unsafe.Pointer(&block)}, {}}
	result := a.render(render, unsafe.Pointer(&params[0]))
	runtime.KeepAlive(params)
	runtime.KeepAlive(target)
	if result < 0 {
		e.pending = false // An unconsumed picture may have been partially overwritten.
		return false
	}
	// MyGo retains tightly packed RGBA. Compact padded rows on the worker,
	// then make rgb0's unspecified fourth byte opaque.
	packed := size.X * 4
	if packed != target.Stride {
		for y := 1; y < size.Y; y++ {
			start := y * target.Stride
			copy(target.Pix[y*packed:], target.Pix[start:start+packed])
		}
		target.Stride, target.Pix = packed, target.Pix[:packed*size.Y]
	}
	for i := 3; i < len(target.Pix); i += 4 {
		target.Pix[i] = 255
	}
	e.pending = true
	return true
}
