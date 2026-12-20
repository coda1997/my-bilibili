package feedback

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

// Centered takes no focus. A page may append a recovery action below the text.
func Centered(width, height float32, icon *gui.SVG, message string) gui.Element {
	panel := gui.Column().Style(style.Width(width), style.Height(height), style.Align(style.Center), style.Justify(style.Center), style.Gap(12))
	panel.Children(func() {
		if icon != nil {
			basic.Icon(icon, 36, basic.SecondaryInk)
		}
		basic.Text(message, basic.Status).Style(style.MaxWidth(max(1, width-36)), style.MaxLines(4)).TooltipTruncated()
	})
	return panel
}

func ErrorText[V gui.StringValue](key string, message V) gui.Element {
	return basic.Text(message, basic.Caption, basic.Danger).Key(key).Style(style.MaxLines(3)).TooltipTruncated()
}

func Retry(key, label string) gui.Element {
	button := basic.Button(label, basic.SecondaryAction).Style(style.Shrink(0))
	if key != "" {
		button.Key(key)
	}
	return button
}

// Inline fits narrow rails and keeps retry availability with the caller.
func Inline(width float32, message string, retry func()) {
	basic.Text(message, basic.Secondary).Style(style.Width(width))
	if retry != nil {
		Retry("", "重新加载").OnClick(retry)
	}
}
