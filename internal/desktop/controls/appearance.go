package controls

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// Keep the same type hierarchy on pages mounted inside the client shell.
var (
	PageTitle  = style.Of(style.FontSize(17), style.FontWeight(style.Bold), style.TextColor(style.Palette.Text))
	VideoTitle = style.Of(style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text), style.MaxLines(2))
	Caption    = style.Of(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	Selection  = style.LightDark(style.Hex("#e6e6e9"), style.Hex("#57575d"))
	Panel      = style.Of(style.Radius(16), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
)

func FollowAppearance(c *gui.Context, useBrand func() bool) {
	light := gui.LightTheme().WithAccent(style.Hex("#c62560"))
	dark := gui.DarkTheme().WithAccent(style.Hex("#ff81a9"))
	light.TextMuted, dark.TextMuted = style.Hex("#66676f"), style.Hex("#b1b2ba")
	dark.Background = style.Hex("#1c1c1e")
	gui.Effect(func() {
		prefs := c.Preferences()
		if useBrand != nil && useBrand() {
			prefs.Accent = style.Color{}
		}
		c.SetThemes(light.WithPreferences(prefs), dark.WithPreferences(prefs))
	})
}

// System glass sits behind the window surface. Only use it on chrome, never
// over the video surface where it would punch through the picture.
func ToolbarGroup() gui.Element {
	c := gui.Current()
	group := gui.Row().Style(style.Height(34), style.Padding(3), style.Radius(17), style.Align(style.Center), style.Shrink(0),
		style.Background(style.Palette.Surface), style.Shadow(style.BoxShadow{Y: 1, Blur: 4, Color: style.RGBA(0, 0, 0, .10)}))
	if c.NativeGlassSupported() {
		group.NativeGlass(gui.NativeGlassSpec{})
		group.Children(func() {
			gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(17), style.Dynamic(func() style.Attr {
				if c.Preferences().ReduceTransparency || c.Preferences().HighContrast {
					return style.Background(style.Palette.Surface)
				}
				return style.Background(style.Palette.Background.Alpha(.88))
			}))
		})
	}
	return group
}

func Segment(selected func() bool) style.Attr {
	return style.Of(style.Height(28), style.Radius(14), style.Align(style.Center), style.Justify(style.Center),
		gui.Animate(&gui.Transition{Colors: true, Animation: gui.Animation{Duration: 110 * time.Millisecond}}),
		style.Dynamic(func() style.Attr {
			if selected() {
				return style.Of(style.Background(Selection), style.FontWeight(style.Semibold))
			}
			return style.Of(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
		}))
}
