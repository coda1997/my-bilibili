package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

func browseMessage(width, height float32, icon *gui.SVG, message string) {
	gui.Column().Style(style.Width(width), style.Height(height), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
		gui.Icon(icon).Style(style.Size(36), style.TextColor(secondaryInk))
		gui.Text(message).Style(style.MaxWidth(max(1, width-36)), style.FontSize(15), style.TextColor(style.Palette.Text))
	})
}

// Reserve the same thumbnail and title positions as the first visible page.
func feedSkeleton(width, height float32, list bool) {
	columns, cardWidth, cardHeight, coverHeight := feedDimensions(width, list)
	placeholder := func(w, h, radius float32) {
		gui.Box().Style(style.Width(max(1, w)), style.Height(h), style.Radius(radius), style.Background(style.Palette.Surface))
	}
	gui.Column().Style(style.Width(width), style.Height(height), style.Padding(gridTop, feedPadding, feedPadding, feedPadding), style.Gap(feedGap), style.Overflow(style.Clip)).Children(func() {
		for top := gridTop; top < height; top += cardHeight + feedGap {
			gui.Row().Style(style.Height(cardHeight), style.Shrink(0), style.Gap(feedGap)).Children(func() {
				for range columns {
					if list {
						placeholder(192, coverHeight, 10)
						gui.Column().Style(style.Justify(style.Center), style.Gap(10)).Children(func() {
							placeholder((cardWidth-210)*.76, 13, 6)
							placeholder((cardWidth-210)*.42, 10, 5)
						})
						continue
					}
					gui.Column().Style(style.Width(cardWidth), style.Height(cardHeight), style.Gap(9)).Children(func() {
						placeholder(cardWidth, coverHeight, 10)
						gui.Row().Style(style.Gap(9)).Children(func() {
							placeholder(28, 28, 14)
							gui.Column().Style(style.Gap(8)).Children(func() {
								placeholder((cardWidth-37)*.93, 13, 6)
								placeholder((cardWidth-37)*.56, 10, 5)
							})
						})
					})
				}
			})
		}
	})
}
