package navigation

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func DurationFilters(selected int, disabled bool, choose func(int)) {
	basic.ToolbarGroup().Label("视频时长").Children(func() {
		for index, filter := range durations {
			active := index == selected
			button := Choice(filter.label, func() bool { return active }).Disabled(disabled).Style(style.PaddingX(10))
			button.OnClick(func() {
				if !active {
					choose(index)
				}
			})
		}
	})
}

func DurationMenu(selected int, disabled bool, choose func(int)) {
	title := DurationLabel(selected)
	if selected == 0 {
		title = "全部时长"
	}
	button := basic.Action(basic.Pill).Key("duration-menu").Label(title).AccessSelected(selected != 0).Disabled(disabled).Style(style.Height(34))
	button.Children(func() {
		basic.Text(title)
		basic.Icon(basic.DownIcon, 14, basic.SecondaryInk)
	})
	basic.Menu(button, nil, func(m *gui.Menu) {
		for i, filter := range durations {
			m.Item(filter.label).Radio(i == selected).OnClick(func() { choose(i) })
		}
	})
}

func Choice(label string, selected func() bool) gui.Element {
	button := basic.Segment(selected).Label(label)
	button.Children(func() { basic.Text(label) })
	return button
}

func Tab(label string, width float32, selected func() bool) gui.Element {
	return Choice(label, selected).Role(gui.RoleTab).Style(style.Width(width))
}

func Destination(key, label string, icon *gui.SVG, width float32, selected bool) gui.Element {
	button := basic.SidebarButton(selected).Key(key).Label(label).Style(style.Width(width))
	button.Children(func() {
		basic.Icon(icon, 17, basic.BrandInk)
		basic.Text(label, basic.SidebarLabel)
	})
	return button
}
