package player

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/desktop/design/basic"
)

func (v *View) modeMenu(closing func() bool) {
	current := v.mount.current
	menu := v.menuButton("mode-menu", func() string {
		if current.Get().Modes.Loop {
			return "循环"
		}
		return "连播"
	}).Label("播放模式").Tooltip("连播与循环设置").Disabled(closing)
	v.popup(menu, v.modeOpen, "mode-popup", func() {
		loop, part, video := gui.NewSignal(false), gui.NewSignal(false), gui.NewSignal(false)
		gui.Watch(func() app.PlaybackModes { return current.Get().Modes }, func(modes, _ app.PlaybackModes) {
			loop.Set(modes.Loop)
			part.Set(modes.NextPart)
			video.Set(modes.NextVideo)
		})
		apply := func() {
			v.action(func() error {
				return v.Player.SetModes(app.PlaybackModes{Loop: loop.Peek(), NextPart: part.Peek(), NextVideo: video.Peek()})
			})
		}
		gui.Column().Style(style.Gap(4)).Children(func() {
			basic.Switch(loop, "单集循环（优先）").Key("loop-part").Style(style.Width(220)).OnChange(apply)
			basic.Switch(part, "自动播放下一集").Key("auto-part").Style(style.Width(220)).OnChange(apply)
			basic.Switch(video, "末集后播放推荐视频").Key("auto-video").Style(style.Width(220)).OnChange(apply)
		})
	})
}
