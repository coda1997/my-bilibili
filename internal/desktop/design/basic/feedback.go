package basic

import (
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

func ToastViewport(offset func() float32, render func(gui.ToastParts)) {
	gui.ToastViewportBase(func(column gui.Element) {
		column.Style(style.AlignSelf(style.Center), style.Align(style.Center), style.MarginTop(style.AutoMargin), style.Dynamic(func() style.Attr { return style.MarginBottom(offset()) }), style.Gap(f.ControlGap))
	}, render)
}

func ToastRow(t gui.ToastParts, busy func() bool) {
	Surface(t.Root.Key(t.ID), Toast).Style(Fade, style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(12), style.MaxWidth(520), style.Padding(10, 10, 10, 16), PrimaryInk)
	gui.Column().Style(style.Gap(3)).Children(func() {
		Text(t.Title, Headline)
		if t.Description != "" {
			Text(t.Description, Secondary)
		}
	})
	button := style.Of(style.Height(30), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(9),
		style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if t.Action != "" {
		action := t.ActionButton().Key(t.ID + "-action")
		if busy != nil {
			action.Disabled(busy)
		}
		action.Style(button, style.PaddingX(10), style.Background(f.Selection)).Children(func() {
			Text(t.Action, Emphasis)
		})
	}
	t.CloseButton().Label("关闭提示").Key(t.ID+"-dismiss").Style(button, style.Width(30)).Children(func() {
		Icon(DismissToastIcon, 16, PrimaryInk)
	})
}
