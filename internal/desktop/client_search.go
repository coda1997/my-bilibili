package desktop

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	catalogview "my-bilibili/internal/desktop/catalog"
	"my-bilibili/internal/desktop/controls"
)

// Only remember submitted keywords in the current account scope. Opening a
// pasted video link must never add its URL to the suggestion list.
func (v *Client) rememberSearch(query string) {
	recent := slices.DeleteFunc(slices.Clone(v.recent.Peek()), func(q string) bool { return q == query })
	v.recent.Set(append([]string{query}, recent[:min(4, len(recent))]...))
}

func (v *Client) submitSearch() {
	if v.status().Closing || v.Catalog == nil || !v.Catalog.AcceptsInput() {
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
			v.rememberSearch(query)
			v.browse(catalogTab)
		}
	}
	navigationToast(err)
	v.invalidate()
}

func (v *Client) searchBox(sidebar gui.Element) {
	c := gui.Current()
	state := v.presentation
	disabled := func() bool { return state.Get().inputDisabled }
	box := gui.Row().Style(style.Height(34), style.Radius(17), style.Align(style.Center), style.Shrink(0))
	box.Children(func() {
		combo := gui.ComboboxBase(v.query)
		suggestions := func() []string {
			all := slices.Clone(v.recent.Get())
			for _, q := range catalogview.Suggestions {
				if !slices.Contains(all, q) {
					all = append(all, q)
				}
			}
			typed := strings.TrimSpace(combo.Filter())
			if typed == "" {
				return all
			}
			matches := slices.DeleteFunc(all, func(s string) bool {
				return s == typed || !strings.Contains(strings.ToLower(s), strings.ToLower(typed))
			})
			if len(matches) == 0 {
				return nil
			}
			// Enter must still submit exactly what was typed until an alternative is selected.
			return append([]string{typed}, matches...)
		}
		input := combo.Input.Placeholder(toolbarLabel).MaxLength(2048)
		input.AutoComplete(gui.AutoCompleteList)
		combo.Popup(func(panel gui.Element) {
			panel.Style(controls.Panel, style.Padding(5), style.Gap(2), style.Shadow(style.BoxShadow{Y: 5, Blur: 18, Color: style.RGBA(0, 0, 0, .15)}))
			gui.For(suggestions, func(s string) string { return s }, func(q string) {
				option := combo.Item(q).Label(q).Tooltip(q).Style(style.Height(30), style.Radius(10), style.Align(style.Center), style.PaddingX(9), style.Checked(style.Background(controls.Selection)))
				option.Children(func() {
					gui.Text(q).Style(style.SingleLine(true), style.MaxWidth(148), style.FontSize(13), style.TextColor(style.Palette.Text))
				})
				option.OnClick(v.submitSearch)
			})
		})
		input.FocusRing(true).Key("client-search-text").Label(toolbarLabel).Disabled(disabled).Style(gui.Animate(&gui.Transition{Width: true, Animation: gui.Animation{Duration: 130 * time.Millisecond}}), style.Radius(17), style.Height(34), style.FontSize(13), style.Background(style.Palette.Surface), style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.PaddingX(32), style.Dynamic(func() style.Attr {
			w := c.Size().Get().Width
			pane := state.Get().pane
			free := w - sidebarWidth(clientPane{}, w)
			width := float32(238)
			if free < 864 {
				width = 184
			} else if input.Focused() {
				width = min(310, free-634)
			}
			if pane.tab == playerTab && pane.playerSidebar && w >= 1000 {
				width = 200
			}
			return style.Width(width)
		}))
		v.searchInput = input
		gui.OnCleanup(func() {
			if v.searchInput == input {
				v.searchInput = nil
			}
		})
		gui.Shortcut(gui.Super, gui.KeyF, func() { v.Perform(Search) })
		gui.Watch(state.Get, func(frame, _ clientPresentation) {
			if v.focusRoute && frame.pane.hideSidebar {
				v.focusRoute = false
				sidebar.AutoFocus()
			}
		})
		input.OnSubmit(func() { combo.Close(); v.submitSearch() })
		input.OnTextKey(func(key gui.TextKey) bool {
			if key.Key != gui.KeyEscape || key.Mods != 0 {
				return false
			}
			v.contentFocus.Focus(gui.FocusOptions{PreventScroll: true})
			return true
		})
		iconButton("client-search-submit", "搜索", searchIcon).Style(style.Position(style.Absolute), style.Left(1), style.Top(2), style.Size(30)).Disabled(disabled).OnClick(v.submitSearch)
		gui.Show(func() bool { return v.query.Get() != "" }, func() {
			iconButton("client-search-clear", "清除输入", dismissToastIcon).Style(style.Position(style.Absolute), style.Right(2), style.Top(3), style.Size(28)).Disabled(disabled).OnClick(func() { v.query.Set(""); input.Focus() })
		})
	})
	box.ContextMenu(func(m *gui.Menu) {
		m.Item("清除最近搜索").Disabled(len(v.recent.Peek()) == 0).OnClick(func() { v.recent.Set(nil) })
	})
}

func (v *Client) searchAuthor(images catalogview.CoverRenderer, video catalog.Summary, width float32) {
	renderer, _ := images.(cardRenderer)
	creatorAction(video.Creator, video.CreatorID, v.OpenCreator, false, func() {
		gui.Row().Style(style.Align(style.Center), style.Gap(7), style.Height(28)).Children(func() {
			creatorAvatar(renderer, video.AvatarID, video.Creator, 24)
			gui.Text(video.Creator).Style(style.MaxWidth(max(1, width-32)), style.SingleLine(true), controls.Caption).TooltipTruncated()
		})
	})
}

func (v *Client) recentSearches(compact bool) {
	gui.Show(func() bool { return len(v.recent.Get()) > 0 }, func() {
		if compact {
			scope := v.scope
			iconButton("search-recent", "最近搜索", historyIcon).PopoverMenuButton(func(m *gui.Menu) {
				for _, q := range v.recent.Peek() {
					m.Item(q).OnClick(func() {
						if scope == v.scope {
							v.query.Set(q)
							v.submitSearch()
						}
					})
				}
				m.Separator()
				m.Item("清除最近搜索").OnClick(func() {
					if scope == v.scope {
						v.recent.Set(nil)
					}
				})
			}, gui.PopoverMenuButtonOptions{Panel: controls.Panel})
			return
		}
		gui.Row().Style(style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
			gui.Text("最近搜索").Style(controls.Caption)
			gui.For(v.recent.Get, func(q string) string { return q }, func(q string) {
				b := gui.ButtonBase().Label(q).Tooltip(q).Style(style.Height(30), style.PaddingX(10), style.Radius(15), style.Align(style.Center), controls.BrowseInteraction)
				b.Children(func() {
					gui.Text(q).Style(style.MaxWidth(110), style.SingleLine(true), style.FontSize(13), style.TextColor(style.Palette.Text))
				})
				b.OnClick(func() { v.query.Set(q); v.submitSearch() })
			})
			gui.Button("清除最近搜索").Key("clear-recent").OnClick(func() { v.recent.Set(nil) })
		})
	})
}
