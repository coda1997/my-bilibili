package basic

import (
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

// OnInteraction cancels delayed focus restoration as soon as the user acts.
func OnInteraction(root gui.Element, action func()) {
	root.ObserveInput(func(event gui.InputEvent) {
		switch event.Kind {
		case gui.InputPointerDown, gui.InputKeyDown, gui.InputText, gui.InputCompose:
			action()
		}
	})
}

func Switch(on *gui.Signal[bool], label string) gui.Element {
	return gui.Switch(on, label).Style(style.Height(f.SmallHeight), style.Reverse(true), style.Justify(style.SpaceBetween), style.FontWeight(style.Semibold))
}

func Checkbox(on *gui.Signal[bool], label string) gui.Element {
	return gui.Checkbox(on, label).Style(style.Height(f.SmallHeight), Body)
}

func TextField(value *gui.Signal[string], label string) *gui.TextInputElement {
	input := gui.TextInput(value).Placeholder(label)
	input.Label(label).FocusRing(true).Style(fieldStyle(), style.PaddingX(12))
	return input
}

func OnFieldEscape(input *gui.TextInputElement, escape func()) {
	input.OnTextKey(func(key gui.TextKey) bool {
		if key.Key != gui.KeyEscape || key.Mods != 0 || escape == nil {
			return false
		}
		escape()
		return true
	})
}

func fieldStyle() style.Attr {
	return style.Of(style.Radius(f.GroupHeight/2), style.Height(f.GroupHeight), Body, SubtleBackground, PrimaryInk, style.BorderWidth(1), style.Dynamic(f.FieldBorder))
}

type SearchOptions struct {
	Key, Label     string
	Suggestions    func(string) []string
	Width          func() float32
	Disabled       func() bool
	Submit, Escape func()
	ContextMenu    func(*gui.Menu)
}

func SearchField(value *gui.Signal[string], options SearchOptions) *gui.TextInputElement {
	// The editor clips scrolled text to its own bounds, including its padding.
	// Reserve space for the buttons on the enclosing field instead.
	box := gui.Row().Style(fieldStyle(), style.PaddingX(f.ControlHeight), style.Align(style.Center), style.Shrink(0))
	var input *gui.TextInputElement
	box.Children(func() {
		combo := gui.ComboboxBase(value)
		input = combo.Input.Placeholder(options.Label).MaxLength(2048)
		input.AutoComplete(gui.AutoCompleteList)
		width := style.Dynamic(func() style.Attr { return style.Width(options.Width()) })
		box.Style(width, f.Highlight, style.Dynamic(func() style.Attr {
			if input.Focused() {
				return style.BorderColor(style.Palette.Accent)
			}
			return f.FieldBorder()
		})).Draw(func(p *gui.Painter, r gui.Rect) {
			if input.FocusVisible() {
				p.FocusRing(r, f.GroupHeight/2)
			}
		})
		combo.Popup(func(panel gui.Element) {
			Surface(panel, Floating).Style(width, style.Padding(5), style.Gap(2))
			// A combobox accepts the first item on Enter. Until the user moves
			// to an alternative, the committed input must be that first item.
			suggestions := func() []string {
				typed := strings.TrimSpace(combo.Filter())
				matches := options.Suggestions(typed)
				if typed == "" || len(matches) == 0 || matches[0] == typed {
					return matches
				}
				return append([]string{typed}, matches...)
			}
			gui.For(suggestions, func(s string) string { return s }, func(q string) {
				option := combo.Item(q).Label(q).Tooltip(q).Style(f.Highlight, style.Height(30), style.Radius(f.ItemRadius), style.Align(style.Center), style.PaddingX(9), style.Checked(style.Background(f.Selection)))
				option.Children(func() {
					Text(q).Style(style.SingleLine(true), style.Dynamic(func() style.Attr { return style.MaxWidth(options.Width() - 28) }))
				})
				option.OnClick(options.Submit)
			})
		}, gui.Placement{Align: style.Center, Offset: 4})
		input.FocusRing(false).Key(options.Key+"-text").Label(options.Label).Disabled(options.Disabled).
			Style(style.Width(0), style.Grow(1), style.Height(f.GroupHeight), Body, PrimaryInk)
		input.OnSubmit(func() { combo.Close(); options.Submit() })
		OnFieldEscape(input, options.Escape)
		IconButton(options.Key+"-submit", "搜索", SearchIcon).Style(style.Position(style.Absolute), style.Left(0), style.Top(0)).Disabled(options.Disabled).OnClick(options.Submit)
		gui.Show(func() bool { return value.Get() != "" }, func() {
			IconButton(options.Key+"-clear", "清除输入", DismissToastIcon).Style(style.Position(style.Absolute), style.Right(0), style.Top(0)).Disabled(options.Disabled).OnClick(func() { value.Set(""); input.Focus() })
		})
	})
	if options.ContextMenu != nil {
		ContextMenu(box, options.ContextMenu)
	}
	return input
}
