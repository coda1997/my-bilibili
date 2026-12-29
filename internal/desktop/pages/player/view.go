// Package player presents a playback session in the client or fixture preview.
package player

import (
	"errors"
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/video"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/playback"
)

const overlayDelay = 3 * time.Second

// View is UI-thread-only and lives for one video. Composition supplies
// the native fullscreen state and positive platform double-click interval. Now
// may be nil to use the window clock. Render pumps source and playback events
// on the UI thread; RenderSized leaves that pump to the client.
type View struct {
	actions              *video.Actions
	opening              video.Opening
	PicturePresented     func() bool
	presented            bool
	OpenCreator          func(int64) error
	Player               app.Player
	AfterTick            func()
	Danmaku              *danmakuview.View
	Surface              func(*gui.Context, float32, float32)
	Cover                func(*gui.Context, string)
	Fullscreen           func() bool
	SetFullscreen        func(bool)
	PictureInPicture     func()
	ClosePicture         func()
	Now                  func() time.Time
	DoubleClickInterval  time.Duration
	RealContent          bool
	DanmakuError         catalog.Code
	DanmakuPrefetchError catalog.Code
	RetryDanmaku         func() error

	Panel                *WatchPanel
	Engagement           EngagementState
	Engage               func(catalog.EngagementChange) error
	engagementDialog     *gui.Signal[catalog.EngagementAction]
	theater              bool
	columnsKnown, wide   bool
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
	lineOpen             *gui.Signal[bool]
	modeOpen             *gui.Signal[bool]
	qualityPart          catalog.PartID
	resuming             bool
	seekEpoch            uint64
	controlsHeld         bool
	lastError            playback.ErrorCode
	lastContentError     catalog.Code
	lastDanmakuError     catalog.Code
}

// Host supplies client actions for the current mount. The session and window
// retain ownership of playback resources and fullscreen transitions.
type Host struct {
	Back      func()
	Shortcuts func() bool
	Actions   *video.Actions
	Opening   video.Opening
}

func (v *View) RenderEmbedded(window *gui.Context, width, height float32, host Host) {
	v.back, v.actions, v.opening = host.Back, host.Actions, host.Opening
	v.render(window, max(width, 1), max(height, 1), host.Shortcuts)
}

func (v *View) Detach() {
	v.retireInput()
	if v.Fullscreen() && v.SetFullscreen != nil {
		v.SetFullscreen(false)
	}
}

func (v *View) TheaterTitle() string {
	if v.mount == nil || !v.mount.titleInToolbar() {
		return ""
	}
	return v.mount.current.Get().Video.Title
}

func (v *View) BlocksCommands() bool {
	return v.mount != nil && (v.menuOpen() || v.seek.pressed || v.volume.pressed)
}

func (v *View) TogglePlayback() { v.action(v.Player.Toggle) }
func (v *View) ToggleMute()     { v.action(v.Player.ToggleMute) }
func (v *View) RefreshLive()    { v.action(v.Player.RefreshLive) }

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
	if v.mount != nil && v.mount.videoPressed != nil {
		v.mount.videoPressed.Set(false)
	}
}

func (v *View) menuOpen() bool {
	return v.partsOpen.Peek() || v.speedOpen.Peek() || v.danmakuOpen.Peek() || v.qualityOpen.Peek() || v.lineOpen.Peek() || v.modeOpen.Peek() || v.engagementDialog.Peek() != 0
}

func (v *View) setMenu(open *gui.Signal[bool]) {
	if v.engagementDialog != nil {
		v.engagementDialog.Set(0)
	}
	for _, menu := range []*gui.Signal[bool]{v.partsOpen, v.speedOpen, v.danmakuOpen, v.qualityOpen, v.lineOpen, v.modeOpen} {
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

func (v *View) ToggleTheater() {
	if !v.RealContent || v.Fullscreen() {
		return
	}
	v.retireInput()
	v.theater = !v.theater
	v.active()
	v.Refresh()
}

func (v *View) ToggleDanmaku() {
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
	if v.ClosePicture != nil {
		return v.mount.hovered || v.controlsHeld || v.seek.pressed || v.volume.pressed
	}
	if v.RealContent && s.PlaybackPart == "" && (s.DetailPhase == app.DetailInitial || s.DetailPhase == app.DetailLoading) {
		return false
	}
	liveStopped := s.Video.IsLive() && s.DetailPhase == app.DetailReady && s.Video.Live != nil && s.Video.Live.Status != catalog.LiveStreaming
	return s.Closing || s.ResolvingPart != "" || s.Resuming || s.ResumeError != catalog.None ||
		s.SelectionError != catalog.None || s.PlaybackRetryError != catalog.None ||
		s.Reconnecting || s.ReconnectExhausted || liveStopped ||
		v.lastError != playback.NoError || v.lastContentError != catalog.None ||
		s.Playback.State != playback.Playing || v.controlsHeld || v.seek.pressed || v.volume.pressed ||
		v.menuOpen() || v.now().Sub(v.lastActivity) < overlayDelay
}

func (v *View) videoInput(video gui.Element) {
	mount := v.mount
	var dismiss bool
	var deadline time.Time
	video.OnPointerMove(func(float32, float32) {
		state := mount.current.Peek().State
		if !Closed(state) {
			v.active()
			mount.visible.Set(v.overlayVisible(state))
		}
	})
	video.ObserveInput(func(event gui.InputEvent) {
		if event.Kind == gui.InputPointerDown && event.Button == 0 {
			dismiss = v.menuOpen()
		}
	})
	video.OnPointer(func(event gui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case gui.PointerPress:
			v.clearClick()
			state := mount.current.Peek().State
			if dismiss || Closed(state) {
				return
			}
			if event.Clicks == 2 {
				v.fullscreen(!v.Fullscreen())
				return
			}
			if Usable(state) {
				// Double clicks are recognized on the second press. Count the
				// first press toward that interval, but only commit a valid click.
				deadline = v.now().Add(v.DoubleClickInterval)
				v.active()
				mount.visible.Set(true)
				mount.videoPressed.Set(true)
			}
		case gui.PointerCancel, gui.PointerRelease:
			if event.Kind == gui.PointerCancel || !mount.videoPressed.Peek() {
				deadline = time.Time{}
			}
			mount.videoPressed.Set(false)
		}
	})
	video.OnClick(func() {
		if deadline.IsZero() || !Usable(mount.current.Peek().State) {
			return
		}
		frame := mount.current.Peek()
		window, videoID, part, generation := mount.window, frame.Video.ID, frame.SelectedPart, v.generation
		v.pendingClick = deadline
		mount.videoPressed.Set(true)
		v.cancelClick = window.After(max(0, deadline.Sub(v.now())), func() {
			if v.mount == nil || v.mount.window != window || v.pendingClick.IsZero() {
				return
			}
			v.cancelClick = nil
			v.clearClick()
			state := v.Player.State()
			if state.Video.ID == videoID && state.SelectedPart == part && state.Playback.Generation == generation && Usable(state) && !v.menuOpen() {
				v.TogglePlayback()
			}
		})
	})
}

// A mouse click gives a button invisible focus. Reserve Space for playback
// until keyboard navigation explicitly puts a focus ring on the button.
func (v *View) PlaybackButton(button gui.Element) gui.Element {
	mount := v.mount
	return button.OnKey(func(k gui.KeyEvent) bool {
		if k.Key != gui.KeySpace || k.Mods != 0 || button.FocusVisible() || v.menuOpen() {
			return false
		}
		if v.mount == mount && (mount.shortcuts == nil || mount.shortcuts()) && !k.Repeat && Usable(v.Player.State()) {
			v.TogglePlayback()
		}
		return true
	})
}

func (v *View) shortcuts(enabled func() bool) {
	mount := v.mount
	bind := func(key gui.Key, handle func(app.State)) {
		gui.Shortcut(0, key, func() {
			if v.mount != mount || mount.window.FocusTakesText() || enabled != nil && !enabled() {
				return
			}
			if key != gui.KeyEscape && v.menuOpen() {
				return
			}
			if state := v.Player.State(); !Closed(state) {
				handle(state)
			}
		})
	}
	bind(gui.KeyEscape, func(app.State) {
		if v.ClosePicture != nil {
			if !mount.window.ShortcutRepeated() {
				v.PictureInPicture()
			}
		} else if v.menuOpen() {
			v.setMenu(nil)
			v.active()
		} else if v.Fullscreen() {
			v.fullscreen(false)
		} else if !mount.window.ShortcutRepeated() {
			if v.theater {
				v.ToggleTheater()
			} else if v.back != nil {
				v.back()
			}
		}
	})
	if v.PictureInPicture != nil {
		bind(gui.KeyP, func(state app.State) {
			if !mount.window.ShortcutRepeated() && !v.BlocksCommands() && (v.ClosePicture != nil || CanFloat(state)) {
				v.PictureInPicture()
			}
		})
	}
	if v.RealContent {
		bind(gui.KeyD, func(state app.State) {
			if !mount.window.ShortcutRepeated() && !state.Video.IsLive() {
				v.ToggleDanmaku()
			}
		})
	}
	if v.ClosePicture == nil {
		if v.RealContent {
			bind(gui.KeyT, func(app.State) {
				if !mount.window.ShortcutRepeated() {
					v.ToggleTheater()
				}
			})
		}
		bind(gui.KeyF, func(app.State) {
			if !mount.window.ShortcutRepeated() {
				v.fullscreen(!v.Fullscreen())
			}
		})
	}
	bind(gui.KeySpace, func(state app.State) {
		if !mount.window.ShortcutRepeated() && Usable(state) {
			v.TogglePlayback()
		}
	})
	bind(gui.KeyM, func(state app.State) {
		if !mount.window.ShortcutRepeated() && Usable(state) {
			v.ToggleMute()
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
			if Usable(state) {
				level := max(0., min(1., state.Volume+step.delta))
				v.action(func() error { return v.Player.SetVolume(level) })
			}
		})
	}
}

func Closed(s app.State) bool {
	return s.Closing || s.Playback.State == playback.Closed
}
func partsReady(s app.State) bool {
	return s.DetailPhase == app.DetailReady && !Closed(s)
}
func Usable(s app.State) bool {
	return partsReady(s) && (s.ResolvingPart != "" || s.Playback.State != playback.Idle)
}
func seekable(s app.State) bool {
	return partsReady(s) && !s.Video.IsLive() && !s.Resuming && s.Playback.Duration > 0 && (s.Playback.State == playback.Ready || s.Playback.State == playback.Paused || s.Playback.State == playback.Playing || s.AwaitingNextVideo)
}

func qualityReady(s app.State) bool {
	return partsReady(s) && s.PlaybackPart != "" && len(s.Qualities) > 0 &&
		s.SelectedPart == s.PlaybackPart && (s.ResolvingPart == "" || s.ResolvingPart == s.PlaybackPart) &&
		s.Playback.State != playback.Ended
}

func lineReady(s app.State) bool {
	return s.Video.IsLive() && partsReady(s) && s.PlaybackPart != "" && len(s.Lines) > 0 &&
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
