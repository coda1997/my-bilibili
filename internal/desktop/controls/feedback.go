package controls

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

var Fade = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), gui.Animate(&gui.Transition{Opacity: true, Animation: gui.Animation{Duration: 120 * time.Millisecond}, ExitDuration: 90 * time.Millisecond}))

var BrowseInteraction = style.Of(
	style.Hover(style.Background(style.Palette.SurfaceHover)),
	style.Pressed(style.Background(style.Palette.SurfacePressed)),
	gui.Animate(&gui.Transition{Colors: true, Animation: gui.Animation{Duration: 110 * time.Millisecond}}),
)

func LoadingLabel(message string) {
	gui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		gui.Spinner().Label(message).Style(style.Size(15))
		gui.Text(message).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
	})
}
