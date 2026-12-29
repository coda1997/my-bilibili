package basic

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// Thin icons share a 24 point grid. Keep the glyph separate from the button's
// accessible name so changing the display language doesn't change the layout.
func glyph(path string) *gui.SVG {
	return gui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"><path d="` + path + `"/></svg>`))
}

var (
	TVMark        = glyph("M8 6 5 2 M16 6 19 2 M5 6H19Q22 6 22 9V18Q22 21 19 21H5Q2 21 2 18V9Q2 6 5 6Z M8 12V14 M16 12V14")
	PanelIcon     = glyph("M5 4H19Q22 4 22 7V17Q22 20 19 20H5Q2 20 2 17V7Q2 4 5 4Z M9 4V20 M5 9H6 M5 12H6")
	HomeIcon      = glyph("M3 10 12 3 21 10V19Q21 21 19 21H15V14H9V21H5Q3 21 3 19Z")
	HistoryIcon   = glyph("M3 5V10H8 M3 10A9.1 9.1 0 1 1 4 17 M12 7V12L15 14")
	AccountIcon   = glyph("M12 3A4 4 0 1 1 12 11A4 4 0 1 1 12 3 M4 21Q4 15 12 15Q20 15 20 21")
	BackIcon      = glyph("M15 5 8 12 15 19")
	ForwardIcon   = glyph("M9 5 16 12 9 19")
	DownIcon      = glyph("M5 9 12 16 19 9")
	FollowingIcon = glyph("M4 10A10 10 0 0 1 14 20 M4 4A16 16 0 0 1 20 20 M5 17A1.5 1.5 0 1 0 5 20A1.5 1.5 0 1 0 5 17Z")
	LiveIcon      = glyph("M4.9 6.9A10 10 0 0 0 4.9 17.1 M19.1 6.9A10 10 0 0 1 19.1 17.1 M7.8 9.8A6 6 0 0 0 7.8 14.2 M16.2 9.8A6 6 0 0 1 16.2 14.2 M12 10.5A1.5 1.5 0 1 0 12 13.5A1.5 1.5 0 1 0 12 10.5Z")
	CloudIcon     = glyph("M6 18H18A4 4 0 0 0 18 10A6.5 6.5 0 0 0 5 10A4 4 0 0 0 6 18Z")
	LaterIcon     = glyph("M12 2A10 10 0 1 1 12 22A10 10 0 1 1 12 2Z M12 6V12L16 14")
	FavoriteIcon  = glyph("M12 2 15 8.5 22 9.5 17 14.5 18 21.5 12 18 6 21.5 7 14.5 2 9.5 9 8.5Z")
	LikeIcon      = glyph("M7 10H3V21H7Z M7 10Q11 7 11 3Q11 2 12 2Q16 2 14 9H19Q22 9 21 13L19.5 19Q19 21 17 21H7")
	CoinIcon      = glyph("M12 2A10 10 0 1 1 12 22A10 10 0 1 1 12 2Z M8 7 12 11 16 7 M8 11H16 M8 15H16 M12 11V18")
	TripleIcon    = glyph("M12 2 21 7V17L12 22 3 17V7Z M9 8Q10 7 12 7C16 7 16 12 12 12H11 M12 12C16.5 12 16 17 12 17Q10 17 9 16")
	ShareIcon     = glyph("M13 4 22 12 13 20V15Q6 15 2 20Q3 9 13 9Z")
	ReplyIcon     = glyph("M10 5 3 12 10 19 M3 12H14Q21 12 21 19")
	SavedIcon     = glyph("M4 12 10 18 21 6")
	SearchIcon    = glyph("M10 3A7 7 0 1 1 10 17A7 7 0 1 1 10 3 M15 15 21 21")
	GridIcon      = glyph("M3 3H10V10H3Z M14 3H21V10H14Z M3 14H10V21H3Z M14 14H21V21H14Z")
	ListIcon      = glyph("M3 5H4 M8 5H21 M3 12H4 M8 12H21 M3 19H4 M8 19H21")
	RefreshIcon   = glyph("M21 4V10H15 M3 20V14H9 M4 8A9 9 0 0 1 21 10 M20 16A9 9 0 0 1 3 14")
	CommentIcon   = glyph("M5 4H19Q22 4 22 7V16Q22 19 19 19H11L7 22V19H5Q2 19 2 16V7Q2 4 5 4Z M6 9H18 M6 14H14")
	MoreIcon      = glyph("M4 11A1 1 0 1 1 4 13A1 1 0 1 1 4 11 M12 11A1 1 0 1 1 12 13A1 1 0 1 1 12 11 M20 11A1 1 0 1 1 20 13A1 1 0 1 1 20 11")
	PlayIcon      = glyph("M6 3 20 12 6 21Z")
	PauseIcon     = glyph("M6 4H9V20H6Z M15 4H18V20H15Z")
	NextIcon      = glyph("M5 4 16 12 5 20Z M19 4V20")
	VolumeIcon    = glyph("M3 9H7L12 4V20L7 15H3Z M16 9Q19 12 16 15 M19 6Q25 12 19 18")
	MuteIcon      = glyph("M3 9H7L12 4V20L7 15H3Z M16 10 21 15 M21 10 16 15")
	TheaterIcon   = glyph("M2 6H22V18H2Z")
	PictureIcon   = glyph("M2 4H22V20H2Z M12 11H19V17H12Z M5 7L9 11 M5 11H9V7")
	RestoreIcon   = glyph("M2 4H22V20H2Z M12 11H19V17H12Z M5 7L9 11 M5 11V7H9")
	ExpandIcon    = glyph("M3 9V3H9 M15 3H21V9 M21 15V21H15 M9 21H3V15")
	ShrinkIcon    = glyph("M3 9H9V3 M15 3V9H21 M21 15H15V21 M9 21V15H3")
)

var DismissToastIcon = glyph("M6 6 18 18 M6 18 18 6")
var DanmakuOffIcon = glyph("M3 3L21 21 M7 4H19Q22 4 22 7V16 M16 19H11L7 22V19H5Q2 19 2 16V7 M13 9H18 M6 14H10")

func Icon[V gui.SVGValue](symbol V, size float32, tone style.Attr) gui.Element {
	return gui.Icon(symbol).Style(style.Size(size), tone)
}
