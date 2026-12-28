package creator

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

type Avatars interface {
	Avatar(id, name string, size float32, fallback func())
}

func Avatar(images Avatars, id, name string, size float32) {
	if images == nil || id == "" {
		basic.AvatarFallback(name, size)
		return
	}
	images.Avatar(id, name, size, func() { basic.AvatarFallback(name, size) })
}

func Action(name string, id int64, open func(int64) error, avatar bool, content func()) {
	if id <= 0 || open == nil {
		content()
		return
	}
	failed := gui.NewSignal(false)
	label := "查看" + name + "的投稿"
	b := basic.Action(basic.Inline).Style(style.MinWidth(28), style.MinHeight(20)).Label(label).TabStop(!avatar).Tooltip(func() string {
		if failed.Get() {
			return "打开失败，点击重试"
		}
		return label
	})
	b.Children(content)
	b.OnClick(func() { failed.Set(open(id) != nil) })
}

// Byline keeps the avatar and name in a single keyboard stop.
func Byline(images Avatars, name, avatar string, id int64, open func(int64) error, width, size, gap float32, ink style.Attr) {
	Action(name, id, open, false, func() {
		gui.Row().Style(style.Align(style.Center), style.Gap(gap), style.MinHeight(28)).Children(func() {
			Avatar(images, avatar, name, size)
			basic.Text(name).Style(style.MaxWidth(max(1, width-size-gap)), style.SingleLine(true), ink).TooltipTruncated()
		})
	})
}
