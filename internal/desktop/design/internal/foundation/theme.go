// Package foundation owns the appearance of desktop controls. Only the design
// system can import it. Layout constraints belong to the surrounding page.
package foundation

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

const (
	ControlHeight = 32
	SmallHeight   = 28
	GroupHeight   = 34
	IconSize      = 18
	ControlGap    = 8
	ItemRadius    = 10
	PanelRadius   = 16
)

var (
	Selection         = style.LightDark(style.Hex("#e6e6e9"), style.Hex("#57575d"))
	SelectedInk       = style.LightDark(style.Hex("#b82254"), style.Hex("#ff9abe"))
	OverlayHover      = style.Hex("#ac2554")
	OverlayPressed    = style.Hex("#861b42")
	Rail              = style.LightDark(style.Hex("#efeff2"), style.Hex("#2b2b2e"))
	RailSelection     = style.LightDark(style.RGBA(0, 0, 0, .065), style.RGBA(255, 255, 255, .14))
	White             = style.RGB(255, 255, 255)
	Media             = style.RGB(10, 10, 14)
	MediaMuted        = style.RGB(187, 196, 210)
	MediaDanger       = style.RGB(255, 230, 238)
	MediaErrorSurface = style.RGB(44, 30, 38)
	Fade              = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), gui.Animate(&gui.Transition{Opacity: true, Animation: gui.Animation{Duration: 120 * time.Millisecond}, ExitDuration: 90 * time.Millisecond}))
	Highlight         = gui.Animate(&gui.Transition{Colors: true, Animation: gui.Animation{Duration: 110 * time.Millisecond}})
	Expand            = gui.Animate(&gui.Transition{Width: true, Animation: gui.Animation{Duration: 130 * time.Millisecond}})
	Interaction       = style.Of(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)), Highlight)
)

// The MyGo animation engine observes ReduceMotion, including in-flight changes.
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

func MediaTheme(c *gui.Context) func() *gui.Theme {
	theme := gui.DarkTheme()
	theme.TextMuted = style.Hex("#d1d1d6")
	return func() *gui.Theme { return theme.WithPreferences(c.Preferences()).WithAccent(c.Theme().Accent) }
}

var (
	LargeTitle   = style.Of(style.FontSize(23), style.FontWeight(style.Bold))
	Title        = style.Of(style.FontSize(17), style.FontWeight(style.Semibold))
	PageTitle    = style.Of(Title, style.FontWeight(style.Bold))
	Section      = style.Of(style.FontSize(15), style.FontWeight(style.Semibold))
	Headline     = style.Of(style.FontSize(14), style.FontWeight(style.Semibold))
	Body         = style.FontSize(13)
	Emphasis     = style.Of(Body, style.FontWeight(style.Medium))
	Secondary    = style.Of(Body, style.TextColor(style.Palette.TextMuted))
	Caption      = style.Of(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	Footnote     = style.FontSize(11)
	Status       = style.FontSize(15)
	Reading      = style.FontSize(14)
	SidebarLabel = style.FontSize(13.5)
	Paragraph    = style.Of(Reading, style.FixedLineHeight(21))
)
