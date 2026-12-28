package basic

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

const (
	ControlGap   = f.ControlGap
	Content      = f.Content
	Sidebar      = f.Sidebar
	Toolbar      = f.Toolbar
	Floating     = f.Floating
	MediaOverlay = f.MediaOverlay
	MediaPopover = f.MediaPopover
	Toast        = f.Toast
	Modal        = f.Modal
)

var (
	Fade                 = f.Fade
	ContentBackground    = f.ContentBackground
	ClearBackground      = style.Background(style.Transparent)
	SubtleBackground     = style.Background(style.Palette.Surface)
	MediaBackground      = style.Background(f.Media.Alpha(.92))
	MediaErrorBackground = style.Background(f.MediaErrorSurface)
	VideoBackground      = style.Background(style.RGB(0, 0, 0))
	CodeBackground       = style.Background(f.White)
	RoundedClip          = style.Of(style.Radius(f.ItemRadius), style.Overflow(style.Clip))
	VideoClip            = style.Of(style.Radius(13), style.Overflow(style.Clip))
	GroupPanel           = style.Of(style.Radius(13), SubtleBackground)
)

func SetShowBorders(on bool) { f.SetShowBorders(on) }

func FollowAppearance(c *gui.Context, brand func() bool) { f.FollowAppearance(c, brand) }

func Surface(el gui.Element, kind f.Surface) gui.Element { return f.Apply(el, kind) }

// MediaControls keeps one visual identity through a quick hide and reveal.
// A keyed row leaves hit testing and focus immediately, but MyGo can reverse
// its exit until the last frame. The enclosing player owns its lifetime.
func MediaControls(visible *gui.Signal[bool], build func(bar gui.Element)) {
	gui.For(func() []bool {
		if visible.Get() {
			return []bool{true}
		}
		return nil
	}, func(shown bool) bool { return shown }, func(bool) {
		build(gui.Column().Style(Fade, style.Position(style.Absolute)))
	})
}

func SidebarBackground(c *gui.Context) style.Attr { return f.SidebarBackground(c) }

func ScrollEdge(el gui.Element, scroll *gui.ScrollState) { f.ScrollEdge(el, scroll) }

func Row() gui.Element { return gui.Row().Style(style.Align(style.Center), style.Gap(ControlGap)) }

func Column() gui.Element { return gui.Column().Style(style.Gap(ControlGap)) }

func Spacer() gui.Element { return gui.Box().Style(style.Grow(1)) }

func WindowToolbar(label string) gui.Element {
	return gui.Row().Role(gui.RoleToolbar).Orientation(gui.Horizontal).Label(label)
}

func SidebarTabs(label string) gui.Element {
	return gui.Column().Role(gui.RoleTabList).Orientation(gui.Vertical).FocusGroup(gui.Vertical).Label(label)
}

func segments() gui.Element {
	return gui.Row().Orientation(gui.Horizontal).FocusGroup(gui.Horizontal).Style(style.Height(f.GroupHeight), style.Padding(3), style.Align(style.Center), style.Shrink(0))
}

func ToolbarGroup() gui.Element { return Surface(segments(), Toolbar) }

func ContentTabs(label string) gui.Element {
	return segments().Role(gui.RoleTabList).Label(label).Style(style.Radius(f.GroupHeight/2), SubtleBackground)
}
