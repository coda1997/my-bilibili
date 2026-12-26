package player

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/internal/playertest"
	"my-bilibili/internal/playback"
)

type harness struct {
	player             *playertest.Player
	view               *View
	ui                 *gui.Tester
	full               bool
	fullscreenCalls    int
	surfaceW, surfaceH float32
}

func newHarness() *harness {
	h := &harness{player: playertest.New()}
	h.view = &View{Player: h.player, DoubleClickInterval: 500 * time.Millisecond, Fullscreen: func() bool { return h.full }, SetFullscreen: func(b bool) { h.full = b; h.fullscreenCalls++ }, Surface: func(c *gui.Context, w, hgt float32) {
		h.surfaceW, h.surfaceH = w, hgt
		gui.Box().Style(style.Width(w), style.Height(hgt)).Label("Injected surface")
	}}
	h.ui = gui.NewTester(h.view.Render, 1120, 760)
	h.view.active()
	return h
}

func (harness *harness) refresh() {
	harness.view.Refresh()
	harness.ui.Frame()
}

func rect(t *testing.T, h *harness, label string) gui.Rect {
	t.Helper()
	r, ok := h.ui.Find(label)
	if !ok {
		t.Fatalf("missing %q; texts=%v", label, h.ui.Texts())
	}
	return r
}
func access(t *testing.T, h *harness, label string) gui.AccessInfo {
	t.Helper()
	a, ok := h.ui.AccessNamed(label)
	if !ok {
		t.Fatalf("missing accessibility %q", label)
	}
	return a
}
func click(t *testing.T, h *harness, label string) {
	t.Helper()
	if err := h.ui.Click(label); err != nil {
		t.Fatal(err)
	}
}
func wantCalls(t *testing.T, h *harness, want ...playertest.Call) {
	t.Helper()
	if !reflect.DeepEqual(h.player.Calls, want) {
		t.Fatalf("calls=%+v want=%+v", h.player.Calls, want)
	}
}
func videoClick(t *testing.T, h *harness) {
	t.Helper()
	r := rect(t, h, "Video surface")
	h.ui.ClickAt(gui.Point{X: r.X + r.W/2, Y: r.Y + 30})
}

func secondVideoClick(t *testing.T, harness *harness) {
	t.Helper()
	video := rect(t, harness, "Video surface")
	harness.ui.ClickCount(gui.Point{X: video.X + video.W/2, Y: video.Y + 30}, 2)
}

func TestResponsiveLayoutAndFullscreenPreservePlayer(t *testing.T) {
	h := newHarness()
	before := h.player.Current
	for _, size := range []struct {
		w, h int
		wide bool
	}{{1120, 760, true}, {1048, 760, true}, {1047, 760, false}, {800, 600, false}} {
		h.ui.Resize(float32(size.w), float32(size.h))
		video, part := rect(t, h, "Video surface"), rect(t, h, "P1 · First · playing")
		if size.wide {
			if part.X < video.X+video.W {
				t.Fatalf("wide part=%+v video=%+v", part, video)
			}
		} else if part.Y < video.Y+video.H {
			t.Fatalf("narrow part=%+v video=%+v", part, video)
		}
		if video.W/video.H != float32(16)/9 {
			t.Fatalf("ratio=%v", video.W/video.H)
		}
		for _, label := range []string{"Fixture preview", "Preview creator", "Original local fixture description", "Cover for Fixture preview"} {
			rect(t, h, label)
		}
		for _, label := range []string{"Play", "Next", "Seek position", "Playback speed", "Mute", "Volume", "Fullscreen"} {
			a := access(t, h, label)
			if a.Bounds.W < 28 || a.Bounds.H < 28 || !a.Focusable {
				t.Fatalf("control %s: %+v", label, a)
			}
			if a.Bounds.X+a.Bounds.W > video.X+video.W+1 {
				t.Fatalf("control %s exceeds video: %+v video=%+v", label, a.Bounds, video)
			}
		}
	}
	for range 2 {
		h.ui.Key(0, gui.KeyF)
		if !h.full {
			t.Fatal("fullscreen not requested")
		}
		if h.surfaceW != 800 || h.surfaceH != 450 {
			t.Fatalf("fullscreen fit=%vx%v", h.surfaceW, h.surfaceH)
		}
		h.ui.Key(0, gui.KeyEscape)
		if h.full {
			t.Fatal("escape did not exit")
		}
	}
	h.full = true
	h.refresh()
	h.full = false
	h.refresh()
	if !reflect.DeepEqual(before, h.player.Current) || len(h.player.Calls) != 0 || h.fullscreenCalls != 4 {
		t.Fatal("layout/fullscreen changed player")
	}
}

func TestControlsMenusAndErrors(t *testing.T) {
	h := newHarness()
	click(t, h, "Play")
	click(t, h, "Next")
	click(t, h, "Mute")
	wantCalls(t, h, playertest.Call{Name: "toggle"}, playertest.Call{Name: "next"}, playertest.Call{Name: "mute"})
	click(t, h, "Parts")
	click(t, h, "P2 · Second")
	if h.view.partsOpen.Peek() || h.player.Calls[len(h.player.Calls)-1].Part != "part-2" {
		t.Fatal("part selection")
	}
	for _, rate := range []struct {
		label string
		value float64
	}{{"0.5×", .5}, {"0.75×", .75}, {"1×", 1}, {"1.25×", 1.25}, {"1.5×", 1.5}, {"2×", 2}} {
		click(t, h, "Playback speed")
		click(t, h, "Set speed "+rate.label)
		if h.view.speedOpen.Peek() || h.player.Calls[len(h.player.Calls)-1] != (playertest.Call{Name: "rate", Value: rate.value}) {
			t.Fatalf("rate %v: %+v", rate, h.player.Calls)
		}
	}
	count := len(h.player.Calls)
	h.ui.Advance(time.Second)
	if len(h.player.Calls) != count {
		t.Fatal("controls bubbled to video")
	}
	h.player.Current.SelectedPart = "part-2"
	h.player.Current.SelectionError = catalog.Unavailable
	h.player.Current.Playback.State = playback.Failed
	h.player.Current.Playback.Error = playback.Unsupported
	h.refresh()
	rect(t, h, "Playing: P1 · First")
	rect(t, h, "P2 · Second · requested")
	if !access(t, h, "Next").Disabled {
		t.Fatal("last part next enabled")
	}
	click(t, h, "Retry selection")
	click(t, h, "Retry playback")
	if h.player.Calls[len(h.player.Calls)-2].Name != "retry-selection" || h.player.Calls[len(h.player.Calls)-1].Name != "retry-playback" {
		t.Fatal("retry targets")
	}
	h.player.Err = errors.New("private locator must not be shown")
	click(t, h, "Play")
	rect(t, h, "Action unavailable · "+string(playback.Media))
	if h.ui.HasText("private locator must not be shown") {
		t.Fatal("raw error exposed")
	}
}

func TestSingleAndDoubleVideoClicks(t *testing.T) {
	t.Run("press time counts toward recognition", func(t *testing.T) {
		h := newHarness()
		defer h.ui.Close()
		point := rect(t, h, "Video surface").Center()
		h.ui.Press(point, 0)
		h.ui.Advance(200 * time.Millisecond)
		h.ui.Release(point)
		h.ui.Advance(180 * time.Millisecond)
		wantCalls(t, h)
		h.ui.Advance(100 * time.Millisecond)
		wantCalls(t, h, playertest.Call{Name: "toggle"})
	})
	t.Run("space supersedes pending click", func(t *testing.T) {
		h := newHarness()
		defer h.ui.Close()
		videoClick(t, h)
		h.ui.Key(0, gui.KeySpace)
		h.ui.Advance(time.Second)
		wantCalls(t, h, playertest.Call{Name: "toggle"})
	})
	t.Run("new selection cancels click before generation changes", func(t *testing.T) {
		h := newHarness()
		defer h.ui.Close()
		videoClick(t, h)
		h.player.Current.SelectedPart = "part-2"
		h.player.Current.ResolvingPart = "part-2"
		h.refresh()
		h.ui.Advance(time.Second)
		wantCalls(t, h)
	})
	t.Run("single delayed", func(t *testing.T) {
		h := newHarness()
		start := h.view.now()
		videoClick(t, h)
		h.ui.Advance(499*time.Millisecond - h.view.now().Sub(start) - 16*time.Millisecond)
		if elapsed := h.view.now().Sub(start); elapsed != 499*time.Millisecond {
			t.Fatalf("clock before delayed click = %v", elapsed)
		}
		wantCalls(t, h)
		h.ui.Advance(20 * time.Millisecond)
		wantCalls(t, h, playertest.Call{Name: "toggle"})
	})
	t.Run("resize preserves single click deadline", func(t *testing.T) {
		harness := newHarness()
		defer harness.ui.Close()
		videoClick(t, harness)
		harness.ui.Advance(200 * time.Millisecond)
		harness.ui.Resize(800, 600)
		wantCalls(t, harness)
		harness.ui.Advance(300 * time.Millisecond)
		wantCalls(t, harness, playertest.Call{Name: "toggle"})
		harness.ui.Advance(time.Second)
		wantCalls(t, harness, playertest.Call{Name: "toggle"})
	})
	for _, change := range []string{"video", "generation"} {
		t.Run("resize cancels click after changing "+change, func(t *testing.T) {
			harness := newHarness()
			defer harness.ui.Close()
			videoClick(t, harness)
			if change == "video" {
				harness.player.Current.Video.ID = "other-video"
			} else {
				harness.player.Current.Playback.Generation++
			}
			harness.ui.Resize(800, 600)
			harness.ui.Advance(time.Second)
			wantCalls(t, harness)
		})
	}
	t.Run("double fullscreen only", func(t *testing.T) {
		h := newHarness()
		videoClick(t, h)
		h.ui.Advance(100 * time.Millisecond)
		secondVideoClick(t, h)
		h.ui.Advance(time.Second)
		wantCalls(t, h)
		if !h.full || h.fullscreenCalls != 1 {
			t.Fatalf("full=%v calls=%d", h.full, h.fullscreenCalls)
		}
	})
	t.Run("control cancels pending", func(t *testing.T) {
		h := newHarness()
		videoClick(t, h)
		click(t, h, "Mute")
		h.ui.Advance(time.Second)
		wantCalls(t, h, playertest.Call{Name: "mute"})
	})
	t.Run("popup dismiss does not toggle", func(t *testing.T) {
		h := newHarness()
		click(t, h, "Parts")
		videoClick(t, h)
		h.ui.Advance(time.Second)
		wantCalls(t, h)
		if h.view.partsOpen.Peek() {
			t.Fatal("popup remains open")
		}
	})
}

func TestVideoPressHighlightsTransportUntilDoubleClick(t *testing.T) {
	h := newRealHarness(t)
	h.ui.SetReduceMotion(true)
	h.player.Current.Playback.State = playback.Playing
	h.player.Current.DesiredPlaying = true
	h.refresh()
	point := rect(t, h, "视频画面").Center()
	button := rect(t, h, "暂停")
	x, y := int(button.X+5), int(button.Center().Y)
	before := h.ui.Image().RGBAAt(x, y)
	h.ui.Press(point, 0)
	pressed := h.ui.Image().RGBAAt(x, y)
	h.ui.Release(point)
	h.ui.Advance(350 * time.Millisecond)
	if pressed == before || h.ui.Image().RGBAAt(x, y) == before || h.ui.HasText("P1 · 第一集 · 已暂停") {
		t.Errorf("missing press feedback or premature pause: %v -> %v", before, pressed)
	}
	h.ui.ClickCount(point, 2)
	h.ui.Advance(time.Second)
	wantCalls(t, h)
	if !h.full || h.fullscreenCalls != 1 {
		t.Fatalf("fullscreen toggled %d times", h.fullscreenCalls)
	}
}

func TestKeyboardRoutingAndPopupEscape(t *testing.T) {
	h := newHarness()
	for _, key := range []gui.Key{gui.KeySpace, gui.KeyLeft, gui.KeyRight, gui.KeyDown, gui.KeyUp, gui.KeyM} {
		h.ui.Key(0, key)
	}
	wantCalls(t, h, playertest.Call{Name: "toggle"}, playertest.Call{Name: "seek", Value: 0}, playertest.Call{Name: "seek", Value: 6}, playertest.Call{Name: "volume", Value: h.player.Current.Volume - .05}, playertest.Call{Name: "volume", Value: .25}, playertest.Call{Name: "mute"})
	h.player.Calls = nil
	click(t, h, "Play")
	h.ui.Key(0, gui.KeySpace)
	wantCalls(t, h, playertest.Call{Name: "toggle"}, playertest.Call{Name: "toggle"})
	h.player.Calls = nil
	click(t, h, "Volume")
	h.ui.Key(0, gui.KeyRight)
	if len(h.player.Calls) != 2 || h.player.Calls[1].Name != "volume" {
		t.Fatalf("focused slider key stolen: %+v", h.player.Calls)
	}
	h.full = true
	h.refresh()
	click(t, h, "Parts")
	h.ui.Key(0, gui.KeyEscape)
	if h.view.partsOpen.Peek() || !h.full {
		t.Fatal("escape must dismiss popup first")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.full {
		t.Fatal("second escape must exit fullscreen")
	}
}

func TestPlayerSliderPageKeys(t *testing.T) {
	harness := newHarness()
	defer harness.ui.Close()
	for _, label := range []string{"Seek position", "Volume"} {
		if err := harness.ui.Focus(label); err != nil {
			t.Fatal(err)
		}
		harness.ui.Key(gui.Shift, gui.KeyPageUp)
		harness.ui.Key(0, gui.KeyPageUp)
		harness.ui.Key(0, gui.KeyPageDown)
	}
	wantCalls(t, harness, playertest.Call{Name: "seek", Value: 2}, playertest.Call{Name: "seek", Value: 1}, playertest.Call{Name: "volume", Value: .3}, playertest.Call{Name: "volume", Value: .1})
	harness.player.Calls = nil
	harness.player.Current.Playback.Duration = 750 * time.Millisecond
	harness.player.Current.Playback.Position = 600 * time.Millisecond
	harness.refresh()
	if err := harness.ui.Focus("Seek position"); err != nil {
		t.Fatal(err)
	}
	harness.ui.Key(0, gui.KeyPageUp)
	harness.player.Current.Resuming = true
	harness.refresh()
	harness.ui.Key(0, gui.KeyPageDown)
	wantCalls(t, harness, playertest.Call{Name: "seek", Value: .7})
}

func TestSeekBecomesAvailableAtFractionalDuration(t *testing.T) {
	h := newHarness()
	defer h.ui.Close()
	sample := &h.player.Current.Playback
	sample.Duration, sample.Position = 0, 0
	h.refresh()
	if !access(t, h, "Seek position").Disabled {
		t.Fatal("seek enabled before the duration was known")
	}
	h.ui.Key(0, gui.KeyRight)
	wantCalls(t, h)

	sample.Duration, sample.Position = 300*time.Millisecond, 200*time.Millisecond
	h.refresh()
	if a := access(t, h, "Seek position"); a.Disabled || a.Now != .2 || a.Max != .3 {
		t.Fatalf("wrong initial seek range: %+v", a)
	}
	if err := h.ui.Focus("Seek position"); err != nil {
		t.Fatal(err)
	}
	h.ui.Key(0, gui.KeyPageUp)
	h.ui.KeyRepeat(0, gui.KeyPageUp)
	h.ui.Key(0, gui.KeyPageDown)
	wantCalls(t, h, playertest.Call{Name: "seek", Value: .3}, playertest.Call{Name: "seek", Value: .2})
}

func TestSeekCaptureRetiresOnDurationChange(t *testing.T) {
	harness := newHarness()
	defer harness.ui.Close()
	point := rect(t, harness, "Seek position").Center()
	harness.ui.Press(point, 0)
	wantCalls(t, harness, playertest.Call{Name: "seek", Value: 5})
	harness.player.Current.Playback.Duration = 8 * time.Second
	harness.player.Current.Playback.Position = 2 * time.Second
	harness.refresh()
	if seek := access(t, harness, "Seek position"); seek.Now != 2 || seek.Max != 8 {
		t.Fatalf("duration correction retained drag target: %+v", seek)
	}
	point.X += 30
	harness.ui.MoveTo(point)
	harness.ui.Release(point)
	harness.player.Current.Playback.Position = 3 * time.Second
	harness.refresh()
	if seek := access(t, harness, "Seek position"); seek.Now != 3 {
		t.Fatalf("old capture blocked subsequent position: %+v", seek)
	}
	wantCalls(t, harness, playertest.Call{Name: "seek", Value: 5})
}

func TestSeekReleaseIgnoresStaleSamplesUntilLatestTarget(t *testing.T) {
	h := newHarness()
	defer h.ui.Close()
	r := rect(t, h, "Seek position")
	point := r.Center()
	h.ui.Press(point, 0)
	point.X += r.W / 4
	h.ui.MoveTo(point)
	h.ui.Release(point)
	target := h.player.Calls[len(h.player.Calls)-1].Value
	if target < 7 || target >= 8 {
		t.Fatalf("drag did not move past the initial press: %v", h.player.Calls)
	}
	for _, old := range []time.Duration{time.Second, 5 * time.Second} {
		h.player.Current.Playback.Position = old
		h.ui.Advance(100 * time.Millisecond)
		h.refresh()
		if got := access(t, h, "Seek position").Now; got != target || !h.ui.HasText("00:07 / 00:10") {
			t.Fatalf("stale %s moved thumb to %g, want %g and matching clock", old, got, target)
		}
	}
	h.player.Current.Playback.Position = time.Duration(target * float64(time.Second))
	h.refresh()
	h.player.Current.Playback.Position = 9 * time.Second
	h.refresh()
	if got := access(t, h, "Seek position").Now; got != 9 {
		t.Fatalf("thumb stuck at %g after confirmation", got)
	}
}

func TestSeekReleaseFallsBackOnFailureOrTimeout(t *testing.T) {
	for _, err := range []error{nil, playback.Invalid} {
		h := newHarness()
		defer h.ui.Close()
		h.player.Err = err
		h.ui.ClickAt(rect(t, h, "Seek position").Center())
		if err == nil {
			h.ui.Advance(6 * time.Second)
		}
		h.refresh()
		if got := access(t, h, "Seek position").Now; got != 1 {
			t.Fatalf("seek error %v left thumb at %g", err, got)
		}
	}
}

func TestSliderCaptureSamplesAndReplacement(t *testing.T) {
	for _, label := range []string{"Seek position", "Volume"} {
		t.Run(label, func(t *testing.T) {
			h := newHarness()
			r := rect(t, h, label)
			x, y := r.X+r.W/2, r.Y+r.H/2
			h.ui.Press(gui.Point{X: x, Y: y}, 0)
			h.ui.MoveTo(gui.Point{X: x, Y: y + 100})
			if len(h.player.Calls) != 1 {
				t.Fatalf("press=%+v", h.player.Calls)
			}
			h.player.Current.Playback.Position = 2 * time.Second
			h.player.Current.Volume = .8
			h.refresh()
			h.refresh()
			held := 5.
			if label == "Volume" {
				held = .5
			}
			if a := access(t, h, label); a.Now != held || len(h.player.Calls) != 1 {
				t.Fatalf("held=%v calls=%+v", a.Now, h.player.Calls)
			}
			h.ui.Release(gui.Point{X: x, Y: y + 100})
			h.refresh()
			want := 5.
			if label == "Volume" {
				want = .8
			}
			if a := access(t, h, label); a.Now != want || len(h.player.Calls) != 1 {
				t.Fatalf("release=%v calls=%+v", a.Now, h.player.Calls)
			}
			h.ui.Press(gui.Point{X: x, Y: y}, 0)
			count := len(h.player.Calls)
			h.player.Current.Playback.Generation++
			h.player.Current.Playback.Position = 3 * time.Second
			h.player.Current.Volume = .7
			h.refresh()
			h.ui.MoveTo(gui.Point{X: x + 20, Y: y})
			h.ui.Release(gui.Point{X: x + 20, Y: y})
			h.refresh()
			want = 3.
			if label == "Volume" {
				want = .7
			}
			if a := access(t, h, label); a.Now != want || len(h.player.Calls) != count || h.view.seek.pressed || h.view.volume.pressed {
				t.Fatalf("replacement=%v calls=%+v count=%d", a.Now, h.player.Calls, count)
			}
		})
	}
}

func TestControlsReverseDuringAutoHide(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Playback.State = playback.Playing
	h.player.Current.DesiredPlaying = true
	h.view.active()
	h.refresh()
	h.ui.Advance(200 * time.Millisecond)
	button := rect(t, h, "暂停")
	// Sample the left stroke of the white pause icon over the dark video.
	level := func() uint8 { return h.ui.Image().RGBAAt(int(button.Center().X-3), int(button.Center().Y)).R }
	full := level()
	for _, frames := range []int{1, 3, 5} {
		h.ui.Advance(overlayDelay)
		h.refresh()
		for i := 1; i < frames; i++ {
			h.ui.Frame()
		}
		if _, ok := h.ui.AccessNamed("暂停"); ok {
			t.Fatal("exiting controls still accessible")
		}
		before := level()
		h.ui.MoveTo(gui.Point{X: 40 + float32(frames), Y: 40})
		if after := level(); before == full || after < before || after > full {
			t.Errorf("reveal after %d frames: %d -> %d (full %d)", frames, before, after, full)
		}
		rect(t, h, "暂停")
		if frames == 5 {
			h.ui.Key(0, gui.KeySpace)
			wantCalls(t, h, playertest.Call{Name: "toggle"})
		}
	}
}

func TestOverlayClockAndState(t *testing.T) {
	for _, state := range []playback.State{playback.Playing, playback.Paused, playback.Loading, playback.Failed, playback.Ended} {
		t.Run(string(state), func(t *testing.T) {
			h := newHarness()
			h.player.Current.Playback.State = state
			h.refresh()
			h.ui.Advance(3100 * time.Millisecond)
			_, visible := h.ui.Find("Seek position")
			if visible != (state != playback.Playing) {
				t.Fatalf("visible=%v", visible)
			}
			if state == playback.Playing {
				r := rect(t, h, "Video surface")
				h.ui.MoveTo(gui.Point{X: r.X + 20, Y: r.Y + 20})
				h.ui.Frame()
				rect(t, h, "Seek position")
			}
		})
	}
	for _, keep := range []string{"hover", "focus", "drag", "popup"} {
		t.Run(keep, func(t *testing.T) {
			h := newHarness()
			h.player.Current.Playback.State = playback.Playing
			h.refresh()
			switch keep {
			case "hover":
				r := rect(t, h, "Play")
				h.ui.MoveTo(r.Center())
			case "focus":
				click(t, h, "Play")
				h.ui.MoveTo(gui.Point{})
			case "drag":
				r := rect(t, h, "Seek position")
				h.ui.Press(r.Center(), 0)
				h.ui.MoveTo(gui.Point{})
			case "popup":
				click(t, h, "Parts")
				h.ui.MoveTo(gui.Point{})
			}
			h.ui.Advance(3100 * time.Millisecond)
			rect(t, h, "Seek position")
		})
	}
}

func TestSampledUpdatesAndDisabledControls(t *testing.T) {
	h := newHarness()
	h.player.Current.Playback.Position = 2500 * time.Millisecond
	h.player.Current.Volume = .75
	h.player.Current.Rate = 1.5
	h.refresh()
	h.refresh()
	wantCalls(t, h)
	if access(t, h, "Seek position").Now != 2.5 || access(t, h, "Volume").Now != .75 {
		t.Fatal("sample not presented")
	}
	for _, state := range []playback.State{playback.Idle, playback.Loading, playback.Ready, playback.Paused, playback.Playing, playback.Ended, playback.Failed, playback.Closed} {
		for _, duration := range []time.Duration{0, 10 * time.Second} {
			h.player.Current.Playback.State = state
			h.player.Current.Playback.Duration = duration
			h.refresh()
			seekEnabled := duration > 0 && (state == playback.Ready || state == playback.Paused || state == playback.Playing)
			if access(t, h, "Seek position").Disabled == seekEnabled {
				t.Fatalf("seek disabled state=%s duration=%s", state, duration)
			}
			for _, label := range []string{"Play", "Mute", "Volume", "Playback speed"} {
				if access(t, h, label).Disabled != (state == playback.Idle || state == playback.Closed) {
					t.Fatalf("%s disabled in %s", label, state)
				}
			}
		}
	}
	wantCalls(t, h)
}

func TestShortcutClampsAndRepeatedToggle(t *testing.T) {
	h := newHarness()
	h.player.Current.Playback.Position = 9 * time.Second
	h.player.Current.Volume = .99
	h.refresh()
	h.ui.Key(0, gui.KeyRight)
	h.ui.Key(0, gui.KeyUp)
	h.player.Current.Playback.Position = time.Second
	h.player.Current.Volume = .01
	h.refresh()
	h.ui.Key(0, gui.KeyLeft)
	h.ui.Key(0, gui.KeyDown)
	wantCalls(t, h, playertest.Call{Name: "seek", Value: 10}, playertest.Call{Name: "volume", Value: 1}, playertest.Call{Name: "seek", Value: 0}, playertest.Call{Name: "volume", Value: 0})
	h.player.Calls = nil
	h.ui.KeyRepeat(0, gui.KeySpace)
	h.ui.KeyRepeat(0, gui.KeyM)
	h.ui.KeyRepeat(0, gui.KeyF)
	wantCalls(t, h)
	if h.full {
		t.Fatal("key repeat toggled fullscreen")
	}
}
