package basic

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

type ButtonRole uint8

const (
	SecondaryAction ButtonRole = iota
	Primary
	Destructive
)

// Busy buttons retain focus so a dialog can return to its trigger while a
// request finishes. The action owner must also guard against repeated input.
func Busy(button gui.Element, busy *gui.Signal[bool]) gui.Element {
	return button.AccessDisabled(busy).Style(style.Dynamic(func() style.Attr {
		if busy.Get() {
			return style.Opacity(.5)
		}
		return style.Opacity(1)
	}))
}

func Button[V gui.StringValue](label V, role ButtonRole) gui.Element {
	var button gui.Element
	switch role {
	case Primary:
		button = gui.PrimaryButton(label)
	case Destructive:
		button = gui.Button(label).Style(Danger)
	default:
		button = gui.Button(label)
	}
	return button.Style(style.Height(f.ControlHeight), style.Radius(f.PanelRadius), style.BorderWidth(0), f.Emphasis, f.Highlight, f.ControlBorder(false))
}

// Action is the focusable, keyboard-activatable base for composite buttons.
// A variant determines the whole hit area and interaction feedback.
type ActionKind uint8

const (
	Inline ActionKind = iota
	Card
	Pill
	Chip
	toolbarAction
	MediaAction
	MediaIcon
	MediaRetry
	OverlayAction
	Destination
	SidebarAction
	AccountAction
)

var mediaPressed = style.Background(f.White.Alpha(.25))

// MediaPress mirrors a press on the video surface on its transport button.
func MediaPress(pressed *gui.Signal[bool]) style.Attr {
	return style.Dynamic(func() style.Attr {
		if pressed.Get() {
			return style.Of(mediaPressed, f.Press)
		}
		return style.Of()
	})
}

func Action(kind ActionKind) gui.Element {
	el := gui.ButtonBase().Style(style.Align(style.Center), style.Justify(style.Center))
	switch kind {
	case MediaAction, MediaIcon, MediaRetry:
		el.Style(style.Height(f.ControlHeight), style.Radius(14), f.Highlight, style.Hover(style.Background(f.White.Alpha(.16))), style.Pressed(mediaPressed))
		switch kind {
		case MediaIcon:
			el.Style(style.Width(f.ControlHeight))
		case MediaRetry:
			el.Style(style.Size(68, f.SmallHeight), style.Gap(5), style.Background(f.White.Alpha(.15)), style.Hover(style.Background(f.White.Alpha(.22))), style.Pressed(style.Background(f.White.Alpha(.30))))
		default:
			el.Style(style.PaddingX(4), style.MinWidth(28))
		}
	case OverlayAction:
		el.Style(style.Size(30), style.Radius(15), f.Highlight, style.Background(f.Media.Alpha(.72)), style.Hover(style.Background(f.OverlayHover)), style.Pressed(style.Background(f.OverlayPressed)))
	case Card:
		el.Style(style.Justify(style.Start), style.Radius(f.ItemRadius), f.Interaction)
		f.CardBorder(el)
		return el
	case Destination:
		el.Style(style.Justify(style.Start), style.Radius(f.ItemRadius), style.PaddingX(10), SubtleBackground, f.Interaction)
	case Pill:
		el.Style(style.Height(f.ControlHeight), style.Radius(f.PanelRadius), style.PaddingX(12), style.Gap(f.ControlGap), SubtleBackground, f.Interaction)
	case Chip:
		el.Style(style.Height(30), style.PaddingX(10), style.Radius(15), f.Interaction)
	case toolbarAction:
		el.Style(style.Size(f.GroupHeight), style.Radius(f.GroupHeight/2), f.Interaction)
	case SidebarAction:
		el.Style(style.Height(f.ControlHeight), style.Radius(f.ItemRadius), style.PaddingX(12), style.Justify(style.Start), style.Gap(10), f.Interaction)
	case AccountAction:
		el.Style(style.Height(36), style.PaddingX(5), style.Gap(9), style.Radius(12), f.Interaction)
	default:
		el.Style(style.Cursor(style.CursorPointer), style.Radius(6), f.Interaction)
	}
	media := kind == MediaAction || kind == MediaIcon || kind == MediaRetry || kind == OverlayAction
	return el.Style(f.ControlBorder(media))
}

func ToolbarActionButton(key, label string) gui.Element {
	var button gui.Element
	Surface(gui.Box(), Toolbar).Children(func() {
		button = Action(toolbarAction).Key(key).Label(label).Tooltip(label)
	})
	return button
}

func ToolbarButton(key, label string, icon *gui.SVG) gui.Element {
	button := ToolbarActionButton(key, label)
	button.Children(func() { Icon(icon, f.IconSize, PrimaryInk) })
	return button
}

func IconButton(key, label string, icon *gui.SVG) gui.Element {
	b := Action(Inline).Key(key).Label(label).Tooltip(label).Style(style.Size(f.ControlHeight), style.Radius(f.PanelRadius))
	b.Children(func() { Icon(icon, f.IconSize, PrimaryInk) })
	return b
}

func ReactionButton(icon *gui.SVG, count func() string, selected func() bool) gui.Element {
	button := Action(Pill).Style(style.PaddingX(8), style.Gap(5), style.Shrink(0))
	ink := PrimaryInk
	if selected != nil {
		button.AccessSelected(selected).Style(Selectable(selected))
		ink = style.Dynamic(func() style.Attr {
			if selected() {
				return SelectedInk
			}
			return PrimaryInk
		})
	}
	button.Children(func() {
		Icon(icon, f.IconSize, ink)
		if count != nil {
			gui.Show(func() bool { return count() != "" }, func() {
				Text(count, Emphasis, ink, style.SingleLine(true))
			})
		}
	})
	return button
}

func MediaIconButton(key string, label func() string, icon func() *gui.SVG) gui.Element {
	button := Action(MediaIcon).Key(key).Label(label)
	button.Children(func() { Icon(icon, f.IconSize, OnMedia) })
	return button
}

func MediaButton(key string, label func() string) gui.Element {
	button := Action(MediaAction).Key(key).Label(label)
	button.Children(func() { Text(label, Emphasis, OnMedia) })
	return button
}

func Segment(selected func() bool) gui.Element {
	return gui.ButtonBase().Checked(selected).AccessSelected(selected).Style(style.Height(f.SmallHeight), style.Radius(f.SmallHeight/2), style.Align(style.Center), style.Justify(style.Center), f.Highlight, f.ControlBorder(false),
		style.Dynamic(func() style.Attr {
			if selected() {
				return style.Of(style.Background(f.Selection), style.FontWeight(style.Semibold), style.Pressed(style.Background(style.Palette.SurfacePressed)))
			}
			return f.Interaction
		}))
}

func SidebarButton(active bool) gui.Element {
	b := Action(SidebarAction).Role(gui.RoleTab).Checked(active).AccessSelected(active)
	if active {
		b.Style(style.Background(f.RailSelection), style.FontWeight(style.Semibold))
	}
	return b
}

func Selectable(selected func() bool) style.Attr {
	return style.Dynamic(func() style.Attr {
		if selected() {
			return style.Of(style.Background(f.Selection), PrimaryInk, style.FontWeight(style.Semibold))
		}
		return PrimaryInk
	})
}

func LabeledIconButton(label string, icon *gui.SVG, overlay bool, selected func() bool) gui.Element {
	symbol := func() *gui.SVG {
		if selected() {
			return SavedIcon
		}
		return icon
	}
	if overlay {
		button := Action(OverlayAction).Label(label).AccessSelected(selected)
		button.Children(func() {
			Icon(icon, 17, OnMedia)
			gui.Show(selected, func() {
				Icon(SavedIcon, 13, OnMedia).Style(style.Position(style.Absolute), style.Right(0), style.Bottom(0), style.Background(f.Media), style.Radius(7))
			})
		})
		return button
	}
	button := Action(Pill).Label(label).AccessSelected(selected).Style(style.Height(30), style.PaddingX(10), style.Gap(5), Selectable(selected))
	button.Children(func() {
		Icon(symbol, 17, PrimaryInk)
		Text(label)
	})
	return button
}
