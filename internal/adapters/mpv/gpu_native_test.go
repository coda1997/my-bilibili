//go:build darwin && arm64 && nativegpu

package mpv

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

type nativeGPUProbe struct {
	rejectOpenGL        bool
	failFrame, injected atomic.Bool
	gpu, software       atomic.Int32
}

// libmpv terminates each parameter list with MPV_RENDER_PARAM_INVALID.
func nativeGPUParam(params unsafe.Pointer, kind int32) unsafe.Pointer {
	for (*renderParam)(params).Kind != 0 {
		param := (*renderParam)(params)
		if param.Kind == kind {
			return param.Data
		}
		params = unsafe.Add(params, unsafe.Sizeof(*param))
	}
	return nil
}

func (p *nativeGPUProbe) load(path string) (*nativeAPI, error) {
	a, err := load(path)
	if err != nil {
		return nil, err
	}
	create, render := a.renderCreate, a.render
	a.renderCreate = func(handle *uintptr, core uintptr, params unsafe.Pointer) int32 {
		api, _ := nodeString((*byte)(nativeGPUParam(params, 1)))
		if p.rejectOpenGL && api == "opengl" {
			p.injected.Store(true)
			return -19 // MPV_ERROR_NOT_IMPLEMENTED
		}
		return create(handle, core, params)
	}
	a.render = func(handle uintptr, params unsafe.Pointer) int32 {
		fbo := nativeGPUParam(params, 3) != nil // MPV_RENDER_PARAM_OPENGL_FBO
		if fbo && p.failFrame.Swap(false) {
			p.injected.Store(true)
			return -1
		}
		result := render(handle, params)
		if result < 0 {
			return result
		}
		if fbo {
			p.gpu.Add(1)
		} else if nativeGPUParam(params, 17) != nil { // MPV_RENDER_PARAM_SW_SIZE
			p.software.Add(1)
		}
		return result
	}
	return a, nil
}

// Run uncached with the verified development library. Keep one player and
// one mounted surface through each failure so a stale last image cannot pass.
func TestNativeGPUPlayback(t *testing.T) {
	library := os.Getenv("MY_BILIBILI_MPV_LIBRARY")
	if !filepath.IsAbs(library) {
		t.Fatal("set MY_BILIBILI_MPV_LIBRARY to the verified absolute runtime path")
	}
	fixture, err := filepath.Abs("../../fixture/assets/part-1.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"opengl", "create-failure", "first-frame-failure", "render-failure"} {
		t.Run(scenario, func(t *testing.T) {
			probe := &nativeGPUProbe{rejectOpenGL: scenario == "create-failure"}
			probe.failFrame.Store(scenario == "first-frame-failure")
			startInSoftware := probe.rejectOpenGL || probe.failFrame.Load()
			opener := Opener{Library: library, loader: probe.load}
			player, err := opener.Open(t.Context(), playback.Input{FilePath: fixture})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				err := player.Close()
				t.Logf("GL=%d SW=%d injected=%t", probe.gpu.Load(), probe.software.Load(), probe.injected.Load())
				if err != nil || player.Snapshot().State != playback.Closed || Owned() != (Resources{}) {
					t.Errorf("close: %v, state=%s, resources=%+v", err, player.Snapshot().State, Owned())
				}
			}()
			view := gui.NewTester(func() { Draw(gui.Current(), player) }, 640, 360)
			defer view.Close()
			frames := &probe.gpu
			if startInSoftware {
				frames = &probe.software
			}
			picture := func(want playback.State, earliest time.Duration) ([sha256.Size]byte, time.Duration) {
				t.Helper()
				minimum := int32(1)
				if want == playback.Playing {
					// Ensure the new renderer has published at least its first picture.
					minimum = max(2, frames.Load()+1)
				}
				for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
					rendered := frames.Load() >= minimum
					view.Frame()
					s, tracks := player.Snapshot(), Inspect(player)
					if s.State == playback.Failed {
						t.Fatal(s.Error)
					}
					if rendered && s.State == want && s.Position >= earliest && tracks.Video && tracks.Audio && PicturePresented(player) {
						image := view.Image()
						// Part 1 has a fixed pink rectangle in the upper left.
						marker := image.RGBAAt(80, 45)
						if marker.R > 200 && marker.G > 75 && marker.G < marker.B && marker.B < 200 {
							return sha256.Sum256(image.Pix), s.Position
						}
					}
					time.Sleep(15 * time.Millisecond)
				}
				t.Fatalf("waiting for %s at %v: %+v, tracks=%+v", want, earliest, player.Snapshot(), Inspect(player))
				return [sha256.Size]byte{}, 0
			}

			paused, start := picture(playback.Ready, 0)
			if probe.injected.Load() != startInSoftware || start > 150*time.Millisecond {
				t.Fatalf("unexpected renderer or startup position %v", start)
			}
			if err := player.Command(playback.Command{Kind: playback.Play}); err != nil {
				t.Fatal(err)
			}
			playing, position := picture(playback.Playing, start+300*time.Millisecond)
			if playing == paused || (probe.software.Load() > 0) != startInSoftware {
				t.Fatal("expected changing frames on the selected renderer")
			}
			if scenario == "render-failure" {
				frames = &probe.software
				probe.failFrame.Store(true)
				first, resumed := picture(playback.Playing, position+150*time.Millisecond)
				next, _ := picture(playback.Playing, resumed+300*time.Millisecond)
				if !probe.injected.Load() || first == next {
					t.Fatal("software playback did not update the picture after a failed OpenGL frame")
				}
			}
		})
	}
}
