// Package ui is the small M1 experiment view, not the application shell.
package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

type Source struct {
	Key, Label string
	Input      playback.Input
}

const ProvisionalWarning = "TEMPORARY MYGO PLAYER / slow loading may freeze the UI; headers and separate audio unsupported"

type sliderState struct {
	value      *gui.Signal[float64]
	generation uint64
	pressed    bool
}

func (s *sliderState) sample(generation uint64, value float64) {
	// Retain the interaction value only during a pointer gesture. Replacing it
	// with a lagging native sample would resend the same seek on every frame.
	if generation != s.generation {
		s.pressed = false
		s.generation = generation
	}
	if !s.pressed {
		s.value.Set(value)
	}
}

func (s *sliderState) bindKeys(slider gui.Element, maximum, step float64) {
	slider.OnKey(func(event gui.KeyEvent) bool {
		if event.Mods != 0 || step > 0 && event.Key != gui.KeyPageUp && event.Key != gui.KeyPageDown {
			return false
		}
		var delta float64
		switch event.Key {
		case gui.KeyPageUp:
			delta = max(step, maximum/10)
		case gui.KeyPageDown:
			delta = -max(step, maximum/10)
		case gui.KeyRight, gui.KeyUp:
			delta = maximum / 100
		case gui.KeyLeft, gui.KeyDown:
			delta = -maximum / 100
		default:
			return false
		}
		before := s.value.Peek()
		next := max(0, min(maximum, before+delta))
		if step > 0 {
			next = min(math.Round(next/step), math.Floor(maximum/step)) * step
		}
		if next != before {
			s.value.Set(next)
			slider.SetChanged()
		}
		return true
	})
}

type presentation struct {
	playback.Snapshot
	Owned        bool               `json:"owned"`
	ControlError playback.ErrorCode `json:"control_error"`
	canRetry     bool
}

func (state presentation) usable() bool {
	return state.Owned && (state.State == playback.Ready || state.State == playback.Paused || state.State == playback.Playing || state.State == playback.Ended)
}

func (state presentation) position() float64 {
	return max(0, min(state.Position.Seconds(), state.Duration.Seconds()))
}

type View struct {
	Controller *playback.Controller
	Sources    []Source
	Surface    func(*gui.Context, playback.Engine)
	Quit       func()
	Text       string
	Warning    string
	lastError  playback.ErrorCode
	cancel     context.CancelFunc
	lastInput  *playback.Input
	current    *gui.Signal[presentation]
	seekUI     sliderState
	volumeUI   sliderState
}

func (v *View) open(in playback.Input) {
	defer v.refresh()
	if err := in.Validate(); err != nil {
		v.lastError = playback.Invalid
		return
	}
	saved := in
	saved.Headers = maps.Clone(in.Headers)
	v.lastInput = &saved
	if v.cancel != nil {
		v.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.lastError = ""
	if err := v.Controller.Open(ctx, in); err != nil {
		v.lastError = err.(playback.ErrorCode)
	}
}

func (v *View) retry() {
	if v.lastInput != nil && v.Controller.Snapshot().State != playback.Loading {
		v.open(*v.lastInput)
	}
}

func (v *View) command(cmd playback.Command) {
	v.lastError = ""
	if err := v.Controller.Command(cmd); err != nil {
		v.lastError = err.(playback.ErrorCode)
	}
	v.refresh()
}

func (v *View) snapshot() presentation {
	state := v.Controller.Snapshot()
	return presentation{Snapshot: state, Owned: v.Controller.Active(), ControlError: v.lastError, canRetry: v.lastInput != nil && state.State != playback.Loading}
}

func (v *View) refresh() {
	if v.current == nil {
		return
	}
	v.Controller.Tick()
	state := v.snapshot()
	if state.Duration != v.current.Peek().Duration {
		v.seekUI.pressed = false
	}
	v.seekUI.sample(state.Generation, state.position())
	v.volumeUI.sample(state.Generation, state.Volume)
	v.current.Set(state)
}

func (v *View) transport() {
	current := v.current
	disabled := func() bool { return !current.Get().usable() }
	gui.Text(func() string {
		state := current.Get()
		return fmt.Sprintf("Position %.2fs / %.2fs (sampled) / %s", state.Position.Seconds(), state.Duration.Seconds(), state.State)
	}).Style(style.Font("Menlo"), style.FontSize(12))
	gui.DynamicOn(func() time.Duration { return current.Get().Duration }, func(duration time.Duration) {
		maximum := duration.Seconds()
		if maximum <= 0 {
			maximum = 1
		}
		seek := gui.StepSlider(v.seekUI.value, 0, maximum, .25).Key("seek-slider").Label("Seek position (seconds)").Style(style.Width(640)).
			Disabled(func() bool { return disabled() || duration <= 0 })
		v.seekUI.bindKeys(seek, maximum, .25)
		seek.OnPress(func(down bool) {
			v.seekUI.pressed = down
			if !down {
				state := current.Peek()
				v.seekUI.sample(state.Generation, state.position())
			}
		}).OnChange(func() {
			position := v.seekUI.value.Peek()
			if !current.Peek().usable() || duration <= 0 || math.IsNaN(position) || math.IsInf(position, 0) {
				return
			}
			target := duration
			if position < maximum {
				target = time.Duration(max(0, position) * float64(time.Second))
			}
			v.command(playback.Command{Kind: playback.Seek, Position: target})
		})
	})
	gui.Row().Style(style.Gap(12)).Children(func() {
		gui.Text(func() string {
			state := current.Get()
			return fmt.Sprintf("Volume %.0f%% / Speed %.1fx", state.Volume*100, state.Rate)
		}).Style(style.Font("Menlo"), style.FontSize(12))
		volume := gui.Slider(v.volumeUI.value, 0, 1).Key("volume-slider").Label("Playback volume").Step(.01).Style(style.Width(300)).Disabled(disabled)
		v.volumeUI.bindKeys(volume, 1, 0)
		volume.OnPress(func(down bool) {
			v.volumeUI.pressed = down
			if !down {
				state := current.Peek()
				v.volumeUI.sample(state.Generation, state.Volume)
			}
		}).OnChange(func() {
			if current.Peek().usable() {
				v.command(playback.Command{Kind: playback.Volume, Value: v.volumeUI.value.Peek()})
			}
		})
	})
	gui.Row().Style(style.Gap(7)).Children(func() {
		for _, preset := range []struct {
			key, label string
			rate       float64
		}{{"speed-half", "0.5x", .5}, {"speed-normal", "1x", 1}, {"speed-double", "2x", 2}} {
			gui.Button(preset.label).Key(preset.key).Disabled(disabled).OnClick(func() {
				v.command(playback.Command{Kind: playback.Rate, Value: preset.rate})
			})
		}
		gui.Button("Retry last input").Key("retry").Disabled(func() bool { return !current.Get().canRetry }).OnClick(v.retry)
	})
}

func (v *View) Close() {
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	_ = v.Controller.Close()
	v.refresh()
}

func (v *View) Render() {
	ctx := gui.Current()
	v.Controller.Tick()
	initial := v.snapshot()
	current := gui.NewSignalFunc(initial, nil)
	v.current = current
	v.seekUI = sliderState{generation: initial.Generation, value: gui.NewSignal(initial.position())}
	v.volumeUI = sliderState{generation: initial.Generation, value: gui.NewSignal(initial.Volume)}
	gui.OnCleanup(func() {
		if v.current == current {
			v.current = nil
		}
	})
	gui.Watch(func() bool { return current.Get().Owned }, func(owned, _ bool) {
		if !owned {
			return
		}
		var poll, cancel func()
		poll = func() {
			v.refresh()
			if v.Controller.Active() {
				cancel = ctx.After(playback.PollInterval, poll)
			}
		}
		cancel = ctx.After(playback.PollInterval, poll)
		gui.OnCleanup(func() { cancel() })
	})
	ink := style.RGB(35, 44, 49)
	gui.ScrollView().Key("lab-scroll").Style(style.Width(style.Fill), style.Grow(1), style.Padding(22), style.Gap(10), style.Background(style.RGB(245, 241, 231))).Children(func() {
		gui.Text("M1 / NATIVE PLAYBACK LAB").Style(style.Font("Menlo"), style.FontSize(13), style.TextColor(ink))
		gui.Text("A small window. Real evidence.").Style(style.Font("Georgia"), style.FontSize(27), style.TextColor(ink))
		warning := v.Warning
		if warning == "" {
			warning = ProvisionalWarning
		}
		gui.Text(warning).Style(style.FontSize(12), style.TextColor(style.RGB(125, 57, 24)), style.Width(640))
		text := gui.NewSignal(v.Text)
		gui.TextInput(text).Key("chinese").Label("Chinese input (injected, not IME)").Style(style.Width(600)).OnChange(func() { v.Text = text.Peek() })
		gui.Box().Style(style.Size(640, 360), style.Background(style.RGB(24, 30, 34))).Children(func() {
			if v.Surface != nil {
				gui.DynamicOn(func() uint64 {
					state := current.Get()
					if !state.Owned {
						return 0
					}
					return state.Generation
				}, func(generation uint64) {
					if generation != 0 {
						v.Surface(ctx, v.Controller.Engine())
					}
				})
			}
		})
		for start := 0; start < len(v.Sources); start += 4 {
			gui.Row().Style(style.Gap(7)).Children(func() {
				for _, source := range v.Sources[start:min(start+4, len(v.Sources))] {
					gui.Button(source.Label).Key(source.Key).OnClick(func() { v.open(source.Input) })
				}
			})
		}
		gui.DynamicOn(func() uint64 { return current.Get().Generation }, func(uint64) { v.transport() })
		gui.Row().Style(style.Gap(7)).Children(func() {
			for _, button := range []struct {
				key, label string
				cmd        playback.Command
			}{
				{"play", "Play", playback.Command{Kind: playback.Play}},
				{"pause", "Pause", playback.Command{Kind: playback.Pause}},
				{"seek", "Seek 3s", playback.Command{Kind: playback.Seek, Position: 3 * time.Second}},
				{"volume", "Volume 25%", playback.Command{Kind: playback.Volume, Value: .25}},
				{"rate", "Rate 1.5x", playback.Command{Kind: playback.Rate, Value: 1.5}},
			} {
				gui.Button(button.label).Key(button.key).OnClick(func() { v.command(button.cmd) })
			}
		})
		gui.Row().Style(style.Gap(7)).Children(func() {
			gui.Button("Cancel").Key("cancel").OnClick(func() {
				if v.cancel != nil {
					v.cancel()
				}
				v.refresh()
			})
			gui.Button("Close media").Key("close").OnClick(v.Close)
			gui.Button("Quit lab").Key("quit").OnClick(func() {
				v.Close()
				if v.Quit != nil {
					v.Quit()
				}
			})
		})
		hidden := ctx.WindowHidden()
		// This observable text is native sampled state, not a Play-command echo.
		gui.Text(func() string {
			status, _ := json.Marshal(struct {
				presentation
				WindowHidden bool `json:"window_hidden"`
			}{current.Get(), hidden.Get()})
			return "snapshot " + string(status)
		}).Style(style.Font("Menlo"), style.FontSize(10), style.TextColor(ink))
		gui.Text("Synthetic fixtures only / Windows and real service access not tested").Style(style.FontSize(12), style.TextColor(ink))
	})
}

func (v *View) Diagnostic(name string, read func() any) {
	current := v.current
	gui.Text(func() string {
		current.Get()
		data, _ := json.Marshal(read())
		return name + " " + string(data)
	})
}
