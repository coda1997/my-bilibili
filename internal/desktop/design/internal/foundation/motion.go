package foundation

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// MyGo retargets from the displayed value. The destination sets the timing,
// so releasing over a button blends back into its hover highlight.
var (
	Press = gui.Animate(&gui.Transition{
		Colors: true, Animation: gui.Animation{Duration: 80 * time.Millisecond, Ease: gui.EaseOut},
	})
	Highlight = style.Of(gui.Animate(&gui.Transition{
		Colors: true, Animation: gui.Animation{Duration: 110 * time.Millisecond, Ease: gui.EaseOut},
	}), style.Pressed(Press))
	Interaction = style.Of(Highlight,
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))

	Fade = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)),
		gui.Animate(&gui.Transition{
			Opacity: true, Pose: true,
			Animation:    gui.Animation{Duration: 120 * time.Millisecond, Ease: gui.EaseOut},
			ExitDuration: 100 * time.Millisecond, ExitEase: gui.EaseInOut,
		}))
)

// Re-resolve the style on a preference change so MyGo also stops a lift
// already in flight. Departures always fade in place.
func ToastMotion(c *gui.Context) style.Attr {
	return style.Dynamic(func() style.Attr {
		if c.Preferences().ReduceMotion {
			return Fade
		}
		return style.Of(Fade, style.Enter(style.Y(4)))
	})
}
