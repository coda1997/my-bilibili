package video

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/design/basic"
)

type Actions struct {
	TrackPopup  func(*gui.Signal[bool])
	Menu        func(catalog.Summary) func(*gui.Menu)
	SaveButtons func(SaveControls)
	Closing     func() bool
}

type SaveControls struct {
	Video         catalog.VideoID
	Title         string
	Overlay       bool
	FavoriteCount string
}

// Keep the card and its actions as siblings so each can be reached by
// keyboard and exposed as a distinct button to assistive technology.
func (v *Actions) Wrap(video catalog.Summary, width, height, thumb float32, render func()) {
	if v == nil {
		render()
		return
	}
	hovered := gui.NewSignal(false)
	open := gui.NewSignal(false)
	v.TrackPopup(open)
	menu := v.Menu(video)
	card := gui.Box().Style(style.Width(width), style.Height(height), style.Shrink(0)).OnHover(hovered.Set)
	basic.ContextMenu(card, menu)
	card.Children(func() {
		render()
		gui.Box().Style(style.Position(style.Absolute), style.Width(98), style.Height(30), style.Top(6), style.Left(thumb-104), style.Dynamic(func() style.Attr {
			if hovered.Get() || card.FocusWithin() || open.Get() {
				return style.Opacity(1)
			}
			return style.Opacity(0)
		}), style.Direction(style.Horizontal), style.Gap(4)).Children(func() {
			v.SaveButtons(SaveControls{Video: video.ID, Title: video.Title, Overlay: true})
			more := basic.Action(basic.OverlayAction).Key("more-" + string(video.ID)).Label("更多 · " + video.Title).Tooltip("更多").Disabled(v.Closing)
			more.Children(func() { basic.Icon(basic.MoreIcon, 17, basic.OnMedia) })
			basic.Menu(more, open, menu)
		})
	})
}
