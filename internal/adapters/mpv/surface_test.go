package mpv

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

func frame() *image.RGBA { return prepareFrame(nil, image.Pt(width, height)) }

func TestDrawSizedPreservesBuffersAndNonblockingAcquisition(t *testing.T) {
	e := &engine{frames: [2]*image.RGBA{frame(), frame()}, pending: true}
	original := e.frames
	size := gui.NewSignal(gui.Size{Width: 800, Height: 450})
	tt := gui.NewTester(func() {
		gui.DynamicOn(size.Get, func(display gui.Size) {
			DrawSized(gui.Current(), e, display.Width, display.Height)
		})
	}, 1000, 700)
	defer tt.Close()
	assertSize := func(w, h float32) {
		t.Helper()
		r, ok := tt.Find("Synthetic replacement fixture video")
		if !ok || r.W != w || r.H != h {
			t.Fatalf("surface=%+v found=%v want=%vx%v", r, ok, w, h)
		}
	}
	assertSize(800, 450)
	if e.pending || e.front != 1 || e.bitmap == nil {
		t.Fatal("pending frame not consumed")
	}
	e.framesMu.Lock()
	size.Set(gui.Size{Width: 320, Height: 180})
	tt.Frame() // The UI thread must use the previous bitmap while rendering owns the lock.
	e.framesMu.Unlock()
	assertSize(320, 180)
	if e.frames != original || e.frames[0].Rect != image.Rect(0, 0, 640, 360) || e.frames[0].Stride != 640*4 {
		t.Fatal("display sizing changed native buffers")
	}
	legacy := gui.NewTester(func() { Draw(gui.Current(), e) }, 1000, 700)
	defer legacy.Close()
	r, ok := legacy.Find("Synthetic replacement fixture video")
	if !ok || r.W != 640 || r.H != 360 {
		t.Fatalf("legacy=%+v", r)
	}
}

func publishTestFrame(e *engine, red byte) {
	e.framesMu.Lock()
	pixels := e.frames[1-e.front].Pix
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+3] = red, 255
	}
	e.pending = true
	e.framesMu.Unlock()
	e.wakeSurface()
}

func TestSoftwareFrameArrivesBeforeNextRenderLocksOutPaint(t *testing.T) {
	e := &engine{frames: [2]*image.RGBA{frame(), frame()}, pending: true}
	var ui *gui.Context
	view := gui.NewTester(func() {
		ui = gui.Current()
		Draw(ui, e)
	}, width, height)
	defer view.Close()
	// The worker finishes one picture, then starts the next between the
	// posted notification and the window's paint. Both may run at 60 Hz.
	for _, red := range []byte{10, 20, 30} {
		publishTestFrame(e, red)
		ui.Post(e.framesMu.Lock)
		view.Frame()
		e.framesMu.Unlock()
		if got := view.Image().RGBAAt(10, 10).R; got != red {
			t.Fatalf("displayed %d, newest complete frame is %d", got, red)
		}
	}
}

func TestRetainedSurfacePresentsLateFirstFrameAndResumesWithoutRemount(t *testing.T) {
	player := &engine{frames: [2]*image.RGBA{frame(), frame()}, s: playback.Snapshot{State: playback.Paused}}
	visible := gui.NewSignal(true)
	var mounts int
	tester := gui.NewTester(func() {
		gui.Show(visible, func() {
			mounts++
			DrawTargetSized(gui.Current(), player, 320, 180)
		})
	}, 640, 360)
	defer tester.Close()
	if _, found := tester.Find("Authorized target video"); found || PicturePresented(player) {
		t.Fatal("unready mount reported a picture")
	}
	publishTestFrame(player, 10)
	player.framesMu.Lock()
	tester.Frame()
	player.framesMu.Unlock()
	if PicturePresented(player) {
		t.Fatal("busy handoff counted as a paint")
	}
	tester.Advance(20 * time.Millisecond)
	if _, found := tester.Find("Authorized target video"); !found || !PicturePresented(player) || tester.Image().RGBAAt(160, 90).R != 10 {
		t.Fatal("paused first frame was stranded after a busy handoff")
	}
	player.s.State = playback.Playing
	publishTestFrame(player, 20)
	tester.Frame()
	if tester.Image().RGBAAt(160, 90).R != 20 || mounts != 1 || tester.FrameRequested() || tester.Timers() != 0 {
		t.Fatal("resume did not paint once on the retained surface")
	}
	player.s.State = playback.Paused
	publishTestFrame(player, 30)
	player.framesMu.Lock()
	tester.Frame()
	player.framesMu.Unlock()
	if tester.Image().RGBAAt(160, 90).R != 20 {
		t.Fatal("busy renderer displaced the displayed picture")
	}
	tester.Advance(20 * time.Millisecond)
	if tester.Image().RGBAAt(160, 90).R != 30 || tester.FrameRequested() || tester.Timers() != 0 {
		t.Fatal("paused frame did not paint and settle after a busy handoff")
	}
	visible.Set(false)
	tester.Frame()
	publishTestFrame(player, 40)
	tester.Advance(100 * time.Millisecond)
	if !player.pending || player.surface.Load() != nil {
		t.Fatal("unmounted surface retained its wake-up or acquired a frame")
	}
	visible.Set(true)
	tester.Frame()
	if player.pending || tester.Image().RGBAAt(160, 90).R != 40 || mounts != 2 {
		t.Fatal("remount stranded the pending frame")
	}
}

func TestPlayingSurfaceRecoversFromClippingAndRejectsRetiredWake(t *testing.T) {
	player := &engine{frames: [2]*image.RGBA{frame(), frame()}, s: playback.Snapshot{State: playback.Playing}}
	current := gui.NewSignal(player)
	left := gui.NewSignal(float32(-20000))
	tester := gui.NewTester(func() {
		gui.Column().Style(style.Position(style.Absolute), style.Left(left), style.Top(0), style.Size(320, 180)).Children(func() {
			gui.DynamicOn(current.Get, func(e *engine) { DrawTargetSized(gui.Current(), e, 320, 180) })
		})
	}, 640, 360)
	defer tester.Close()
	publishTestFrame(player, 10)
	tester.Frame()
	publishTestFrame(player, 20)
	tester.Frame()
	if PicturePresented(player) || tester.FrameRequested() || tester.Timers() != 0 {
		t.Fatal("clipped surface reported a paint or kept requesting frames")
	}
	left.Set(0)
	tester.Frame()
	if !PicturePresented(player) || tester.Image().RGBAAt(160, 90).R != 20 {
		t.Fatal("visible surface did not present the latest frame")
	}
	publishTestFrame(player, 30)
	if !tester.FrameRequested() {
		t.Fatal("playing surface did not request a repaint after becoming visible")
	}
	tester.Frame()
	if tester.Image().RGBAAt(160, 90).R != 30 {
		t.Fatal("playing surface stopped updating after becoming visible")
	}
	retiredPost := player.surface.Load().post
	next := &engine{frames: [2]*image.RGBA{frame(), frame()}, s: playback.Snapshot{State: playback.Playing}}
	current.Set(next)
	tester.Frame()
	publishTestFrame(player, 40)
	retiredPost() // The worker may already have loaded the old surface at unmount.
	tester.Frame()
	if !player.pending || player.surface.Load() != nil || PicturePresented(next) {
		t.Fatal("retired wake consumed a frame or marked the replacement")
	}
	publishTestFrame(next, 50)
	tester.Frame()
	if !PicturePresented(next) || tester.Image().RGBAAt(160, 90).R != 50 {
		t.Fatal("replacement engine could not present a late first frame")
	}
}

func TestDrawSizedWithoutFrameOrEngine(t *testing.T) {
	for _, e := range []*engine{nil, {}} {
		tt := gui.NewTester(func() {
			if e == nil {
				DrawSized(gui.Current(), nil, 320, 180)
			} else {
				DrawSized(gui.Current(), e, 320, 180)
			}
		}, 500, 400)
		if _, ok := tt.Find("Synthetic replacement fixture video"); ok {
			t.Fatal("image without a frame")
		}
		tt.Close()
	}
}
