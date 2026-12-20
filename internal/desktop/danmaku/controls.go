package danmakuview

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/desktop/design/basic"
)

type controlBindings struct {
	visible, closed          *gui.Signal[bool]
	opacity, fontSize, speed *gui.Signal[float64]
}

func (controls *controlBindings) update(settings danmaku.Settings) {
	controls.visible.Set(settings.Visible)
	controls.opacity.Set(settings.Opacity)
	controls.fontSize.Set(settings.FontSize)
	controls.speed.Set(settings.Speed)
}

// Controls is the content of the parent's popover. It consumes widget input
// before the parent handles shortcuts, and owns no popup or player command.
func (v *View) Controls(disabled func() bool, changed func()) {
	v.RenderControls(false, false, disabled, changed)
}

// Short video panes have more room horizontally. Keep the labels and the
// player's error message beside their controls even with wider fallback fonts.
func ControlsWidth(compact bool) float32 {
	if compact {
		return 288
	}
	return 240
}

func (v *View) RenderControls(chinese, compact bool, disabled func() bool, changed func()) {
	width := ControlsWidth(compact)
	label := func(en, zh string) string {
		if chinese {
			return zh
		}
		return en
	}
	settings := v.Settings()
	controls := &controlBindings{
		visible: gui.NewSignal(settings.Visible), closed: gui.NewSignal(v.closed),
		opacity: gui.NewSignal(settings.Opacity), fontSize: gui.NewSignal(settings.FontSize), speed: gui.NewSignal(settings.Speed),
	}
	v.controls = controls
	gui.OnCleanup(func() {
		if v.controls == controls {
			v.controls = nil
		}
	})
	unavailable := func() bool { return controls.closed.Get() || disabled() }
	apply := func() {
		next := danmaku.Settings{
			Visible: controls.visible.Peek(), Opacity: controls.opacity.Peek(),
			FontSize: controls.fontSize.Peek(), Speed: controls.speed.Peek(),
		}
		if next != v.Settings() && v.Configure(next) == nil {
			changed()
		}
	}
	setting := func(title string, value func() string, input func() gui.Element) {
		slider := func(width float32) {
			input().Style(style.Width(width), style.Height(28)).Disabled(unavailable).OnChange(apply)
		}
		if compact {
			gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
				basic.Text(title, basic.Emphasis).Style(style.Width(72))
				slider(150)
				basic.Text(value, basic.Secondary).Style(style.SingleLine(true))
			})
			return
		}
		gui.Column().Style(style.Width(width), style.Gap(2)).Children(func() {
			gui.Row().Style(style.Width(width), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				basic.Text(title).Style(basic.Emphasis)
				basic.Text(value).Style(basic.Secondary)
			})
			slider(width)
		})
	}
	gap := float32(6)
	if compact {
		gap = 2
	}
	gui.Column().Style(style.Width(width), style.Gap(gap)).Children(func() {
		basic.Switch(controls.visible, label("Show danmaku", "显示弹幕")).Key("danmaku-visible").Style(style.Width(width)).Disabled(unavailable).OnChange(apply)
		if !compact {
			basic.Divider()
		}
		setting(label("Opacity", "不透明度"), func() string { return fmt.Sprintf("%.0f%%", controls.opacity.Get()*100) }, func() gui.Element {
			return basic.Slider(controls.opacity, 0, 1, .05).Key("danmaku-opacity").Label(label("Danmaku opacity", "弹幕不透明度"))
		})
		setting(label("Text size", "字号"), func() string { return fmt.Sprintf("%.0f", controls.fontSize.Get()) }, func() gui.Element {
			return basic.Slider(controls.fontSize, 16, 40, 1).Key("danmaku-font-size").Label(label("Danmaku text size", "弹幕字号"))
		})
		setting(label("Scroll speed", "滚动速度"), func() string { return fmt.Sprintf("%.1f×", controls.speed.Get()) }, func() gui.Element {
			return basic.Slider(controls.speed, .5, 2, .1).Key("danmaku-speed").Label(label("Danmaku speed", "弹幕滚动速度"))
		})
	})
}
