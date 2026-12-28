package desktop

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/design/basic"
	catalogview "my-bilibili/internal/desktop/pages/catalog"
)

func (v *Client) editQuery(query string) {
	if v.tab != catalogTab || !v.CommandState(Search).Enabled {
		return
	}
	if v.query.Peek() != query {
		v.searchInput.ReplaceText(0, math.MaxInt, query)
	}
	v.selectQuery()
}

func (v *Client) selectQuery() {
	v.searchInput.Focus()
	v.searchInput.SetTextSelection(0, math.MaxInt)
}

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
	input := basic.SearchField(v.query, basic.SearchOptions{
		Key: "client-search", Label: toolbarLabel, Disabled: disabled,
		Suggestions: func(typed string) []string {
			all := slices.Clone(v.recent.Get())
			for _, q := range catalogview.Suggestions {
				if !slices.Contains(all, q) {
					all = append(all, q)
				}
			}
			if typed == "" {
				return all
			}
			return slices.DeleteFunc(all, func(s string) bool {
				return s == typed || !strings.Contains(strings.ToLower(s), strings.ToLower(typed))
			})
		},
		Width: func() float32 {
			w := c.Size().Get().Width
			pane := state.Get().pane
			if pane.tab == playerTab && pane.playerSidebar && w >= 1000 {
				return 200
			}
			if w-sidebarWidth(clientPane{}, w) < 864 {
				return 184
			}
			return 238
		},
		Submit: v.submitSearch,
		Escape: func() { v.contentFocus.Focus(gui.FocusOptions{PreventScroll: true}) },
		ContextMenu: func(m *gui.Menu) {
			m.Item("清除最近搜索").Disabled(len(v.recent.Peek()) == 0).OnClick(func() { v.recent.Set(nil) })
		},
	})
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
}

func (v *Client) recentSearches(compact bool) {
	gui.Show(func() bool { return len(v.recent.Get()) > 0 }, func() {
		if compact {
			scope := v.scope
			basic.Menu(basic.IconButton("search-recent", "最近搜索", basic.HistoryIcon), nil, func(m *gui.Menu) {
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
			})
			return
		}
		gui.Row().Style(style.Width(style.Fill), style.Justify(style.Center), style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
			basic.Text("最近搜索").Style(basic.Caption)
			gui.For(v.recent.Get, func(q string) string { return q }, func(q string) {
				b := basic.Action(basic.Chip).Label(q).Tooltip(q)
				b.Children(func() {
					basic.Text(q).Style(style.MaxWidth(110), style.SingleLine(true), basic.Body)
				})
				b.OnClick(func() { v.query.Set(q); v.submitSearch() })
			})
			basic.Button("清除最近搜索", basic.SecondaryAction).Key("clear-recent").OnClick(func() { v.recent.Set(nil) })
		})
	})
}
