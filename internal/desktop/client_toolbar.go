package desktop

import (
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

const toolbarLabel = "搜索视频或粘贴链接"

func (v *Client) toolbar(c *gui.Context, s ClientStatus, width float32) bool {
	bar := gui.Row(c.Key("client-toolbar")).Role(gui.RoleGroup).Label("视频工具栏").Width(width).Height(52).PaddingX(10).Gap(8).
		AlignItems(gui.Center).Background(c.Theme().Surface)
	bar.Children(func() {
		sidebar := gui.Button(c.Key("client-toggle-sidebar"), "侧栏").Label("切换侧栏").Height(32).AccessSelected(!v.sidebarHidden)
		if sidebar.Clicked() {
			v.sidebarHidden = !v.sidebarHidden
			c.Invalidate()
		}
		if v.sidebarHidden && v.focusRoute {
			sidebar.Focus()
			v.focusRoute = false
		}
		id := v.navigation
		if v.tab == playerTab && gui.Button(c.Key("client-back"), "返回").Height(32).
			Disabled(s.Closing || v.Leave == nil || id == (NavigationID{})).Clicked() && v.matches(id) {
			v.Leave(id)
			c.Invalidate()
		}
		disabled := s.Closing || v.Catalog == nil || !v.Catalog.AcceptsInput()
		input := gui.TextInput(c.Key("client-search-text"), &v.query).Grow(1).MinWidth(120).Height(34).
			Label(toolbarLabel).Placeholder(toolbarLabel).MaxLength(2048).Disabled(disabled)
		if (v.focusField || c.Shortcut(gui.Super, gui.KeyF)) && !disabled {
			v.focusField = false
			input.Focus()
			c.Invalidate()
		}
		search := gui.Button(c.Key("client-search-submit"), "搜索").Height(32).Disabled(disabled)
		open := gui.Button(c.Key("client-open-submit"), "打开链接或编号").Height(32).Disabled(disabled)
		submitSearch := func() {
			if disabled {
				return
			}
			query, err := catalog.ValidateQuery(v.query)
			if err == nil {
				err = v.Catalog.Search(query)
			}
			if err == nil {
				v.browse(catalogTab)
				v.focusField = true
			}
			v.navigationError = contentCode(err)
			c.Invalidate()
		}
		input.OnSubmit(submitSearch)
		search.OnClick(submitSearch)
		open.OnClick(func() {
			if disabled {
				return
			}
			entry, err := catalog.ParseEntry(v.query)
			if err == nil {
				v.openFromField = true
				err = v.Catalog.Open(entry)
				v.openFromField = false
			}
			v.navigationError = contentCode(err)
			c.Invalidate()
		})
		if gui.Button(c.Key("client-account"), "账号 · "+accountLabel(s)).Label("账号").Height(32).
			AccessSelected(v.tab == accountTab).Clicked() {
			if v.tab == accountTab {
				v.DismissAccount()
			} else {
				v.temporary(AccountPane)
			}
			c.Invalidate()
		}
	})
	return bar.FocusWithin()
}

func (v *Client) sidebar(c *gui.Context, s ClientStatus, height float32) (float32, bool) {
	if v.sidebarHidden {
		return 0, false
	}
	const width = 168
	theme := c.Theme()
	sidebar := gui.Column(c.Key("client-sidebar")).Size(width, height).Padding(12).Gap(5).Background(theme.Surface)
	sidebar.Children(func() {
		section := func(key, label string) {
			gui.Text(c.Key(key), label).FontSize(12).Padding(5, 6).TextColor(theme.TextMuted)
		}
		item := func(key, label string, tab clientRoute, action func()) {
			selected := tab == v.tab
			button := gui.ButtonBase(c.Key(key)).Width(width - 24).Height(32).PaddingX(8).Radius(6).
				Justify(gui.Start).Role(gui.RoleTab).Label(label).AccessSelected(selected).Disabled(s.Closing && tab != historyTab)
			background, color := theme.Surface, theme.Text
			switch {
			case selected:
				background, color = theme.Accent, theme.AccentText
			case button.Hovered():
				background = theme.SurfaceHover
			}
			button.Background(background).Children(func() { gui.Text(c, label).TextColor(color).FontSize(13) })
			if selected && v.focusRoute {
				v.focusRoute = false
				button.Focus()
			}
			if button.Clicked() {
				action()
				c.Invalidate()
			}
		}
		section("client-browse-group", "浏览")
		if len(v.feed.cards) > 0 {
			item("client-recommendations", "推荐", feedTab, func() { v.browse(feedTab) })
		}
		item("client-catalog", "发现", catalogTab, v.ShowCatalog)
		gui.Box(c).Height(8)
		section("client-library-group", "我的")
		item("client-history", "历史", historyTab, func() { v.temporary(HistoryPane) })
	})
	return width, sidebar.FocusWithin()
}

func (v *Client) renderHistory(c *gui.Context, width, height float32, closing bool) {
	const header = 48
	id := v.navigation
	if !v.matches(id) || v.player == nil {
		v.History.Render(c, width, height, closing)
		return
	}
	gui.Column(c.Key("client-history-visit")).Size(width, height).Children(func() {
		gui.Row(c).Width(width).Height(header).PaddingX(12).AlignItems(gui.Center).Children(func() {
			if gui.Button(c.Key("client-return-player"), "返回播放器").Height(32).Disabled(closing).Clicked() && v.matches(id) {
				v.show(playerTab)
				c.Invalidate()
			}
		})
		if v.tab == historyTab {
			v.History.Render(c, width, max(height-header, 1), closing)
		}
	})
}
