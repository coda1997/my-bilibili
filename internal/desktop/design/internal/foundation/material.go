package foundation

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

type Surface uint8

const (
	Content Surface = iota
	Sidebar
	Toolbar
	Floating
	MediaOverlay
	MediaPopover
	Toast
	Modal
)

var (
	ContentBackground = style.Background(style.Palette.Background)
	outline           = style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	floatingShadow    = style.Shadow(style.BoxShadow{Y: 5, Blur: 18, Color: style.RGBA(0, 0, 0, .15)})
)

// Show Borders is an app-wide system preference independent of Increase
// Contrast. The client updates it on the UI thread with the other settings.
var showBorders = gui.NewSignal(false)

func SetShowBorders(on bool) { showBorders.Set(on) }

func FieldBorder() style.Attr {
	if showBorders.Get() {
		return style.BorderColor(style.Palette.TextMuted)
	}
	return style.BorderColor(style.Palette.Border)
}

// A cover can fill the entire card width, above any inset shadow.
func CardBorder(el gui.Element) {
	c := gui.Current()
	visible := gui.NewMemo(func() bool { return showBorders.Get() || c.Preferences().HighContrast })
	gui.Watch(visible.Get, func(_, _ bool) { el.Repaint() })
	el.DrawOver(func(p *gui.Painter, r gui.Rect) {
		if visible.Peek() {
			p.Border(r, style.Palette.TextMuted, 1, ItemRadius)
		}
	})
}

func ControlBorder(onMedia bool) style.Attr {
	c := gui.Current()
	return style.Dynamic(func() style.Attr {
		if !showBorders.Get() && !c.Preferences().HighContrast {
			return style.Attr{}
		}
		ink := style.Palette.TextMuted
		if onMedia {
			ink = White.Alpha(.75)
		}
		// Draw inside the existing radius without changing the hit area.
		return style.Shadow(style.BoxShadow{Inset: true, Spread: 1, Color: ink})
	})
}

func opaque(c *gui.Context) bool {
	prefs := c.Preferences()
	return prefs.ReduceTransparency || prefs.HighContrast
}

func SidebarBackground(c *gui.Context) style.Attr {
	vibrancy := c.Vibrancy()
	return style.Dynamic(func() style.Attr {
		if vibrancy.Get() && !opaque(c) {
			return style.Background(Rail.Alpha(.40))
		}
		return style.Background(Rail)
	})
}

// MyGo's built-in menu accepts a style only. Use the same edge, shape and
// opaque fallback as a custom popover. Its host owns the actual backdrop.
func MenuPanel() style.Attr {
	return style.Of(style.Radius(PanelRadius), outline, floatingShadow, style.Background(style.Palette.Surface))
}

func Apply(el gui.Element, kind Surface) gui.Element {
	c := gui.Current()
	switch kind {
	case Content:
		return el.Style(ContentBackground)
	case Sidebar:
		return el.Style(SidebarBackground(c))
	case Toolbar:
		el.Style(style.Radius(GroupHeight/2), style.Background(style.Palette.Background),
			style.Shadow(style.BoxShadow{Y: 1, Blur: 4, Color: style.RGBA(0, 0, 0, .12)},
				style.BoxShadow{Inset: true, Spread: 1, Color: style.Palette.Text.Alpha(.08)}))
		if c.NativeGlassSupported() {
			el.NativeGlass(gui.NativeGlassSpec{})
			backing(el, GroupHeight/2, style.Dynamic(func() style.Attr {
				if opaque(c) {
					return style.Background(style.Palette.Surface)
				}
				return style.Background(style.Palette.Background.Alpha(.66))
			}))
		}
	case MediaOverlay, MediaPopover:
		// Native glass samples behind the window. Video needs in-frame glass.
		radius, alpha := float32(19), float32(.70)
		if kind == MediaPopover {
			radius, alpha = 17, .86
		}
		el.Material(glass.Glass{Style: glass.Clear}).Style(style.Radius(radius))
		backing(el, radius, style.Of(style.BorderWidth(1), style.BorderColor(White.Alpha(.25)), style.Dynamic(func() style.Attr {
			if opaque(c) {
				return style.Background(style.Hex("#16161a"))
			}
			return style.Background(Media.Alpha(alpha))
		})))
	case Floating, Toast, Modal:
		el.Style(MenuPanel())
		if kind == Toast {
			el.Style(style.Radius(14))
		}
		if kind != Modal {
			el.Material(glass.Glass{Tint: style.Palette.Surface.Alpha(.78)})
			// Apply an opaque layer when accessibility settings change on an open panel.
			radius := float32(PanelRadius)
			if kind == Toast {
				radius = 14
			}
			backing(el, radius, style.Dynamic(func() style.Attr {
				if opaque(c) {
					return style.Background(style.Palette.Surface)
				}
				return style.Background(style.Transparent)
			}))
		}
	}
	return el
}

func backing(el gui.Element, radius float32, appearance style.Attr) {
	el.Children(func() {
		gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(radius), appearance)
	})
}

// A titled toolbar has a hard edge only where content scrolls under it.
// Paint inside the viewport so the separator never moves rows or hit targets.
func ScrollEdge(el gui.Element, scroll *gui.ScrollState) {
	scrolled := gui.NewMemo(func() bool { return scroll.Y() > 0 })
	gui.Watch(scrolled.Get, func(_, _ bool) { el.Repaint() })
	el.DrawOver(func(p *gui.Painter, r gui.Rect) {
		if scrolled.Peek() {
			r.H = 1
			p.Fill(r, style.Palette.Border, 0)
		}
	})
}
