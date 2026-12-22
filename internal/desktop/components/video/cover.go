package video

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type Covers interface {
	Render(*gui.Context, string, float32, float32)
	CachedCover(string) *gui.Bitmap
}

type Images interface {
	Covers
	creator.Avatars
}

// The presenter owns the bitmap and demand collection. Painting only reads it.
func Cover(images Covers, id string, width, height float32) gui.Element {
	box := gui.Box().Style(style.Width(width), style.Height(height), basic.SubtleBackground, basic.RoundedClip)
	if images != nil {
		basic.ThumbnailSource(box)
		box.Children(func() { images.Render(gui.Current(), id, width, height) })
	}
	return box
}

func Thumbnail(covers Covers, card catalog.Summary, width, height float32, progress Progress) gui.Element {
	return Cover(covers, card.CoverID, width, height).Children(func() {
		label := style.Of(style.Position(style.Absolute), style.Bottom(6), basic.Badge)
		if card.Duration > 0 {
			basic.Text(format.Clock(card.Duration)).Style(label, style.Right(6))
		}
		if width >= 180 && (card.Views > 0 || card.Danmaku > 0) {
			gui.Row().Style(label, style.Left(6), style.Align(style.Center), style.Gap(4), style.MaxWidth(width-76), style.Overflow(style.Clip)).Children(func() {
				count := func(icon *gui.SVG, n int64, unit string) {
					if n <= 0 {
						return
					}
					basic.Icon(icon, 13, basic.OnMedia)
					basic.Text(format.ShortCount(n)).Label(fmt.Sprintf("%d %s", n, unit)).Style(basic.Footnote, basic.OnMedia, style.SingleLine(true))
				}
				count(basic.PlayIcon, card.Views, "播放")
				count(basic.CommentIcon, card.Danmaku, "弹幕")
			})
		}
		progress.Draw(width)
	})
}

type Opening struct {
	Card   catalog.Summary
	Images Covers
	Origin basic.CoverOrigin
}

func FromCard(card catalog.Summary, images Covers, thumbnail gui.Element) Opening {
	opening := Opening{Card: card, Images: images}
	if images != nil && card.CoverID != "" && images.CachedCover(card.CoverID) != nil {
		opening.Origin = basic.CaptureCover(thumbnail)
	}
	return opening
}
