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

func CompactSize(width float32) (float32, float32) {
	thumb := min(float32(185), width*.43)
	height := max(74, thumb*9/16)
	return thumb, height
}

func Compact(images Covers, item catalog.Summary, width float32, disabled bool, openCreator func(int64) error) (gui.Element, gui.Element) {
	var thumbnail gui.Element
	thumb, height := CompactSize(width)
	caption := width - thumb - 10
	button := basic.Action(basic.Card).Key("related-"+string(item.ID)).Label(fmt.Sprintf("%s · %s", item.Title, item.Creator)).Description(format.Clock(item.Duration)).Disabled(disabled).
		Style(style.Width(width), style.Height(height), style.Shrink(0), style.Gap(10), style.Align(style.Center))

	button.Children(func() {
		thumbnail = Thumbnail(images, item, thumb, thumb*9/16, Progress{})
		gui.Column().Style(style.Width(caption), style.Gap(6)).Children(func() {
			basic.Text(item.Title).Style(style.Width(caption), basic.CompactTitle).TooltipTruncated()
			gui.Row().Style(style.Width(caption), style.Align(style.Center), style.Gap(4)).Children(func() {
				nameWidth := caption
				if item.Views > 0 {
					nameWidth -= min(98, caption*.6)
				}
				creator.Action(item.Creator, item.CreatorID, openCreator, false, func() {
					basic.Text(item.Creator).Style(style.MaxWidth(nameWidth), style.SingleLine(true), basic.Caption).TooltipTruncated()
				})
				if item.Views > 0 {
					basic.Text("· "+format.ViewCount(item.Views)).Style(style.Shrink(1), style.SingleLine(true), basic.Caption).TooltipTruncated()
				}
			})
		})
	})
	return button, thumbnail
}
