package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
)

const toolbarLabel = "搜索视频或粘贴链接"

// ToolbarHeight also determines the center of the macOS window controls.
const ToolbarHeight = 60

func sidebarWidth(pane clientPane, width float32) float32 {
	if pane.hideSidebar || pane.tab == playerTab && !pane.playerSidebar {
		return 0
	}
	if width >= 1000 {
		return 206
	}
	return 168
}

func sidebarMaterial(c *gui.Context) style.Attr {
	vibrancy := c.Vibrancy()
	return style.Dynamic(func() style.Attr {
		if vibrancy.Get() {
			return style.Background(railTint.Alpha(.53))
		}
		return style.Background(railTint)
	})
}

func (v *Client) toolbar() gui.Element {
	state := v.presentation
	c := gui.Current()
	bar := gui.Row().Key("client-toolbar").Role(gui.RoleGroup).Label("视频工具栏").Style(style.Width(style.Fill), style.Height(ToolbarHeight), style.Align(style.Center)).DragWindow()
	bar.Children(func() {
		var sidebar gui.Element
		gui.Box().Style(sidebarMaterial(c), style.Height(ToolbarHeight), style.Align(style.Start), style.Justify(style.Center), style.Dynamic(func() style.Attr {
			inset := style.PaddingLeft(c.TitleBar().Get().Left + 8)
			w := sidebarWidth(state.Get().pane, c.Size().Get().Width)
			if w == 0 {
				return style.Of(inset, style.Width(c.TitleBar().Get().Left+52), style.Background(style.Palette.Background))
			}
			return style.Of(inset, style.Width(w))
		})).Children(func() {
			sidebar = iconButton("client-toggle-sidebar", "切换侧栏", panelIcon).AccessSelected(func() bool { return sidebarWidth(state.Get().pane, c.Size().Get().Width) > 0 }).OnClick(func() {
				if v.tab == playerTab {
					v.playerSidebar = !v.playerSidebar
				} else {
					v.sidebarHidden = !v.sidebarHidden
				}
				v.invalidate()
			})
		})
		gui.Row().Style(style.Height(ToolbarHeight), style.Grow(1), style.PaddingX(18), style.Gap(8), style.Background(style.Palette.Background), style.Align(style.Center)).Children(func() {
			gui.DynamicOn(func() NavigationID {
				pane := state.Get().pane
				if pane.tab == playerTab {
					return pane.navigation
				}
				return NavigationID{}
			}, func(id NavigationID) {
				if id != (NavigationID{}) {
					iconButton("client-back", "返回", backIcon).Disabled(func() bool { return state.Get().backDisabled }).OnClick(func() { v.leavePlayer(id) })
					gui.Show(func() bool { return !state.Get().pane.playerSidebar }, func() {
						iconButton("client-history", "历史", historyIcon).OnClick(func() { v.temporary(HistoryPane) })
					})
				}
			})
			gui.Text(func() string {
				switch state.Get().pane.tab {
				case feedTab:
					return "为你推荐"
				case historyTab, cloudTab:
					return "历史记录"
				case accountTab:
					return "我的账号"
				case playerTab:
					return ""
				case followingTab, laterTab, favoritesTab:
					return libraryTitle(state.Get().pane.tab)
				default:
					return "搜索视频"
				}
			}).Style(style.FontSize(24), style.FontWeight(style.Bold), style.TextColor(style.Palette.Text))
			gui.Show(func() bool {
				tab := state.Get().pane.tab
				return v.LibraryAction != nil && (tab == historyTab || tab == cloudTab)
			}, v.historySources)
			gui.Box().Style(style.Grow(1))
			gui.Show(func() bool { return state.Get().watchTitle != "" && c.Size().Get().Width >= 1000 }, func() {
				gui.Icon(tvMark).Style(style.Size(24), style.TextColor(brand))
				gui.Text(func() string { return state.Get().watchTitle }).Style(style.SingleLine(true),
					style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text),
					style.Dynamic(func() style.Attr { return style.MaxWidth(c.Size().Get().Width - 825) }))
				gui.Box().Style(style.Grow(1))
			})
			disabled := func() bool { return state.Get().inputDisabled }
			input := gui.TextInput(v.query).Placeholder(toolbarLabel).MaxLength(2048)
			input.Key("client-search-text").Label(toolbarLabel).Disabled(disabled).Style(style.Width(255), style.MinWidth(145),
				style.Radius(17), style.Background(style.Palette.Surface), style.FontSize(13), style.Height(34))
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
				entry, query, err := catalog.ParseSearchInput(v.query.Peek())
				if err == nil && entry.ID != "" {
					v.openFromField = true
					err = v.Catalog.Open(entry)
					v.openFromField = false
				} else if err == nil {
					err = v.Catalog.Search(query)
					if err == nil {
						v.browse(catalogTab)
						input.Focus()
					}
				}
				v.navigationError = contentCode(err)
				v.invalidate()
			}
			input.OnSubmit(submitSearch)
			iconButton("client-search-submit", "搜索", searchIcon).Disabled(disabled).OnClick(submitSearch)
			gui.Show(func() bool {
				pane := state.Get().pane
				return pane.tab == playerTab && !pane.playerSidebar || pane.hideSidebar
			}, func() { v.accountButton(true) })
		})
	})
	return bar
}

func (v *Client) historySources() {
	gui.Row().Label("历史记录来源").Style(style.Padding(3), style.Background(style.Palette.Surface), style.Radius(17)).Children(func() {
		for _, source := range []struct {
			key, label string
			tab        clientRoute
		}{{"history-device", "本机", historyTab}, {"client-cloud", "B 站", cloudTab}} {
			selected := func() bool { return v.presentation.Get().pane.tab == source.tab }
			button := gui.ButtonBase().Key(source.key).Label(source.label).Role(gui.RoleTab).AccessSelected(selected).
				Disabled(func() bool { return v.presentation.Get().Closing }).Style(style.Size(54, 28), style.Radius(14),
				style.Align(style.Center), style.Justify(style.Center), style.Dynamic(func() style.Attr {
					if selected() {
						return style.Background(style.Palette.Background)
					}
					return style.Hover(style.Background(style.Palette.SurfaceHover))
				}))
			button.Children(func() { gui.Text(source.label).Style(style.FontSize(13), style.TextColor(style.Palette.Text)) })
			button.OnClick(func() { v.show(source.tab) })
		}
	})
}

func (v *Client) leavePlayer(id NavigationID) {
	if v.matches(id) && v.tab == playerTab && v.Leave != nil && !v.snapshot().backDisabled {
		if v.PreviousVideo != nil && v.PreviousVideo(id) {
			return
		}
		v.Leave(id)
		v.invalidate()
	}
}

func (v *Client) accountButton(compact bool) {
	state := v.presentation
	label := func() string { return "账号 · " + accountLabel(state.Get().ClientStatus) }
	button := gui.ButtonBase().Key("client-account").Label("账号").Tooltip(label).
		AccessSelected(func() bool { return state.Get().pane.tab == accountTab }).Style(style.Height(36), style.PaddingX(8),
		style.Gap(9), style.Align(style.Center), style.Radius(12), style.Hover(style.Background(style.Palette.SurfaceHover)))
	button.Children(func() {
		gui.Icon(accountIcon).Style(style.Size(19), style.TextColor(secondaryInk))
		if !compact {
			gui.Text(label).Style(style.FontSize(13), style.TextColor(style.Palette.Text))
		}
	})
	button.OnClick(func() {
		if v.tab == accountTab {
			v.DismissAccount()
		} else {
			v.temporary(AccountPane)
		}
		v.invalidate()
	})
}

func (v *Client) sidebar(pane clientPane, height float32) (gui.Element, float32) {
	c := gui.Current()
	width := sidebarWidth(pane, c.Size().Peek().Width)
	if width == 0 {
		return gui.Element{}, 0
	}
	sidebar := gui.Column().Key("client-sidebar").Style(style.Width(width), style.Height(height), style.Padding(9, 10, 15, 10), style.Gap(4), sidebarMaterial(c))
	sidebar.Children(func() {
		gui.Row().Style(style.Height(54), style.Padding(0, 10, 16, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			gui.Icon(tvMark).Style(style.Size(30), style.TextColor(brand))
			gui.Text("bilibili").Style(style.FontSize(25), style.FontWeight(850), style.TextColor(brand))
		})
		item := func(key, label string, icon *gui.SVG, tab clientRoute, action func()) {
			selected := tab == pane.tab || tab == historyTab && pane.tab == cloudTab
			button := gui.ButtonBase().Key(key).Role(gui.RoleTab).Label(label).AccessSelected(selected).
				Disabled(pane.closing && tab != historyTab).Style(style.Size(width-20, 37), style.PaddingX(12),
				style.Radius(10), style.Justify(style.Start), style.Align(style.Center), style.Gap(10))
			color, iconColor := style.Palette.Text, style.Palette.Text
			if selected {
				button.Style(style.Background(style.LightDark(style.RGBA(255, 255, 255, .89), style.RGBA(255, 255, 255, .1))))
				color, iconColor = selectedInk, brand
			} else {
				button.Style(controls.BrowseInteraction)
			}
			button.Children(func() {
				gui.Icon(icon).Style(style.Size(18), style.TextColor(iconColor))
				gui.Text(label).Style(style.FontSize(14), style.FontWeight(550), style.TextColor(color))
			})
			if selected && v.focusRoute {
				v.focusRoute = false
				button.AutoFocus()
			}
			button.OnClick(func() { action(); v.invalidate() })
		}
		if pane.recommendations {
			item("client-recommendations", "推荐", homeIcon, feedTab, func() { v.browse(feedTab) })
		}
		item("client-catalog", "视频搜索", compassIcon, catalogTab, v.ShowCatalog)
		if v.LibraryAction != nil {
			item("client-following", libraryTitle(followingTab), followingIcon, followingTab, func() { v.browse(followingTab) })
		}
		gui.Text("我的").Style(style.FontSize(12), style.Padding(20, 12, 6, 12), style.TextColor(secondaryInk))
		item("client-history", "历史", historyIcon, historyTab, func() {
			if v.tab != cloudTab || pane.closing {
				v.temporary(HistoryPane)
			}
		})
		if v.LibraryAction != nil {
			item("client-later", libraryTitle(laterTab), laterIcon, laterTab, func() { v.browse(laterTab) })
			item("client-favorites", libraryTitle(favoritesTab), favoriteIcon, favoritesTab, func() { v.browse(favoritesTab) })
		}
		gui.Box().Style(style.Grow(1))
		gui.Divider()
		v.accountButton(false)
	})
	return sidebar, width
}

func (v *Client) renderHistory(context *gui.Context, pane clientPane, width, height float32) {
	const header = 48
	render := func(h float32) {
		if pane.tab == cloudTab {
			v.renderLibrary(context, width, h, pane.closing)
		} else if pane.history != nil {
			pane.history.Render(context, width, h, pane.closing)
		} else {
			clientPlaceholder(width, h, "历史记录面板暂不可用。")
		}
	}
	id := pane.navigation
	if !v.matches(id) || pane.player == nil {
		render(height)
		return
	}
	gui.Column().Key("client-history-visit").Style(style.Width(width), style.Height(height)).Children(func() {
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(12), style.Align(style.Center)).Children(func() {
			gui.Button("返回播放器").Key("client-return-player").Style(style.Height(32)).Disabled(pane.closing).OnClick(func() {
				if v.matches(id) {
					v.show(playerTab)
				}
			})
		})
		render(max(height-header, 1))
	})
}
