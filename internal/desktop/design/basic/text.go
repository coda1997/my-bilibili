package basic

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

// Typography roles are shared by static and reactive text and compound controls.
var (
	CenterText     = style.TextAlign(style.Center)
	LargeTitle     = f.LargeTitle
	Title          = f.Title
	PageTitle      = f.PageTitle
	Section        = f.Section
	Headline       = f.Headline
	VideoTitle     = style.Of(f.Reading, style.FontWeight(style.Semibold), style.MaxLines(2))
	CompactTitle   = style.Of(VideoTitle, f.Body)
	Body           = f.Body
	Emphasis       = f.Emphasis
	Secondary      = f.Secondary
	Caption        = f.Caption
	Footnote       = f.Footnote
	PrimaryInk     = style.TextColor(style.Palette.Text)
	SecondaryInk   = style.TextColor(style.Palette.TextMuted)
	BrandInk       = style.TextColor(style.Palette.Accent)
	SelectedInk    = style.TextColor(f.SelectedInk)
	Danger         = style.TextColor(style.Palette.Danger)
	OnMedia        = style.TextColor(f.White)
	MediaCaption   = style.Of(Caption, OnMedia)
	MediaSecondary = style.Of(Footnote, style.TextColor(f.MediaMuted))
	MediaError     = style.Of(Body, style.TextColor(f.MediaDanger))
	Status         = f.Status
	Reading        = f.Reading
	SidebarLabel   = f.SidebarLabel
	Paragraph      = f.Paragraph
)

func Text[V gui.StringValue](value V, roles ...style.Attr) gui.Element {
	el := gui.Text(value).Style(Body)
	if len(roles) > 0 {
		el.Style(roles...)
	}
	return el
}

// AccessibleText publishes a text label without laying out or painting glyphs.
func AccessibleText[V gui.StringValue](value V) gui.Element {
	return gui.Box().Role(gui.RoleText).Label(value)
}

func Divider() gui.Element { return gui.Divider() }
