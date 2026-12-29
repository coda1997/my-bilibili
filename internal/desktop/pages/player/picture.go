package player

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/playback"
)

func CanFloat(s app.State) bool {
	if !partsReady(s) || s.PlaybackPart == "" || s.ResolvingPart != "" || s.Resuming || s.ResumeError != catalog.None {
		return false
	}
	switch s.Playback.State {
	case playback.Ready, playback.Playing, playback.Paused:
		return true
	}
	return false
}

// The second window gets its own mount, signals and captured input. Only the
// existing playback session, video surface source and timed overlay move.
func (v *View) FloatingView(restore, closePicture func()) *View {
	return &View{
		Player: v.Player, Surface: v.Surface, Danmaku: v.Danmaku, RealContent: true,
		Fullscreen: func() bool { return false }, PictureInPicture: restore, ClosePicture: closePicture,
	}
}

func (v *View) RenderFloating() {
	window := gui.Current()
	window.Root().Style(basic.VideoBackground)
	gui.DynamicOn(window.Size().Get, func(size gui.Size) {
		v.RenderSized(window, size.Width, size.Height)
	})
}

func (v *View) pictureControls(width float32) {
	mount := v.mount
	current := mount.current
	disabled := func() bool { return !Usable(current.Get().State) }
	gui.Show(func() bool {
		s := current.Get()
		return s.Playback.State == playback.Failed || s.actionError != playback.NoError ||
			s.contentError != catalog.None || s.SelectionError != catalog.None || s.ResumeError != catalog.None ||
			s.Reconnecting || s.ReconnectExhausted
	}, func() {
		basic.Text(func() string {
			s := current.Get()
			if s.Reconnecting {
				return "直播连接中断，正在重连…"
			}
			if s.ReconnectExhausted {
				return "直播连接已断开，请回到主窗口处理"
			}
			return "播放未完成，请回到主窗口处理"
		}).Style(style.Position(style.Absolute), style.Top(6), style.Left(10), basic.MediaError, basic.MediaErrorBackground)
	})
	basic.MediaControls(mount.visible, func(bar gui.Element) {
		mount.controls = bar
		// A mouse press alone should not pin the controls after hover ends.
		bar.KeepFocus().Style(style.Left(6), style.Bottom(6), style.Width(width-12), style.Padding(2, 8, 6, 8), basic.MediaBackground)
		basic.Surface(bar, basic.MediaOverlay)
		bar.Children(func() {
			gui.DynamicOn(func() uint64 { return current.Get().Playback.Generation }, func(uint64) {
				gui.DynamicOn(func() bool { return current.Get().Video.IsLive() }, func(live bool) {
					if !live {
						v.seekControl(width - 28)
					}
					gui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(2)).Children(func() {
						v.playButton(disabled)
						if live {
							basic.Text("直播").Style(basic.MediaCaption)
						}
						v.volumeControl(min(80, max(48, width-240)), disabled)
						basic.Spacer()
						if !live && v.Danmaku != nil {
							visible := func() bool { return current.Get().danmakuVisible }
							v.transportIcon("danmaku-toggle", func() string { return "切换弹幕" }, func() *gui.SVG {
								if visible() {
									return basic.CommentIcon
								}
								return basic.DanmakuOffIcon
							}).AccessSelected(visible).Tooltip("切换弹幕（D）").OnClick(v.ToggleDanmaku)
						}
						v.transportIcon("picture-restore", func() string { return "回到主窗口" }, func() *gui.SVG { return basic.RestoreIcon }).
							Tooltip("回到主窗口（P）").OnClick(v.PictureInPicture)
						v.transportIcon("picture-close", func() string { return "关闭画中画" }, func() *gui.SVG { return basic.DismissToastIcon }).
							Tooltip("关闭画中画并停止播放").OnClick(v.ClosePicture)
					})
				})
			})
		})
	})
}
