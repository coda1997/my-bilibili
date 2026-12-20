package basic

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

func Image(bitmap *gui.Bitmap) *gui.ImageElement { return gui.Image(bitmap) }

func Avatar(name string, bitmap *gui.Bitmap, size float32) gui.Element {
	return gui.Avatar(name, bitmap).Style(style.Size(size), style.Radius(size/2))
}

func AvatarFallback(name string, size float32) {
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	if first == utf8.RuneError {
		first = '?'
	}
	colors := [...]style.Color{style.Hex("#864865"), style.Hex("#356677"), style.Hex("#5a5897"), style.Hex("#84562d"), style.Hex("#43705e")}
	gui.Box().Style(style.Size(size), style.Radius(size/2), style.Align(style.Center), style.Justify(style.Center), style.Background(colors[int(first)%len(colors)])).Children(func() {
		gui.Text(string(first)).Style(style.FontSize(size*.47), style.FontWeight(style.Semibold), OnMedia)
	})
}

func Placeholder(width, height, radius float32) {
	gui.Box().Style(style.Width(max(1, width)), style.Height(height), style.Radius(radius), SubtleBackground)
}

var Badge = style.Of(style.Padding(2, 5), style.Radius(4), Footnote, style.Background(f.Media.Alpha(.74)), OnMedia)
var Hint = style.Of(style.Padding(5, 9), Body, OnMedia, style.Background(f.Media.Alpha(.92)), style.Radius(6))

func NotificationDot(label string) gui.Element {
	return gui.Box().Label(label).Style(style.Size(6), style.Radius(3), style.Background(style.Palette.Accent))
}

func Progress[V gui.FloatValue](value V) gui.Element {
	return gui.ProgressBar(value).Style(style.Height(3), style.Radius(1.5))
}

func OverlayProgress(width, fraction float32) {
	gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Bottom(0), style.Width(width), style.Height(3), style.Background(style.RGBA(0, 0, 0, .55))).Children(func() {
		gui.Box().Style(style.Width(width*fraction), style.Height(3), style.Background(style.Palette.Accent))
	})
}
