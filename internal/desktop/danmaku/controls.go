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
	gui.Column().Style(style.Width(240), style.Gap(8)).Children(func() {
		gui.Checkbox(controls.visible, label("Show danmaku", "显示弹幕")).Key("danmaku-visible").
			Style(style.Height(28)).Disabled(unavailable).OnChange(apply)
		gui.Text(func() string {
			return fmt.Sprintf(label("Opacity · %.0f%%", "不透明度 · %.0f%%"), controls.opacity.Get()*100)
		}).Style(style.FontSize(13))
		widgets.StepSlider(controls.opacity, 0, 1, .05).Key("danmaku-opacity").
			Style(style.Width(240), style.Height(28)).Label(label("Danmaku opacity", "弹幕不透明度")).Disabled(unavailable).OnChange(apply)
		gui.Text(func() string {
			return fmt.Sprintf(label("Text size · %.0f", "字号 · %.0f"), controls.fontSize.Get())
		}).Style(style.FontSize(13))
		widgets.StepSlider(controls.fontSize, 16, 40, 1).Key("danmaku-font-size").
			Style(style.Width(240), style.Height(28)).Label(label("Danmaku text size", "弹幕字号")).Disabled(unavailable).OnChange(apply)
		gui.Text(func() string {
			return fmt.Sprintf(label("Scroll speed · %.1f×", "滚动速度 · %.1f×"), controls.speed.Get())
		}).Style(style.FontSize(13))
		widgets.StepSlider(controls.speed, .5, 2, .1).Key("danmaku-speed").
			Style(style.Width(240), style.Height(28)).Label(label("Danmaku speed", "弹幕滚动速度")).Disabled(unavailable).OnChange(apply)
	})
}
