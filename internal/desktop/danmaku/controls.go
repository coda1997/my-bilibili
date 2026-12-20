package danmakuview

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/danmaku"
	widgets "my-bilibili/internal/desktop/controls"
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
	v.RenderControls(false, disabled, changed)
}

func (v *View) RenderControls(chinese bool, disabled func() bool, changed func()) {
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
	slider := widgets.StepSlider
	if chinese {
		slider = widgets.PlayerSlider
	}
	setting := func(title string, value func() string, input func() gui.Element) {
		gui.Column().Style(style.Width(240), style.Gap(2)).Children(func() {
			gui.Row().Style(style.Width(240), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				gui.Text(title).Style(style.FontSize(13), style.FontWeight(style.Medium))
				gui.Text(value).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			})
			input().Style(style.Width(240), style.Height(28)).Disabled(unavailable).OnChange(apply)
		})
	}
	gui.Column().Style(style.Width(240), style.Gap(6)).Children(func() {
		if chinese {
			gui.Switch(controls.visible, "显示弹幕").Key("danmaku-visible").Style(style.Width(240), style.Height(28),
				style.Reverse(true), style.Justify(style.SpaceBetween), style.FontWeight(style.Semibold)).Disabled(unavailable).OnChange(apply)
			gui.Divider()
		} else {
			gui.Checkbox(controls.visible, "Show danmaku").Key("danmaku-visible").Style(style.Height(28)).Disabled(unavailable).OnChange(apply)
		}
		setting(label("Opacity", "不透明度"), func() string { return fmt.Sprintf("%.0f%%", controls.opacity.Get()*100) }, func() gui.Element {
			return slider(controls.opacity, 0, 1, .05).Key("danmaku-opacity").Label(label("Danmaku opacity", "弹幕不透明度"))
		})
		setting(label("Text size", "字号"), func() string { return fmt.Sprintf("%.0f", controls.fontSize.Get()) }, func() gui.Element {
			return slider(controls.fontSize, 16, 40, 1).Key("danmaku-font-size").Label(label("Danmaku text size", "弹幕字号"))
		})
		setting(label("Scroll speed", "滚动速度"), func() string { return fmt.Sprintf("%.1f×", controls.speed.Get()) }, func() gui.Element {
			return slider(controls.speed, .5, 2, .1).Key("danmaku-speed").Label(label("Danmaku speed", "弹幕滚动速度"))
		})
	})
}
