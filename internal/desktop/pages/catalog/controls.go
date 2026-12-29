package catalogview

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/design/basic"
)

func (s searchStatus) filtered() bool {
	return s.options.Duration != 0 || s.options.Category != 0
}

func (v *View) changeOptions(status *gui.Signal[searchStatus], options catalog.SearchOptions) {
	if v.status != status || v.hidden || v.closed || v.options == options {
		return
	}
	if status.Peek().initial {
		v.options = options
		v.Refresh()
		return
	}
	v.action(func() error { return v.controller.SearchWithOptions(status.Peek().query, options) })
}

type sortChoice struct {
	label string
	order catalog.SearchOrder
}

func (v *View) searchControls(status *gui.Signal[searchStatus], width float32) {
	gui.DynamicOn(func() catalog.SearchOptions { return status.Get().options }, func(current catalog.SearchOptions) {
		choose := func(options catalog.SearchOptions) { v.changeOptions(status, options) }
		gui.Row().Style(style.Width(width), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			basic.ContentTabs("搜索范围").Children(func() {
				scopes := []struct {
					label   string
					options catalog.SearchOptions
				}{
					{"视频", catalog.SearchOptions{}},
					{"UP 主", catalog.SearchOptions{Creators: true}},
					{"直播间", catalog.SearchOptions{Live: true}},
				}
				for _, scope := range scopes {
					selected := current.Creators == scope.options.Creators && current.Live == scope.options.Live
					navigation.Tab(scope.label, 60, func() bool { return selected }).OnClick(func() {
						if !selected {
							choose(scope.options)
						}
					})
				}
			})
			sortPicker(width, current, choose)
			if current.Creators {
				if current.Order != "" {
					title := "从高到低"
					if current.Ascending {
						title = "从低到高"
					}
					basic.Button(title, basic.SecondaryAction).OnClick(func() {
						next := current
						next.Ascending = !current.Ascending
						choose(next)
					})
				}
				return
			}
			if current.Live {
				return
			}
			durations := []string{"全部时长", "10 分钟以下", "10–30 分钟", "30–60 分钟", "60 分钟以上"}
			basic.Menu(searchPill(durations[current.Duration], current.Duration != 0), nil, func(m *gui.Menu) {
				for i, label := range durations {
					m.Item(label).Radio(i == current.Duration).OnClick(func() {
						next := current
						next.Duration = i
						choose(next)
					})
				}
			})
			categoryPicker(current, choose)
			if current.Category != 0 || current.Duration != 0 {
				basic.Button("清除筛选", basic.SecondaryAction).OnClick(func() {
					choose(catalog.SearchOptions{Order: current.Order})
				})
			}
		})
	})
}

func sortPicker(width float32, current catalog.SearchOptions, choose func(catalog.SearchOptions)) {
	choices := []sortChoice{
		{"综合排序", ""}, {"最多播放", catalog.ByViews}, {"最新发布", catalog.ByPublished},
		{"最多弹幕", catalog.ByDanmaku}, {"最多收藏", catalog.ByFavorites},
	}
	if current.Creators {
		choices = []sortChoice{{"默认排序", ""}, {"粉丝数", catalog.ByFans}, {"等级", catalog.ByLevel}}
	} else if current.Live {
		choices = []sortChoice{{"综合排序", ""}, {"人气直播", catalog.ByOnline}, {"最新开播", catalog.ByLiveTime}}
	}
	sortBy := func(order catalog.SearchOrder) {
		if current.Order != order {
			next := current
			next.Order, next.Ascending = order, false
			choose(next)
		}
	}
	if width >= 850 || (current.Creators || current.Live) && width >= 420 {
		basic.ContentTabs("排序方式").Children(func() {
			for _, choice := range choices {
				selected := current.Order == choice.order
				navigation.Choice(choice.label, func() bool { return selected }).Role(gui.RoleTab).Style(style.PaddingX(8)).
					OnClick(func() { sortBy(choice.order) })
			}
		})
		return
	}
	for _, choice := range choices {
		if current.Order == choice.order {
			basic.Menu(searchPill(choice.label, current.Order != ""), nil, func(m *gui.Menu) {
				for _, item := range choices {
					m.Item(item.label).Radio(current.Order == item.order).OnClick(func() { sortBy(item.order) })
				}
			})
		}
	}
}

func searchPill(label string, selected bool) gui.Element {
	b := basic.Action(basic.Pill).Label(label).AccessSelected(selected).Style(style.PaddingX(9))
	b.Children(func() {
		basic.Text(label)
		basic.Icon(basic.DownIcon, 14, basic.SecondaryInk)
	})
	return b
}

func categoryPicker(current catalog.SearchOptions, choose func(catalog.SearchOptions)) {
	categories := catalog.SearchCategories()
	title := categories[0].Name
	for _, category := range categories {
		if category.ID == current.Category {
			title = category.Name
		}
	}
	open := gui.NewSignal(false)
	b := searchPill(title, current.Category != 0).HasPopup(gui.PopupMenu)
	b.OnClick(func() { open.Set(!open.Peek()) })
	basic.Popover(b, open, basic.PopupOptions{Key: "search-categories"}, func() {
		gui.Row().Style(style.Width(248), style.Wrap(true), style.Gap(4)).Children(func() {
			for _, category := range categories {
				active := category.ID == current.Category
				navigation.Choice(category.Name, func() bool { return active }).Style(style.Width(80)).OnClick(func() {
					open.Set(false)
					next := current
					next.Category = category.ID
					choose(next)
				})
			}
		})
	})
}
