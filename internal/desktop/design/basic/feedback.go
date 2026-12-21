package basic

import (
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

func Spinner() gui.Element { return gui.Spinner().Style(style.Size(15)) }

func LoadingLabel(message string) {
	Row().Children(func() {
		Spinner().Label(message)
		Text(message, Secondary)
	})
}

type toastEntry struct {
	parts gui.ToastParts
	focus string
}

func ToastViewport(offset func() float32, busy func(id string) bool) {
	// This signal tracks only which MyGo rows are mounted. The toaster
	// remains the owner of queueing, actions, timeouts and announcements.
	rows := gui.NewSignalFunc([]*toastEntry(nil), slices.Equal[[]*toastEntry]).OwnedWrite()
	stacked := gui.NewMemo(func() bool { return len(rows.Get()) > 1 })
	anchor := style.Of(style.Size(style.Fill), style.Align(style.Center), style.Justify(style.End))
	gui.ToastViewportBase(func(column gui.Element) {
		// Keep the anchor fixed as the last toast leaves layout. Empty space
		// passes input through and must not pause the toast timer.
		column.PassThrough(true).Style(anchor, style.Gap(f.ControlGap),
			style.Dynamic(func() style.Attr { return style.PaddingBottom(offset()) }))
		column.Children(func() {
			gui.Show(func() bool { return !stacked.Get() }, func() {
				gui.Column().PassThrough(true).Style(anchor).Children(func() {
					singleToast(rows, busy)
				})
			})
		})
	}, func(t gui.ToastParts) {
		// MyGo orders the stack and restores older entries when a slot opens.
		// Remove stacked rows immediately so they never cover another action.
		t.Root.Hidden(func() bool { return !stacked.Get() })
		entry := &toastEntry{parts: t}
		gui.Show(stacked, func() { entry.render(busy) })
		rows.Set(append(slices.Clone(rows.Peek()), entry))
		gui.OnCleanup(func() {
			rows.Set(slices.DeleteFunc(slices.Clone(rows.Peek()), func(old *toastEntry) bool { return old == entry }))
		})
	})
}

// MyGo creates a new entry with its own timer even for a repeat of the
// same ID. Keep one reversible surface, replacing only its live contents.
func singleToast(rows *gui.Signal[[]*toastEntry], busy func(id string) bool) {
	gui.ForStore(rows, func(*toastEntry) bool { return true }, func(row *gui.Store[*toastEntry]) {
		gui.Column().Style(f.ToastMotion(gui.Current())).Children(func() {
			gui.Dynamic(func() {
				entry := row.Get()
				root := gui.Column().Role(gui.RoleStatus).Label(entry.parts.Title)
				root.OnKey(func(k gui.KeyEvent) bool {
					if k.Key != gui.KeyEscape || k.Mods != 0 {
						return false
					}
					entry.parts.Dismiss()
					return true
				})
				root.Children(func() { entry.render(busy) })
			})
		})
	})
}

func (entry *toastEntry) render(busy func(id string) bool) {
	t := entry.parts
	root := Surface(gui.Row().Key(t.ID), Toast).Style(style.Align(style.Center), style.Gap(12), style.MaxWidth(520), style.Padding(10, 10, 10, 16), PrimaryInk)
	root.Children(func() {
		gui.Column().Style(style.Gap(3)).Children(func() {
			Text(t.Title, Headline)
			if t.Description != "" {
				Text(t.Description, Secondary)
			}
		})
		button := style.Of(f.Interaction, style.Height(30), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(9))
		if t.Action != "" {
			action := entry.button(t.ActionButton(), "action")
			if busy != nil {
				action.Disabled(func() bool { return busy(t.ID) })
			}
			action.Style(button, style.PaddingX(10), style.Background(f.Selection)).Children(func() {
				Text(t.Action, Emphasis)
			})
		}
		entry.button(t.CloseButton(), "dismiss").Label("关闭提示").Style(button, style.Width(30)).Children(func() {
			Icon(DismissToastIcon, 16, PrimaryInk)
		})
	})
}

// A toast gaining or losing neighbors moves between the single surface and
// the stack. Keep keyboard focus on its action so the timer resumes on blur.
func (entry *toastEntry) button(button gui.Element, role string) gui.Element {
	if entry.focus == role {
		button.AutoFocus()
	}
	gui.Watch(button.Focused, func(on, was bool) {
		if on {
			entry.focus = role
		} else if was && entry.focus == role {
			entry.focus = ""
		}
	})
	return button.Key(entry.parts.ID + "-" + role)
}
