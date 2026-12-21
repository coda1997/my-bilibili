package basic

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

var menuItem = style.Of(f.Highlight, style.Height(30), style.Radius(f.ItemRadius))

func ContextMenu(anchor gui.Element, build func(*gui.Menu)) {
	anchor.ContextMenu(func(menu *gui.Menu) {
		menu.Style(f.MenuPanel()).ItemStyle(menuItem)
		build(menu)
	})
}

func Menu(anchor gui.Element, open *gui.Signal[bool], build func(*gui.Menu)) {
	anchor.PopoverMenuButton(build, gui.PopoverMenuButtonOptions{Open: open, Panel: f.MenuPanel(), Item: menuItem})
}

func Dialog[T comparable](target *gui.Signal[T], content func(T, gui.Element)) {
	gui.DialogFor(target, func(item T, panel gui.Element) {
		Surface(panel, Modal).Style(style.Padding(18), style.Gap(12))
		content(item, panel)
	})
}

type PopupOptions struct {
	Key       string
	Media     bool
	Menu      bool
	Placement gui.Placement
}

func Popover(anchor gui.Element, open *gui.Signal[bool], options PopupOptions, content func()) {
	gui.Popover(anchor, open, func(panel gui.Element) {
		// An accessibility press can leave the previous editor handling keys.
		// Start at the trigger before the panel focuses its selected item.
		if gui.Current().FocusTakesText() {
			anchor.Focus(gui.FocusOptions{PreventScroll: true})
		}
		if options.Key != "" {
			panel.Key(options.Key)
		}
		if options.Menu {
			panel.FocusGroup(gui.Vertical)
		}
		if !options.Media {
			Surface(panel, Floating).Style(style.Padding(10))
			content()
			return
		}
		panel.Style(style.BorderWidth(0), style.Padding(6))
		if !options.Menu {
			panel.Style(style.Padding(10, 16))
		}
		Surface(panel, MediaPopover)
		gui.Themed(f.MediaTheme(gui.Current())).Style(ClearBackground, style.Overflow(style.Scroll)).Children(content)
	}, options.Placement)
}

// Menu rows reserve a checkmark column even when unselected. Keyboard
// focus and requested selection can be different from the checked value.
func MenuRow(width float32, checked func() bool) gui.Element {
	return menuRow(width, checked, f.Selection, style.Palette.SurfaceHover, style.Palette.SurfacePressed)
}

func MediaMenuRow(width float32, checked func() bool) gui.Element {
	return menuRow(width, checked, f.White.Alpha(.15), f.White.Alpha(.20), f.White.Alpha(.28))
}

func menuRow(width float32, selected func() bool, fill, hover, pressed style.Color) gui.Element {
	button := gui.ButtonBase().Style(f.Highlight, style.Width(width), style.Height(f.ControlHeight), style.Radius(f.ItemRadius), style.PaddingX(10), style.Gap(6),
		style.Align(style.Center), style.Justify(style.Start), style.Dynamic(func() style.Attr {
			if selected() {
				return style.Background(fill)
			}
			return ClearBackground
		}), style.Hover(style.Background(hover)), style.Pressed(style.Background(pressed)))
	button.Children(func() {
		gui.Text(func() string {
			if selected() {
				return "✓"
			}
			return ""
		}).Style(style.Width(15), style.FontWeight(style.Bold))
	})
	return button
}
