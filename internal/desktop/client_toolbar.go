package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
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
		if vibrancy.Get() && !c.Preferences().ReduceTransparency && !c.Preferences().HighContrast {
			return style.Background(railTint.Alpha(.40))
		}
		return style.Background(railTint)
	})
}

func (v *Client) toolbar() gui.Element {
	const buttonGap = 8
	state := v.presentation
	c := gui.Current()
	bar := gui.Row().Key("client-toolbar").Role(gui.RoleGroup).Label("视频工具栏").Style(style.Width(style.Fill), style.Height(ToolbarHeight), style.Align(style.Center)).DragWindow()
	bar.Children(func() {
		var sidebar gui.Element
		gui.Box().Style(sidebarMaterial(c), style.Height(ToolbarHeight), style.Align(style.Start), style.Justify(style.Center), style.Dynamic(func() style.Attr {
			inset := style.PaddingLeft(max(18, c.TitleBar().Get().Left+12))
			w := sidebarWidth(state.Get().pane, c.Size().Get().Width)
			if w == 0 {
				return style.Of(inset, style.Background(style.Palette.Background))
			}
			return style.Of(inset, style.Width(w))
		})).Children(func() {
			sidebar = iconButton("client-toggle-sidebar", "切换侧栏", panelIcon).AccessSelected(func() bool { return sidebarWidth(state.Get().pane, c.Size().Get().Width) > 0 }).OnClick(v.toggleSidebar)
		})
		gui.Row().Style(style.Height(ToolbarHeight), style.Grow(1), style.PaddingRight(18), style.Gap(buttonGap), style.Background(style.Palette.Background), style.Align(style.Center), style.Dynamic(func() style.Attr {
			pane := state.Get().pane
			if pane.tab == playerTab && !pane.playerSidebar {
				return style.PaddingLeft(buttonGap)
			}
			return style.PaddingLeft(18)
		})).Children(func() {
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
			}).Style(controls.PageTitle)
			gui.Show(func() bool {
				tab := state.Get().pane.tab
				return v.LibraryAction != nil && (tab == historyTab || tab == cloudTab)
			}, v.historySources)
			gui.Box().Style(style.Grow(1))
			gui.Show(func() bool { return state.Get().pane.tab == feedTab }, func() {
				gui.DynamicOn(func() bool {
					w := c.Size().Get().Width
					return w-sidebarWidth(clientPane{}, w) < 864
				}, func(compact bool) {
					gui.DynamicOn(func() bool { return state.Get().Closing }, func(closing bool) {
						gui.DynamicOn(v.feed.frame.Get, func(frame feedPresentation) {
							if frame.loading() && frame.phase != catalog.RecommendationEmpty {
								controls.LoadingLabel(frame.status)
								return
							}
							if frame.hasVideos || frame.filter != 0 {
								v.feed.filters(frame, closing, compact)
							}
							if frame.live && frame.eligible {
								v.feed.controls(frame, closing)
							}
						})
					})
				})
			})
			gui.Show(func() bool { return state.Get().watchTitle != "" && c.Size().Get().Width >= 1000 }, func() {
				gui.Icon(tvMark).Style(style.Size(24), style.TextColor(brand))
				gui.Text(func() string { return state.Get().watchTitle }).TooltipTruncated().Style(style.SingleLine(true),
					style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text),
					style.Dynamic(func() style.Attr { return style.MaxWidth(c.Size().Get().Width - 825) }))
				gui.Box().Style(style.Grow(1))
			})
			gui.DynamicOn(func() uint64 { return state.Get().scope }, func(uint64) { v.searchBox(sidebar) })
			gui.Show(func() bool {
				pane := state.Get().pane
				return pane.tab == playerTab && !pane.playerSidebar || pane.hideSidebar
			}, func() { v.accountButton(true) })
		})
	})
	return bar
}

func (v *Client) historySources() {
	controls.ToolbarGroup().Label("历史记录来源").Children(func() {
		for _, source := range []struct {
			key, label string
			tab        clientRoute
		}{{"history-device", "本机", historyTab}, {"client-cloud", "B 站", cloudTab}} {
			selected := func() bool { return v.presentation.Get().pane.tab == source.tab }
			button := gui.ButtonBase().Key(source.key).Label(source.label).Role(gui.RoleTab).AccessSelected(selected).
				Disabled(func() bool { return v.presentation.Get().Closing }).Style(style.Size(54, 28), controls.Segment(selected))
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
	label := func() string {
		s := state.Get()
		if s.Profile.Name != "" {
			return s.Profile.Name + " · " + accountLabel(s.ClientStatus)
		}
		return "账号 · " + accountLabel(s.ClientStatus)
	}
	button := gui.ButtonBase().Key("client-account").Label("账号").Tooltip(label).AccessSelected(func() bool { return state.Get().pane.tab == accountTab }).Style(style.Height(36), style.PaddingX(5), style.Gap(9), style.Align(style.Center), style.Radius(12), controls.BrowseInteraction)
	if !compact {
		button.Style(style.Width(style.Fill), style.Height(46), style.Justify(style.Start))
	}
	button.Children(func() {
		gui.DynamicOn(func() AccountProfile { return state.Get().Profile }, func(profile AccountProfile) {
			if profile.Name == "" {
				gui.Icon(accountIcon).Style(style.Size(23), style.TextColor(secondaryInk))
			} else {
				creatorAvatar(profile.Covers, profile.AvatarID, profile.Name, 26)
			}
			if compact {
				return
			}
			gui.Column().Style(style.Width(0), style.Grow(1), style.Gap(2)).Children(func() {
				gui.Text(func() string {
					if profile.Name != "" {
						return profile.Name
					}
					if state.Get().AccountPhase == account.SignedOut {
						return "点击登录"
					}
					return "我的账号"
				}).Style(style.SingleLine(true), style.Width(style.Fill), style.FontSize(13), style.FontWeight(style.Medium), style.TextColor(style.Palette.Text)).TooltipTruncated()
				gui.Text(func() string {
					if profile.Name != "" {
						return accountLabel(state.Get().ClientStatus)
					}
					return label()
				}).Style(controls.Caption)
			})
			gui.Icon(forwardIcon).Style(style.Size(12), style.TextColor(secondaryInk))
		})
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
	sidebar := gui.Column().Key("client-sidebar").Style(controls.Fade, style.Width(width), style.Height(height), style.Padding(5, 10, 8, 10), style.Gap(2), sidebarMaterial(c))
	sidebar.Children(func() {
		item := func(key, label string, icon *gui.SVG, tab clientRoute, action func()) {
			selected := tab == pane.tab || tab == historyTab && pane.tab == cloudTab
			button := gui.ButtonBase().Key(key).Role(gui.RoleTab).Label(label).AccessSelected(selected).
				Disabled(pane.closing && tab != historyTab).Style(style.Size(width-20, 32), style.PaddingX(12),
				style.Radius(9), style.Justify(style.Start), style.Align(style.Center), style.Gap(10))
			weight := style.Regular
			if selected {
				button.Style(style.Background(style.LightDark(style.RGBA(0, 0, 0, .065), style.RGBA(255, 255, 255, .14))))
				weight = style.Semibold
			} else {
				button.Style(controls.BrowseInteraction)
			}
			button.Children(func() {
				gui.Icon(icon).Style(style.Size(17), style.TextColor(brand))
				gui.Text(label).Style(style.FontSize(13.5), style.FontWeight(weight), style.TextColor(style.Palette.Text))
			})
			if selected && v.focusRoute {
				v.focusRoute = false
				button.AutoFocus()
			}
			button.OnClick(func() { action(); v.invalidate() })
		}
		if pane.recommendations {
			item("client-recommendations", "推荐", tvMark, feedTab, func() { v.browse(feedTab) })
		}
		item("client-catalog", "视频搜索", searchIcon, catalogTab, func() {
			v.ShowCatalog()
			if v.tab == catalogTab {
				// The click and the replacement sidebar both restore focus during layout.
				v.focusField = true
			}
		})
		if v.LibraryAction != nil {
			item("client-following", libraryTitle(followingTab), followingIcon, followingTab, func() { v.browse(followingTab) })
		}
		gui.Text("我的").Style(style.FontSize(12), style.Padding(16, 12, 4, 12), style.TextColor(secondaryInk))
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
			pane.history.Wake = v.Wake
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
