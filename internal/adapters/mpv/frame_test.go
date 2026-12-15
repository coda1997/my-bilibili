package mpv

import (
	"image"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

func TestLateVideoSizeRedrawsPausedPictureOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sizes []image.Point
		var source image.Point
		var frameReady atomic.Bool
		frameReady.Store(true)
		_, e, f, _ := seekControllerWithNative(t, func(f *fakeNative) {
			get := f.a.getProperty
			f.a.getProperty = func(core uintptr, name string, kind int32, p unsafe.Pointer) int32 {
				switch name {
				case "dwidth":
					*(*int64)(p) = int64(source.X)
				case "dheight":
					*(*int64)(p) = int64(source.Y)
				default:
					return get(core, name, kind, p)
				}
				if kind != 4 {
					t.Error("display dimensions require MPV_FORMAT_INT64")
				}
				return 0
			}
			f.a.renderUpdate = func(uintptr) uint64 {
				if frameReady.Swap(false) {
					return 1
				}
				return 0
			}
			f.a.render = func(_ uintptr, p unsafe.Pointer) int32 {
				params := unsafe.Slice((*renderParam)(p), 6)
				size := *(*[2]int32)(params[0].Data)
				w, h := int(size[0]), int(size[1])
				stride := int(*(*uintptr)(params[2].Data))
				if stride < 4*w || stride%64 != 0 || uintptr(params[3].Data)%64 != 0 {
					t.Errorf("unaligned target %dx%d stride=%d", w, h, stride)
					return -1
				}
				sizes = append(sizes, image.Pt(w, h))
				pixels := unsafe.Slice((*byte)(params[3].Data), stride*h)
				pixels[(h-1)*stride+(w-1)*4] = byte(len(sizes))
				return 0
			}
		})
		synctest.Wait()
		if !e.pending || e.consumePending() || !PauseSettled(e) {
			t.Fatal("missing initial paused picture")
		}
		if s := e.Snapshot(); s.DisplayWidth != 0 || s.DisplayHeight != 0 {
			t.Fatal("initial render buffer was reported as the video size")
		}
		bitmap := e.bitmap
		var posts int
		e.surface.Store(&surfaceWake{post: func() { posts++ }})
		for _, size := range []image.Point{{1920, 1080}, {1920, 1080}, {0, 720}, {2160, 3840}} {
			source = size
			f.events <- &event{ID: 17} // MPV_EVENT_VIDEO_RECONFIG
			time.Sleep(120 * time.Millisecond)
			synctest.Wait()
		}
		if want := []image.Point{{640, 360}, {1920, 1080}, {1080, 1920}}; !slices.Equal(sizes, want) {
			t.Fatalf("render targets %v, want %v", sizes, want)
		}
		if s := e.Snapshot(); image.Pt(s.DisplayWidth, s.DisplayHeight) != sizes[2] {
			t.Fatalf("playback snapshot size %dx%d does not match the picture", s.DisplayWidth, s.DisplayHeight)
		}
		if posts != 1 || e.consumePending() || e.bitmap != bitmap || image.Pt(bitmap.Size()) != image.Pt(1080, 1920) {
			t.Fatal("resize did not coalesce to the latest frame on the retained bitmap")
		}
		front := e.frames[e.front]
		if pixel := front.RGBAAt(1079, 1919); front.Stride != 1080*4 || pixel.R != 3 || pixel.A != 255 {
			t.Fatalf("padded rows did not reach the last pixel: stride=%d pixel=%v", front.Stride, pixel)
		}

		// A running video can announce its new size before a picture is ready.
		paused := int32(0)
		f.events <- &event{ID: 22, Reply: 3, Data: unsafe.Pointer(&property{Format: 3, Data: unsafe.Pointer(&paused)})}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		source = image.Pt(1280, 720)
		f.events <- &event{ID: 17}
		time.Sleep(120 * time.Millisecond)
		synctest.Wait()
		if e.pending || len(sizes) != 3 {
			t.Fatal("playing video replaced its last picture before a new frame was ready")
		}
		frameReady.Store(true)
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		if !e.pending || len(sizes) != 4 || sizes[3] != source {
			t.Fatal("next picture missed the new size", sizes)
		}
	})
}

func TestRenderPollingFollowsPlaybackWithoutWakingIdleSurface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var polls, posts atomic.Int32
		_, e, f, _ := seekControllerWithNative(t, func(f *fakeNative) {
			f.a.renderUpdate = func(uintptr) uint64 { polls.Add(1); return 0 }
		})
		e.surface.Store(&surfaceWake{post: func() { posts.Add(1) }})
		for _, paused := range []int32{0, 1} {
			f.events <- &event{ID: 22, Reply: 3, Data: unsafe.Pointer(&property{Format: 3, Data: unsafe.Pointer(&paused)})}
			time.Sleep(100 * time.Millisecond)
			synctest.Wait()
			polls.Store(0)
			time.Sleep(time.Second)
			synctest.Wait()
			if paused == 0 && polls.Load() != 60 || paused == 1 && polls.Load() != 30 || posts.Load() != 0 {
				t.Fatalf("paused=%d, polls=%d, posts=%d", paused, polls.Load(), posts.Load())
			}
		}
	})
}
