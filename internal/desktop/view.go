// Package desktop presents the client and fixture preview without owning playback
// or windows.
package desktop

import (
	"errors"
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/playback"
)

const overlayDelay = 3 * time.Second

// View is UI-thread-only and lives for the window's lifetime. Composition supplies
// the native fullscreen state and positive platform double-click interval. Now
// may be nil to use the window clock. Render pumps source and playback events
// on the UI thread; RenderSized leaves that pump to the client.
type View struct {
	save                 func(catalog.VideoID, string, bool)
	OpenCreator          func(int64) error
	Player               app.Player
	AfterTick            func()
	Danmaku              *danmakuview.View
	Surface              func(*gui.Context, float32, float32)
	Cover                func(*gui.Context, string)
	Fullscreen           func() bool
	SetFullscreen        func(bool)
	Now                  func() time.Time
	DoubleClickInterval  time.Duration
	RealContent          bool
	DanmakuError         catalog.Code
	DanmakuPrefetchError catalog.Code
	RetryDanmaku         func() error

	Panel                *WatchPanel
	theater              bool
	back                 func()
	mount                *playerMount
	lastActivity         time.Time
	pendingClick         time.Time
	cancelClick          func()
	generation           uint64
	seek, volume         sliderState
	partsOpen, speedOpen *gui.Signal[bool]
	danmakuOpen          *gui.Signal[bool]
	qualityOpen          *gui.Signal[bool]
	qualityPart          catalog.PartID
	resuming             bool
	seekEpoch            uint64
	controlsHeld         bool
	lastError            playback.ErrorCode
	lastContentError     catalog.Code
	lastDanmakuError     catalog.Code
}

type sliderState struct {
	value   *gui.Signal[float64]
	pressed bool
}

func (slider *sliderState) sample(value float64) {
	if !slider.pressed {
		slider.value.Set(value)
	}
}

func (v *View) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	if v.mount != nil {
		return v.mount.window.Now()
	}
	return time.Now()
}

func (v *View) active() { v.lastActivity = v.now() }

func (v *View) clearClick() {
	if v.cancelClick != nil {
		v.cancelClick()
		v.cancelClick = nil
	}
	v.pendingClick = time.Time{}
}

func (v *View) menuOpen() bool {
	return v.partsOpen.Peek() || v.speedOpen.Peek() || v.danmakuOpen.Peek() || v.qualityOpen.Peek()
}

func (v *View) setMenu(open *gui.Signal[bool]) {
	for _, menu := range []*gui.Signal[bool]{v.partsOpen, v.speedOpen, v.danmakuOpen, v.qualityOpen} {
		if menu != nil {
			menu.Set(menu == open)
		}
	}
}

func (v *View) retireInput() {
	v.setMenu(nil)
	v.seek.pressed, v.volume.pressed, v.controlsHeld = false, false, false
	v.clearClick()
}

func (v *View) action(fn func() error) {
	v.clearClick()
	v.lastError = playback.NoError
	v.lastContentError = catalog.None
	if err := fn(); err != nil {
		var code playback.ErrorCode
		var content catalog.Code
		if errors.As(err, &code) {
			v.lastError = code
		} else if v.RealContent && errors.As(err, &content) && content != catalog.None {
			v.lastContentError = content
		} else {
			v.lastError = playback.Media
		}
	}
	v.active()
	v.Refresh()
}

func (v *View) fullscreen(enabled bool) {
	v.clearClick()
	v.SetFullscreen(enabled)
	v.active()
	v.Refresh()
}

func (v *View) Theater() bool { return v.theater }

func (v *View) toggleTheater() {
	if !v.RealContent || v.Fullscreen() {
		return
	}
	v.retireInput()
	v.theater = !v.theater
	v.active()
	v.Refresh()
}

func (v *View) toggleDanmaku() {
	if v.Danmaku == nil {
		return
	}
	settings := v.Danmaku.Settings()
	settings.Visible = !settings.Visible
	if v.Danmaku.Configure(settings) == nil {
		v.active()
		v.Refresh()
	}
}

func (v *View) overlayVisible(s app.State) bool {
	return s.Closing || s.ResolvingPart != "" || s.Resuming || s.ResumeError != catalog.None ||
		s.SelectionError != catalog.None || s.PlaybackRetryError != catalog.None ||
		v.lastError != playback.NoError || v.lastContentError != catalog.None ||
		s.Playback.State != playback.Playing || v.controlsHeld || v.seek.pressed || v.volume.pressed ||
		v.menuOpen() || v.now().Sub(v.lastActivity) < overlayDelay
}

func (v *View) videoInput(video gui.Element) {
	mount := v.mount
	var dismiss, suppress bool
	var pressedGeneration uint64
	video.OnPointerMove(func(float32, float32) {
		if !closed(mount.current.Peek().State) {
			v.active()
			mount.visible.Set(true)
		}
	})
	video.ObserveInput(func(event gui.InputEvent) {
		if event.Kind == gui.InputPointerDown && event.Button == 0 {
			dismiss = v.menuOpen()
		}
	})
	video.OnPointer(func(event gui.PointerEvent) {
		if event.Kind != gui.PointerPress || event.Button != 0 {
			return
		}
		pressedGeneration = v.generation
		suppress = dismiss || closed(mount.current.Peek().State)
		if suppress {
			v.clearClick()
		} else if event.Clicks == 2 {
			suppress = true
			v.fullscreen(!v.Fullscreen())
		}
	})
	video.OnClick(func() {
		if suppress || pressedGeneration != v.generation || !usable(mount.current.Peek().State) {
			return
		}
		v.clearClick()
		window, videoID, generation := mount.window, mount.current.Peek().Video.ID, v.generation
		v.pendingClick = v.now().Add(v.DoubleClickInterval)
		v.active()
		v.cancelClick = window.After(v.DoubleClickInterval, func() {
			if v.mount == nil || v.mount.window != window || v.pendingClick.IsZero() {
				return
			}
			v.cancelClick, v.pendingClick = nil, time.Time{}
			state := v.Player.State()
			if state.Video.ID == videoID && state.Playback.Generation == generation && usable(state) && !v.menuOpen() {
				v.action(v.Player.Toggle)
			}
		})
	})
}

// A mouse click gives a button invisible focus. Reserve Space for playback
// until keyboard navigation explicitly puts a focus ring on the button.
func (v *View) playbackButton(button gui.Element) gui.Element {
	mount := v.mount
	return button.OnKey(func(k gui.KeyEvent) bool {
		if k.Key != gui.KeySpace || k.Mods != 0 || button.FocusVisible() || v.menuOpen() {
			return false
		}
		if v.mount == mount && (mount.shortcuts == nil || mount.shortcuts()) && !k.Repeat && usable(v.Player.State()) {
			v.action(v.Player.Toggle)
		}
		return true
	})
}

func (v *View) shortcuts(enabled func() bool) {
	mount := v.mount
	bind := func(key gui.Key, handle func(app.State)) {
		gui.Shortcut(0, key, func() {
			if v.mount != mount || enabled != nil && !enabled() {
				return
			}
			if key != gui.KeyEscape && v.menuOpen() {
				return
			}
			if state := v.Player.State(); !closed(state) {
				handle(state)
			}
		})
	}
	bind(gui.KeyEscape, func(app.State) {
		if v.menuOpen() {
			v.setMenu(nil)
			v.active()
		} else if v.Fullscreen() {
			v.fullscreen(false)
		} else if !mount.window.ShortcutRepeated() {
			if v.theater {
				v.toggleTheater()
			} else if v.back != nil {
				v.back()
			}
		}
	})
	if v.RealContent {
		bind(gui.KeyT, func(app.State) {
			if !mount.window.ShortcutRepeated() {
				v.toggleTheater()
			}
		})
		bind(gui.KeyD, func(app.State) {
			if !mount.window.ShortcutRepeated() {
				v.toggleDanmaku()
			}
		})
	}
	bind(gui.KeyF, func(app.State) {
		if !mount.window.ShortcutRepeated() {
			v.fullscreen(!v.Fullscreen())
		}
	})
	bind(gui.KeySpace, func(state app.State) {
		if !mount.window.ShortcutRepeated() && usable(state) {
			v.action(v.Player.Toggle)
		}
	})
	bind(gui.KeyM, func(state app.State) {
		if !mount.window.ShortcutRepeated() && usable(state) {
			v.action(v.Player.ToggleMute)
		}
	})
	for _, step := range []struct {
		key   gui.Key
		delta time.Duration
	}{{gui.KeyLeft, -5 * time.Second}, {gui.KeyRight, 5 * time.Second}} {
		bind(step.key, func(state app.State) {
			if seekable(state) {
				position := max(time.Duration(0), min(state.Playback.Duration, state.Playback.Position+step.delta))
				v.seekTo(position)
			}
		})
	}
	for _, step := range []struct {
		key   gui.Key
		delta float64
	}{{gui.KeyDown, -.05}, {gui.KeyUp, .05}} {
		bind(step.key, func(state app.State) {
			if usable(state) {
				level := max(0., min(1., state.Volume+step.delta))
				v.action(func() error { return v.Player.SetVolume(level) })
			}
		})
	}
}

func closed(s app.State) bool {
	return s.Closing || s.Playback.State == playback.Closed
}
func partsReady(s app.State) bool {
	return s.DetailPhase == app.DetailReady && !closed(s)
}
func usable(s app.State) bool {
	return partsReady(s) && (s.ResolvingPart != "" || s.Playback.State != playback.Idle)
}
func seekable(s app.State) bool {
	return partsReady(s) && !s.Resuming && s.Playback.Duration > 0 && (s.Playback.State == playback.Ready || s.Playback.State == playback.Paused || s.Playback.State == playback.Playing)
}

func qualityReady(s app.State) bool {
	return partsReady(s) && s.PlaybackPart != "" && len(s.Qualities) > 0 &&
		s.SelectedPart == s.PlaybackPart && (s.ResolvingPart == "" || s.ResolvingPart == s.PlaybackPart) &&
		s.Playback.State != playback.Ended
}

func (v *View) words(fixture, real string) string {
	if v.RealContent {
		return real
	}
	return fixture
}

func (v *View) partTitle(s app.State, id catalog.PartID) string {
	if v.RealContent {
		for i, p := range s.Video.Parts {
			if p.ID == id {
				return fmt.Sprintf("P%d · %s", i+1, p.Title)
			}
		}
		return "尚未加载分集"
	}
	return partTitle(s, id)
}
func partTitle(s app.State, id catalog.PartID) string {
	for i, p := range s.Video.Parts {
		if p.ID == id {
			return fmt.Sprintf("P%d · %s", i+1, p.Title)
		}
	}
	return "No part loaded"
}
