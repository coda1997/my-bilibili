package video

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type Card struct {
	Summary     catalog.Summary
	Images      Images
	Progress    Progress
	OpenCreator func(int64) error
}

func (v Card) Render(width, height, coverHeight float32, list, hasActions bool) (gui.Element, gui.Element) {
	var thumbnail gui.Element
	card := v.Summary
	label := fmt.Sprintf("%s · %s · %s", card.Title, card.Creator, format.Clock(card.Duration))
	item := basic.Action(basic.Card).Key("recommendation-"+string(card.ID)).Style(style.Width(width), style.Height(height), basic.ContentBackground).
		Role(gui.RoleButton).Label(label).FocusRing(true).FocusRingOffset(-1)
	if progress := v.Progress.Label; progress != "" {
		item.Description(progress)
	}
	item.Children(func() {
		if list {
			gui.Row().Style(style.Width(width), style.Gap(16), style.Align(style.Center)).Children(func() {
				thumbnail = Thumbnail(v.Images, card, 192, coverHeight, v.Progress)
				gui.Column().Style(style.Gap(8)).Children(func() {
					v.caption(width - 208)
					if progress := v.Progress.Label; progress != "" {
						basic.Text(progress).Style(style.MaxWidth(width-208), style.SingleLine(true), style.PaddingLeft(37), basic.Caption, basic.SelectedInk).TooltipTruncated()
					}
				})
			})
			return
		}
		gui.Column().Style(style.Width(width), style.Height(height), style.Gap(9)).Children(func() {
			thumbnail = Thumbnail(v.Images, card, width, coverHeight, v.Progress)
			labelWidth := width - 12
			if hasActions {
				labelWidth -= 102
			}
			if progress := v.Progress.Label; progress != "" {
				basic.Text(progress).Style(style.Position(style.Absolute), style.Top(6), style.Left(6), style.MaxWidth(labelWidth), style.SingleLine(true), basic.Badge, basic.MediaCaption).TooltipTruncated()
			}
			v.caption(width)
		})
	})
	return item, thumbnail
}

func (v Card) caption(width float32) {
	card := v.Summary
	gui.Row().Style(style.Width(width), style.Gap(9), style.Align(style.Start)).Children(func() {
		creator.Action(card.Creator, card.CreatorID, v.OpenCreator, true, func() { creator.Avatar(v.Images, card.AvatarID, card.Creator, 28) })
		textWidth := max(width-38, 1)
		gui.Column().Style(style.Width(textWidth), style.Gap(4)).Children(func() {
			Title(card.Title, textWidth)
			date, exact := format.PublicationDate(card.Published, time.Now())
			gui.Row().Style(style.Width(textWidth), style.Align(style.Center), style.Gap(5)).Children(func() {
				creator.Action(card.Creator, card.CreatorID, v.OpenCreator, false, func() {
					limit := textWidth
					if date != "" {
						limit -= min(textWidth*.52, float32(len([]rune(date)))*10+10)
					}
					basic.Text(card.Creator).Style(style.MaxWidth(max(1, limit)), style.SingleLine(true), basic.Caption).TooltipTruncated()
				})
				if date != "" {
					basic.Text("· "+date).Style(basic.Caption, style.SingleLine(true), style.Shrink(1)).Tooltip(exact)
				}
			})
		})
	})
}

func Title[V gui.StringValue](title V, width float32) gui.Element {
	return basic.Text(title, basic.VideoTitle).Style(style.Width(width)).TooltipTruncated()
}
