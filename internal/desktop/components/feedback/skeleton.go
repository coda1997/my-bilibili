package feedback

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
)

// Reserve the same thumbnail and title positions as the first visible page.
func Skeleton(width, height float32, list bool) {
	columns, cardWidth, cardHeight, coverHeight := video.Dimensions(width, list)
	gui.Column().Style(style.Width(width), style.Height(height), style.Padding(video.GridTop, video.Padding, video.Padding, video.Padding), style.Gap(video.Gap), style.Overflow(style.Clip)).Children(func() {
		for top := video.GridTop; top < height; top += cardHeight + video.Gap {
			gui.Row().Style(style.Height(cardHeight), style.Shrink(0), style.Gap(video.Gap)).Children(func() {
				for range columns {
					if list {
						basic.Placeholder(192, coverHeight, 10)
						gui.Column().Style(style.Justify(style.Center), style.Gap(10)).Children(func() {
							basic.Placeholder((cardWidth-210)*.76, 13, 6)
							basic.Placeholder((cardWidth-210)*.42, 10, 5)
						})
						continue
					}
					gui.Column().Style(style.Width(cardWidth), style.Height(cardHeight), style.Gap(9)).Children(func() {
						basic.Placeholder(cardWidth, coverHeight, 10)
						gui.Row().Style(style.Gap(9)).Children(func() {
							basic.Placeholder(28, 28, 14)
							gui.Column().Style(style.Gap(8)).Children(func() {
								basic.Placeholder((cardWidth-37)*.93, 13, 6)
								basic.Placeholder((cardWidth-37)*.56, 10, 5)
							})
						})
					})
				}
			})
		}
	})
}
