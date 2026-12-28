package browse

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/design/basic"
)

type libraryControls struct {
	state  State
	opts   *LibraryOptions
	busy   bool
	dialog *gui.Signal[*libraryDialog]
}

type libraryDialog struct {
	change        catalog.LibraryChange
	title, detail string
}

func (c libraryControls) writeDisabled() bool {
	return c.busy || c.state.Error != catalog.None
}

func (c libraryControls) submit(change catalog.LibraryChange) {
	if !c.writeDisabled() && c.opts.Do(c.state, Action{Change: change}) == nil {
		c.dialog.Set(nil)
	}
}

func (c libraryControls) search(width float32) {
	p := c.state.Page
	value := gui.NewSignal(p.Keyword)
	label := "搜索历史"
	if c.state.Section == catalog.Favorites {
		label = "夹内搜索"
	}
	submit := func() {
		f := p.LibraryFilter
		f.Keyword = strings.TrimSpace(value.Peek())
		c.opts.Do(c.state, Action{Filter: &f})
	}
	field := basic.TextField(value, label).MaxLength(128).OnSubmit(submit)
	field.Key("library-keyword").Style(style.Width(width)).Disabled(c.busy)
	basic.OnFieldEscape(field, func() { value.Set(p.Keyword) })
	basic.IconButton("library-search", label+"并筛选", basic.SearchIcon).Disabled(c.busy).OnClick(submit)
	if p.Keyword != "" {
		basic.IconButton("library-clear-filter", "清除筛选", basic.DismissToastIcon).Disabled(c.busy).OnClick(func() { value.Set(""); submit() })
	}
}

func (c libraryControls) menu(key, title string, disabled bool, build func(*gui.Menu)) {
	open := gui.NewSignal(false)
	c.opts.TrackPopup(open)
	button := basic.Action(basic.Pill).Key(key).Label(title).HasPopup(gui.PopupMenu).Disabled(disabled)
	button.Children(func() {
		basic.Text(title).Style(style.SingleLine(true))
		basic.Icon(basic.DownIcon, 14, basic.SecondaryInk)
	})
	basic.Menu(button, open, build)
}

func (c libraryControls) header(width float32, inline bool) {
	p := c.state.Page
	switch c.state.Section {
	case catalog.CloudHistory:
		if inline {
			c.search(min(210, width-430))
		}
		if p.HistoryStatusError != catalog.None {
			basic.Text("记录状态未知").Style(basic.Secondary).Tooltip(feedback.ContentMessage(p.HistoryStatusError) + " 请刷新重试。")
		} else {
			label, kind := "记录中 · 暂停", catalog.PauseHistory
			if p.HistoryPaused {
				label, kind = "已暂停 · 恢复", catalog.ResumeHistory
			}
			basic.Button(label, basic.SecondaryAction).Key("history-switch").Disabled(c.writeDisabled()).OnClick(func() { c.submit(catalog.LibraryChange{Kind: kind}) })
		}
		basic.Button("清空历史", basic.Destructive).Key("history-clear").Disabled(c.writeDisabled()).OnClick(func() {
			c.dialog.Set(&libraryDialog{change: catalog.LibraryChange{Kind: catalog.ClearHistory}, title: "清空全部云端历史？", detail: "将删除当前账号在所有设备上的全部 B 站历史记录，不限当前搜索结果。此操作无法撤销。"})
		})
	case catalog.WatchLater:
		basic.Button("清除已观看", basic.SecondaryAction).Key("later-watched").Disabled(c.writeDisabled()).OnClick(func() {
			c.dialog.Set(&libraryDialog{change: catalog.LibraryChange{Kind: catalog.RemoveWatched}, title: "清除已观看视频？", detail: "将从稍后再看移出所有已观看的视频，不会删除历史记录。"})
		})
		basic.Button("清空稍后再看", basic.Destructive).Key("later-clear").Disabled(c.writeDisabled()).OnClick(func() {
			c.dialog.Set(&libraryDialog{change: catalog.LibraryChange{Kind: catalog.ClearWatchLater}, title: "清空稍后再看？", detail: "将移出全部视频，包括尚未观看的视频。此操作无法撤销。"})
		})
	case catalog.Favorites:
		if len(p.Folders) > 0 {
			c.opts.folderMenu(c.state, width, c.busy)
		}
		if inline {
			c.search(120)
		}
		orders := [...]string{"最近收藏", "最多播放", "最新发布"}
		c.menu("favorite-order", orders[p.Order], c.busy, func(m *gui.Menu) {
			for i, label := range orders {
				m.Item(label).Radio(catalog.FavoriteOrder(i) == p.Order).OnClick(func() {
					f := p.LibraryFilter
					f.Order = catalog.FavoriteOrder(i)
					c.opts.Do(c.state, Action{Filter: &f})
				})
			}
		})
		c.menu("favorite-manage", "管理", c.writeDisabled(), func(m *gui.Menu) {
			entry := func(kind catalog.LibraryOperation, title, detail string, disabled bool) {
				m.Item(title).Disabled(disabled).OnClick(func() {
					change := catalog.LibraryChange{Kind: kind, Folder: p.Folder}
					if kind == catalog.CreateFolder {
						change.Folder = 0
					}
					c.dialog.Set(&libraryDialog{change: change, title: title, detail: detail})
				})
			}
			f := p.SelectedFolder()
			entry(catalog.CreateFolder, "新建收藏夹", "", false)
			entry(catalog.EditFolder, "编辑收藏夹", "", !f.Custom)
			entry(catalog.DeleteFolder, "删除收藏夹", "将删除「"+f.Title+"」及其中的全部收藏，无法撤销。", !f.Custom)
			m.Separator()
			entry(catalog.RemoveFavorites, "批量移出", "从「"+f.Title+"」选择已加载的视频", len(p.Videos) == 0)
			entry(catalog.CleanFavorites, "清理失效视频", "将清理「"+f.Title+"」中的全部失效视频，不限当前搜索结果。", f.ID == 0)
		})
	}
}

func (c libraryControls) cardMenu() {
	if c.opts.Actions == nil {
		return
	}
	actions := *c.opts.Actions
	original := actions.Menu
	p := c.state.Page
	ids := make(map[catalog.VideoID]int64, len(p.Videos))
	for _, v := range p.Videos {
		ids[v.ID] = v.ArchiveID
	}
	actions.Menu = func(v catalog.Summary) func(*gui.Menu) {
		base := original(v)
		id := ids[v.ID]
		return func(m *gui.Menu) {
			disabled := c.writeDisabled() || id <= 0
			if c.state.Section == catalog.CloudHistory {
				m.Item("删除这条历史").Disabled(disabled).OnClick(func() {
					change := catalog.LibraryChange{Kind: catalog.DeleteVisit, Archives: []int64{id}}
					c.dialog.Set(&libraryDialog{change: change, title: "删除这条云端历史？", detail: v.Title})
				})
			} else {
				for _, op := range []struct {
					kind  catalog.LibraryOperation
					title string
				}{
					{catalog.RemoveFavorites, "从当前收藏夹移出"}, {catalog.MoveFavorites, "移动到其他收藏夹"}, {catalog.CopyFavorites, "复制到其他收藏夹"},
				} {
					m.Item(op.title).Disabled(disabled || op.kind != catalog.RemoveFavorites && len(p.Folders) < 2).OnClick(func() {
						change := catalog.LibraryChange{Kind: op.kind, Folder: p.Folder, Archives: []int64{id}}
						c.dialog.Set(&libraryDialog{change: change, title: op.title, detail: v.Title})
					})
				}
			}
			m.Separator()
			base(m)
		}
	}
	c.opts.Actions = &actions
}

func (c libraryControls) dialogs() {
	basic.Dialog(c.dialog, func(d *libraryDialog, panel gui.Element) {
		panel.Key("library-dialog").Label(d.title)
		basic.Text(d.title).Style(basic.Title)
		if d.detail != "" {
			basic.Text(d.detail).Style(style.Width(324), style.MaxLines(3), basic.Body).TooltipTruncated()
		}
		cancel := func() { c.dialog.Set(nil) }
		submit := func() catalog.LibraryChange { return d.change }
		label, role := "确认", basic.Destructive
		switch d.change.Kind {
		case catalog.CreateFolder, catalog.EditFolder:
			f := catalog.Folder{}
			if d.change.Kind == catalog.EditFolder {
				f = c.state.Page.SelectedFolder()
			}
			name, intro, private := gui.NewSignal(f.Title), gui.NewSignal(f.Intro), gui.NewSignal(f.Private)
			basic.TextField(name, "收藏夹名称").MaxLength(catalog.FolderTitleLimit).Key("folder-name").Style(style.Width(324)).AutoFocus()
			basic.TextField(intro, "简介（选填）").MaxLength(catalog.FolderIntroLimit).Key("folder-intro").Style(style.Width(324))
			basic.Checkbox(private, "设为私密（仅自己可见）").Key("folder-private")
			submit = func() catalog.LibraryChange {
				change := d.change
				change.Title, change.Intro, change.Private = strings.TrimSpace(name.Get()), intro.Get(), private.Get()
				return change
			}
			label, role = "保存", basic.Primary
		case catalog.MoveFavorites, catalog.CopyFavorites:
			gui.ScrollView().Style(style.Width(324), style.Height(170), style.Gap(4)).Children(func() {
				for _, f := range c.state.Page.Folders {
					if f.ID == d.change.Folder {
						continue
					}
					row := basic.MenuRow(310, func() bool { return false }).Label(f.Title).Tooltip(f.Title).Style(style.Shrink(0))
					row.Children(func() { basic.Text(f.Title).Style(style.SingleLine(true), style.MaxWidth(260)) })
					row.OnClick(func() { change := d.change; change.Target = f.ID; c.submit(change) })
				}
			})
			basic.Button("取消", basic.SecondaryAction).Style(style.Width(324)).AutoFocus().OnClick(cancel)
			return
		case catalog.RemoveFavorites:
			if len(d.change.Archives) == 0 {
				submit = c.batch(d.change)
			}
			label = "确认移出"
		case catalog.ClearWatchLater, catalog.ClearHistory:
			label = "确认清空"
		case catalog.DeleteVisit, catalog.DeleteFolder:
			label = "确认删除"
		}
		gui.Row().Style(style.Gap(12)).Children(func() {
			b := basic.Button("取消", basic.SecondaryAction).Key("library-cancel").Style(style.Width(156)).OnClick(cancel)
			if role == basic.Destructive {
				b.AutoFocus()
			}
			basic.Button(label, role).Key("library-confirm").Style(style.Width(156)).Disabled(func() bool { return !submit().Valid() }).OnClick(func() { c.submit(submit()) })
		})
	})
}

func (c libraryControls) batch(change catalog.LibraryChange) func() catalog.LibraryChange {
	videos := c.state.Page.Videos
	checks := make([]*gui.Signal[bool], len(videos))
	for i := range checks {
		checks[i] = gui.NewSignal(false)
	}
	selected := func() catalog.LibraryChange {
		value := change
		for i, checked := range checks {
			if checked.Get() {
				value.Archives = append(value.Archives, videos[i].ArchiveID)
			}
		}
		return value
	}
	basic.Text(func() string {
		return fmt.Sprintf("已选 %d 个，最多 %d 个", len(selected().Archives), catalog.FavoriteBatchLimit)
	}).Style(basic.Secondary)
	gui.List(videos, func(v catalog.LibraryVideo) catalog.VideoID { return v.ID }, func(v catalog.LibraryVideo, row gui.ListRow) {
		basic.Checkbox(checks[row.Index()], v.Title).Label(v.Title).Tooltip(v.Title).Style(style.Width(310), style.Height(34)).Disabled(v.ArchiveID <= 0)
	}).RowHeight(34).Style(style.Width(324), style.Height(170))
	return selected
}
