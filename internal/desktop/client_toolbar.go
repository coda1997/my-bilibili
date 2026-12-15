package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

const toolbarLabel = "搜索视频或粘贴链接"

func (v *Client) toolbar() gui.Element {
	state := v.presentation
	bar := gui.Row().Key("client-toolbar").Role(gui.RoleGroup).Label("视频工具栏").Style(
		style.Width(style.Fill), style.Height(52), style.PaddingX(10), style.Gap(8),
		style.Align(style.Center), style.Background(style.Palette.Surface))
	bar.Children(func() {
		sidebar := gui.Button("侧栏").Key("client-toggle-sidebar").Label("切换侧栏").Style(style.Height(32)).
			Selected(func() bool { return !state.Get().pane.hideSidebar }).OnClick(func() {
			v.sidebarHidden = !v.sidebarHidden
			v.invalidate()
		})
		gui.DynamicOn(func() NavigationID {
			pane := state.Get().pane
			if pane.tab == playerTab {
				return pane.navigation
			}
			return NavigationID{}
		}, func(id NavigationID) {
			if id != (NavigationID{}) {
				gui.Button("返回").Key("client-back").Style(style.Height(32)).Disabled(func() bool { return state.Get().backDisabled }).OnClick(func() {
					if v.matches(id) && v.Leave != nil {
						v.Leave(id)
						v.invalidate()
					}
				})
			}
		})
		disabled := func() bool { return state.Get().inputDisabled }
		input := gui.TextInput(v.query).Placeholder(toolbarLabel).MaxLength(2048)
		input.Key("client-search-text").Label(toolbarLabel).Disabled(disabled).Style(style.Grow(1), style.MinWidth(120), style.Height(34))
		gui.Shortcut(gui.Super, gui.KeyF, func() {
			if !disabled() {
				input.Focus()
			}
		})
		gui.Watch(state.Get, func(frame, _ clientPresentation) {
			if v.focusField && !frame.inputDisabled {
				v.focusField = false
				input.AutoFocus()
			}
			if v.focusRoute && frame.pane.hideSidebar {
				v.focusRoute = false
				sidebar.AutoFocus()
			}
		})
		submitSearch := func() {
			if disabled() || v.Catalog == nil || !v.Catalog.AcceptsInput() {
				return
			}
			query, err := catalog.ValidateQuery(v.query.Peek())
			if err == nil {
				err = v.Catalog.Search(query)
			}
			if err == nil {
				v.browse(catalogTab)
				input.Focus()
			}
			v.navigationError = contentCode(err)
			v.invalidate()
		}
		input.OnSubmit(submitSearch)
		gui.Button("搜索").Key("client-search-submit").Style(style.Height(32)).Disabled(disabled).OnClick(submitSearch)
		gui.Button("打开链接或编号").Key("client-open-submit").Style(style.Height(32)).Disabled(disabled).OnClick(func() {
			if disabled() || v.Catalog == nil || !v.Catalog.AcceptsInput() {
				return
			}
			entry, err := catalog.ParseEntry(v.query.Peek())
			if err == nil {
				v.openFromField = true
				err = v.Catalog.Open(entry)
				v.openFromField = false
			}
			v.navigationError = contentCode(err)
			v.invalidate()
		})
		gui.Button(func() string { return "账号 · " + accountLabel(state.Get().ClientStatus) }).
			Key("client-account").Label("账号").Style(style.Height(32)).Selected(func() bool { return state.Get().pane.tab == accountTab }).OnClick(func() {
			if v.tab == accountTab {
				v.DismissAccount()
			} else {
				v.temporary(AccountPane)
			}
			v.invalidate()
		})
	})
	return bar
}

func (v *Client) sidebar(pane clientPane, height float32) (gui.Element, float32) {
	if pane.hideSidebar {
		return gui.Element{}, 0
	}
	const width = 168
	palette := style.Palette
	sidebar := gui.Column().Key("client-sidebar").Style(style.Width(width), style.Height(height), style.Padding(12), style.Gap(5), style.Background(palette.Surface))
	sidebar.Children(func() {
		section := func(key, label string) {
			gui.Text(label).Key(key).Style(style.FontSize(12), style.Padding(5, 6), style.TextColor(palette.TextMuted))
		}
		item := func(key, label string, tab clientRoute, action func()) {
			selected := tab == pane.tab
			button := gui.ButtonBase().Key(key).Style(style.Size(width-24, 32), style.PaddingX(8), style.Radius(6), style.Justify(style.Start)).
				Role(gui.RoleTab).Label(label).Selected(selected).Disabled(pane.closing && tab != historyTab)
			color := palette.Text
			if selected {
				button.Style(style.Background(palette.Accent))
				color = palette.AccentText
			} else {
				button.Style(style.Background(palette.Surface), style.Hover(style.Background(palette.SurfaceHover)))
			}
			button.Children(func() { gui.Text(label).Style(style.TextColor(color), style.FontSize(13)) })
			if selected && v.focusRoute {
				v.focusRoute = false
				button.AutoFocus()
			}
			button.OnClick(func() {
				action()
				v.invalidate()
			})
		}
		section("client-browse-group", "浏览")
		if pane.recommendations {
			item("client-recommendations", "推荐", feedTab, func() { v.browse(feedTab) })
		}
		item("client-catalog", "发现", catalogTab, v.ShowCatalog)
		gui.Box().Style(style.Height(8))
		section("client-library-group", "我的")
		item("client-history", "历史", historyTab, func() { v.temporary(HistoryPane) })
	})
	return sidebar, width
}

func (v *Client) renderHistory(context *gui.Context, width, height float32, closing bool) {
	const header = 48
	id := v.navigation
	if !v.matches(id) || v.player == nil {
		v.History.Render(context, width, height, closing)
		return
	}
	gui.Column().Key("client-history-visit").Style(style.Width(width), style.Height(height)).Children(func() {
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(12), style.Align(style.Center)).Children(func() {
			gui.Button("返回播放器").Key("client-return-player").Style(style.Height(32)).Disabled(closing).OnClick(func() {
				if v.matches(id) {
					v.show(playerTab)
				}
			})
		})
		v.History.Render(context, width, max(height-header, 1), closing)
	})
}
