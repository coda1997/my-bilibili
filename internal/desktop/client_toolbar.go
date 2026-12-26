package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/design/basic"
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

func (v *Client) toolbar() gui.Element {
	const buttonGap = basic.ControlGap
	state := v.presentation
	c := gui.Current()
	bar := gui.Row().Key("client-toolbar").Role(gui.RoleGroup).Label("视频工具栏").Style(style.Width(style.Fill), style.Height(ToolbarHeight), style.Align(style.Center)).DragWindow()
	bar.Children(func() {
		var sidebar gui.Element
		gui.Box().Style(basic.SidebarBackground(c), style.Height(ToolbarHeight), style.Align(style.Start), style.Justify(style.Center), style.Dynamic(func() style.Attr {
			inset := style.PaddingLeft(max(18, c.TitleBar().Get().Left+12))
			w := sidebarWidth(state.Get().pane, c.Size().Get().Width)
			if w == 0 {
				return style.Of(inset, basic.ContentBackground)
			}
			return style.Of(inset, style.Width(w))
		})).Children(func() {
			sidebar = basic.IconButton("client-toggle-sidebar", "切换侧栏", basic.PanelIcon).KeepFocus().AccessSelected(func() bool { return sidebarWidth(state.Get().pane, c.Size().Get().Width) > 0 }).OnClick(v.toggleSidebar)
		})
		gui.Row().Style(style.Height(ToolbarHeight), style.Grow(1), style.PaddingRight(18), style.Gap(buttonGap), basic.ContentBackground, style.Align(style.Center), style.Dynamic(func() style.Attr {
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
					basic.IconButton("client-back", "返回", basic.BackIcon).Disabled(func() bool { return state.Get().backDisabled }).OnClick(func() { v.leavePlayer(id) })
					gui.Show(func() bool { return !state.Get().pane.playerSidebar }, func() {
						basic.IconButton("client-history", "历史", basic.HistoryIcon).OnClick(func() { v.temporary(HistoryPane) })
					})
				}
			})
			gui.Show(func() bool { return state.Get().pane.tab == creatorTab }, func() {
				basic.IconButton("creator-back", "返回", basic.BackIcon).Disabled(func() bool {
					return state.Get().Closing || state.Get().Switching
				}).OnClick(v.backCreator)
			})
			basic.Text(func() string {
				switch state.Get().pane.tab {
				case feedTab:
					return "为你推荐"
				case creatorTab:
					return "UP 主空间"
				case historyTab, cloudTab:
					return "历史记录"
				case accountTab:
					return "我的账号"
				case playerTab:
					return ""
				case followingTab, laterTab, favoritesTab:
					return libraryTitle(state.Get().pane.tab)
				default:
					return "搜索视频与 UP 主"
				}
			}).Style(basic.PageTitle)
			gui.Show(func() bool {
				tab := state.Get().pane.tab
				return v.LibraryAction != nil && (tab == historyTab || tab == cloudTab)
			}, v.historySources)
			basic.Spacer()
			gui.Show(func() bool { return state.Get().pane.tab == feedTab }, func() {
				gui.DynamicOn(func() bool {
					w := c.Size().Get().Width
					return w-sidebarWidth(clientPane{}, w) < 864
				}, func(compact bool) {
					gui.DynamicOn(func() bool { return state.Get().Closing }, func(closing bool) {
						v.feed.Toolbar(closing, compact)
					})
				})
			})
			gui.Show(func() bool {
				pane := state.Get().pane
				return pane.tab == playerTab && pane.player != nil && v.watchTitle.Get() != ""
			}, func() {
				basic.Icon(basic.TVMark, 24, basic.BrandInk)
				basic.Text(v.watchTitle.Get).TooltipTruncated().Style(style.SingleLine(true),
					basic.Headline,
					style.Dynamic(func() style.Attr { return style.MaxWidth(max(100, c.Size().Get().Width-700)) }))
				basic.Spacer()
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
	basic.ToolbarGroup().Label("历史记录来源").Children(func() {
		for _, source := range []struct {
			key, label string
			tab        clientRoute
		}{{"history-device", "本机", historyTab}, {"client-cloud", "B 站", cloudTab}} {
			selected := func() bool { return v.presentation.Get().pane.tab == source.tab }
			button := navigation.Tab(source.label, 54, selected).Key(source.key).Disabled(func() bool { return v.presentation.Get().Closing })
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
	button := basic.Action(basic.AccountAction).Key("client-account").Label("账号").Tooltip(label).AccessSelected(func() bool { return state.Get().pane.tab == accountTab })
	gui.Watch(func() clientRoute { return state.Get().pane.tab }, func(tab, _ clientRoute) {
		if v.focusAccount && tab != accountTab && compact == (sidebarWidth(state.Peek().pane, gui.Current().Size().Peek().Width) == 0) {
			v.focusAccount = false
			button.AutoFocus()
		}
	})
	if !compact {
		button.Style(style.Width(style.Fill), style.Height(46), style.Justify(style.Start))
	}
	button.Children(func() {
		gui.DynamicOn(func() AccountProfile { return state.Get().Profile }, func(profile AccountProfile) {
			if profile.Name == "" {
				basic.Icon(basic.AccountIcon, 23, basic.SecondaryInk)
			} else {
				creator.Avatar(profile.Covers, profile.AvatarID, profile.Name, 26)
			}
			if compact {
				return
			}
			gui.Column().Style(style.Width(0), style.Grow(1), style.Gap(2)).Children(func() {
				basic.Text(func() string {
					if profile.Name != "" {
						return profile.Name
					}
					if state.Get().AccountPhase == account.SignedOut {
						return "点击登录"
					}
					return "我的账号"
				}).Style(style.SingleLine(true), style.Width(style.Fill), basic.Emphasis).TooltipTruncated()
				basic.Text(func() string {
					if profile.Name != "" {
						return accountLabel(state.Get().ClientStatus)
					}
					return label()
				}).Style(basic.Caption)
			})
			basic.Icon(basic.ForwardIcon, 12, basic.SecondaryInk)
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

func (v *Client) sidebar(pane clientPane, height float32) {
	c := gui.Current()
	width := sidebarWidth(pane, c.Size().Peek().Width)
	sidebar := gui.Column().Key("client-sidebar").Style(style.Width(width), style.Height(height), style.Padding(5, 10, 8, 10), style.Gap(2))
	sidebar.Children(func() {
		item := func(key, label string, icon *gui.SVG, tab clientRoute, action func()) {
			selected := tab == pane.tab || tab == historyTab && pane.tab == cloudTab
			button := navigation.Destination(key, label, icon, width-20, selected).Disabled(pane.closing && tab != historyTab)
			if selected && v.focusRoute {
				v.focusRoute = false
				button.AutoFocus()
			}
			button.OnClick(func() { action(); v.invalidate() })
		}
		if pane.recommendations {
			item("client-recommendations", "推荐", basic.TVMark, feedTab, func() { v.browse(feedTab) })
		}
		item("client-catalog", "视频搜索", basic.SearchIcon, catalogTab, func() {
			v.ShowCatalog()
			if v.tab == catalogTab {
				// The click and the replacement sidebar both restore focus during layout.
				v.focusField = true
			}
		})
		if v.LibraryAction != nil {
			item("client-following", libraryTitle(followingTab), basic.FollowingIcon, followingTab, func() { v.browse(followingTab) })
		}
		basic.Text("我的").Style(basic.Caption, style.Padding(16, 12, 4, 12), basic.SecondaryInk)
		item("client-history", "历史", basic.HistoryIcon, historyTab, func() {
			if v.tab != cloudTab || pane.closing {
				v.temporary(HistoryPane)
			}
		})
		if v.LibraryAction != nil {
			item("client-later", libraryTitle(laterTab), basic.LaterIcon, laterTab, func() { v.browse(laterTab) })
			item("client-favorites", libraryTitle(favoritesTab), basic.FavoriteIcon, favoritesTab, func() { v.browse(favoritesTab) })
		}
		basic.Spacer()
		v.accountButton(false)
	})
}

func (v *Client) renderHistory(context *gui.Context, pane clientPane, width, height float32) {
	const header = 48
	render := func(h float32) {
		if pane.tab == cloudTab {
			v.renderLibrary(width, h, pane.closing)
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
			basic.Button("返回播放器", basic.SecondaryAction).Key("client-return-player").Disabled(pane.closing).OnClick(func() {
				if v.matches(id) {
					v.show(playerTab)
				}
			})
		})
		render(max(height-header, 1))
	})
}
