package desktop

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	catalogview "my-bilibili/internal/desktop/catalog"
	"my-bilibili/internal/desktop/controls"
)

var (
	brand        = style.Palette.Accent
	selectedInk  = style.LightDark(style.Hex("#b82254"), style.Hex("#ff9abe"))
	secondaryInk = style.Palette.TextMuted
	railTint     = style.LightDark(style.Hex("#efeff2"), style.Hex("#2b2b2e"))
)

// Thin icons share a 24 point grid. Keep the glyph separate from the button's
// accessible name so changing the display language doesn't change the layout.
func glyph(path string) *gui.SVG {
	return gui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"><path d="` + path + `"/></svg>`))
}

var (
	tvMark        = glyph("M8 6 5 2 M16 6 19 2 M5 6H19Q22 6 22 9V18Q22 21 19 21H5Q2 21 2 18V9Q2 6 5 6Z M8 12V14 M16 12V14")
	panelIcon     = glyph("M5 4H19Q22 4 22 7V17Q22 20 19 20H5Q2 20 2 17V7Q2 4 5 4Z M9 4V20 M5 9H6 M5 12H6")
	homeIcon      = glyph("M3 10 12 3 21 10V19Q21 21 19 21H15V14H9V21H5Q3 21 3 19Z")
	historyIcon   = glyph("M3 5V10H8 M3 10A9.1 9.1 0 1 1 4 17 M12 7V12L15 14")
	accountIcon   = glyph("M12 3A4 4 0 1 1 12 11A4 4 0 1 1 12 3 M4 21Q4 15 12 15Q20 15 20 21")
	backIcon      = glyph("M15 5 8 12 15 19")
	forwardIcon   = glyph("M9 5 16 12 9 19")
	downIcon      = glyph("M5 9 12 16 19 9")
	followingIcon = glyph("M4 10A10 10 0 0 1 14 20 M4 4A16 16 0 0 1 20 20 M5 17A1.5 1.5 0 1 0 5 20A1.5 1.5 0 1 0 5 17Z")
	cloudIcon     = glyph("M6 18H18A4 4 0 0 0 18 10A6.5 6.5 0 0 0 5 10A4 4 0 0 0 6 18Z")
	laterIcon     = glyph("M12 2A10 10 0 1 1 12 22A10 10 0 1 1 12 2Z M12 6V12L16 14")
	favoriteIcon  = glyph("M12 2 15 8.5 22 9.5 17 14.5 18 21.5 12 18 6 21.5 7 14.5 2 9.5 9 8.5Z")
	searchIcon    = glyph("M10 3A7 7 0 1 1 10 17A7 7 0 1 1 10 3 M15 15 21 21")
	gridIcon      = glyph("M3 3H10V10H3Z M14 3H21V10H14Z M3 14H10V21H3Z M14 14H21V21H14Z")
	listIcon      = glyph("M3 5H4 M8 5H21 M3 12H4 M8 12H21 M3 19H4 M8 19H21")
	refreshIcon   = glyph("M21 4V10H15 M3 20V14H9 M4 8A9 9 0 0 1 21 10 M20 16A9 9 0 0 1 3 14")
	commentIcon   = glyph("M5 4H19Q22 4 22 7V16Q22 19 19 19H11L7 22V19H5Q2 19 2 16V7Q2 4 5 4Z M6 9H18 M6 14H14")
	moreIcon      = glyph("M4 11A1 1 0 1 1 4 13A1 1 0 1 1 4 11 M12 11A1 1 0 1 1 12 13A1 1 0 1 1 12 11 M20 11A1 1 0 1 1 20 13A1 1 0 1 1 20 11")
	playIcon      = glyph("M6 3 20 12 6 21Z")
	pauseIcon     = glyph("M6 4H9V20H6Z M15 4H18V20H15Z")
	nextIcon      = glyph("M5 4 16 12 5 20Z M19 4V20")
	volumeIcon    = glyph("M3 9H7L12 4V20L7 15H3Z M16 9Q19 12 16 15 M19 6Q25 12 19 18")
	muteIcon      = glyph("M3 9H7L12 4V20L7 15H3Z M16 10 21 15 M21 10 16 15")
	theaterIcon   = glyph("M2 6H22V18H2Z")
	expandIcon    = glyph("M3 9V3H9 M15 3H21V9 M21 15V21H15 M9 21H3V15")
	shrinkIcon    = glyph("M3 9H9V3 M15 3V9H21 M21 15H15V21 M9 21V15H3")
)

func iconButton(key, label string, icon *gui.SVG) gui.Element {
	b := gui.ButtonBase().Key(key).Label(label).Tooltip(label).Style(style.Size(32), style.Radius(16), style.Align(style.Center), style.Justify(style.Center), controls.BrowseInteraction)
	b.Children(func() { gui.Icon(icon).Style(style.Size(18), style.TextColor(style.Palette.Text)) })
	return b
}

type cardRenderer interface {
	catalogview.CoverRenderer
	Avatar(id, name string, size float32, fallback func())
}

func creatorAvatar(images cardRenderer, id, name string, size float32) {
	if images == nil || id == "" {
		creatorMark(name, size)
		return
	}
	images.Avatar(id, name, size, func() { creatorMark(name, size) })
}

func creatorMark(name string, size float32) {
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	if first == utf8.RuneError {
		return
	}
	colors := [...]style.Color{style.Hex("#864865"), style.Hex("#356677"), style.Hex("#5a5897"), style.Hex("#84562d"), style.Hex("#43705e")}
	gui.Box().Style(style.Size(size), style.Radius(size/2), style.Align(style.Center), style.Justify(style.Center), style.Background(colors[int(first)%len(colors)])).Children(func() {
		gui.Text(string(first)).Style(style.FontSize(size*.47), style.FontWeight(style.Semibold), style.TextColor(style.Hex("#ffffff")))
	})
}

func creatorAction(name string, id int64, open func(int64) error, avatar bool, content func()) {
	if id <= 0 || open == nil {
		content()
		return
	}
	failed := gui.NewSignal(false)
	label := "查看" + name + "的投稿"
	b := gui.ButtonBase().Label(label).TabStop(!avatar).Tooltip(func() string {
		if failed.Get() {
			return "打开失败，点击重试"
		}
		return "在浏览器中" + label
	}).Style(style.Cursor(style.CursorPointer), style.Radius(6), style.Hover(style.Background(style.Palette.SurfaceHover)))
	b.Children(content)
	b.OnClick(func() { failed.Set(open(id) != nil) })
}
