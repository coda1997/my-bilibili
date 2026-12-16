package desktop

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	catalogview "my-bilibili/internal/desktop/catalog"
)

type LibraryState struct {
	Section catalog.LibrarySection
	Page    *catalog.LibraryPage
	Number  int
	Loading bool
	Error   catalog.Code
	Covers  catalogview.CoverRenderer
}

type LibraryAction struct {
	Video          catalog.VideoID
	Folder         int64
	Direction      int
	Refresh, Retry bool
}

type libraryView struct {
	state     LibraryState
	grid      recommendationGrid
	localPage int
}

func (v *Client) LibrarySection() catalog.LibrarySection {
	switch v.tab {
	case followingTab:
		return catalog.Following
	case cloudTab:
		return catalog.CloudHistory
	case laterTab:
		return catalog.WatchLater
	case favoritesTab:
		return catalog.Favorites
	}
	return 0
}

// Pages are immutable and scoped. A repaint or a trip to the player keeps the
// grid's scroll position. A new page (including a scope reset) retires it.
func (v *Client) SetLibrary(state LibraryState) {
	l := &v.library
	if l.state == state {
		return
	}
	if l.state.Page != state.Page || l.state.Section != state.Section {
		l.localPage = 0
		l.grid.hide()
		l.grid = recommendationGrid{batch: l.grid.batch + 1}
	}
	l.state = state
	if v.LibrarySection() != 0 {
		v.paneEpoch++
		v.invalidate()
	}
}

func (v *Client) doLibrary(state LibraryState, action LibraryAction) error {
	if v.LibraryAction == nil || state != v.library.state || state.Section != v.LibrarySection() || state.Loading {
		return catalog.Canceled
	}
	err := v.LibraryAction(state, action)
	if err != nil && state == v.library.state {
		v.navigationError = contentCode(err)
		v.invalidate()
	}
	return err
}

const libraryPageSize = 20

func (v *Client) renderLibrary(c *gui.Context, width, height float32, closing bool) {
	l := &v.library
	state := l.state
	if state.Section != v.LibrarySection() {
		if v.presentation.Peek().AccountPhase == account.SignedIn || closing {
			clientPlaceholder(width, height, "正在准备…")
			return
		}
		gui.Column().Style(style.Size(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(16)).Children(func() {
			gui.Icon(accountIcon).Style(style.Size(42), style.TextColor(secondaryInk))
			gui.Text("登录后查看"+libraryTitle(v.tab)).Style(style.FontSize(16), style.TextColor(style.Palette.Text))
			gui.Button("前往登录").Key("library-sign-in").Style(style.Height(34), style.Width(114)).OnClick(func() { v.temporary(AccountPane) })
		})
		return
	}
	page := state.Page
	var videos []catalog.LibraryVideo
	number := state.Number
	more := false
	if page != nil {
		videos = page.Videos
		more = page.Next.Section != 0
		if state.Section == catalog.WatchLater {
			start := l.localPage * libraryPageSize
			end := min(start+libraryPageSize, len(videos))
			more = end < len(videos)
			videos = videos[start:end]
			number = l.localPage + 1
		}
	}
	busy := closing || state.Loading
	gui.Column().Style(style.Width(width), style.Height(height)).Children(func() {
		const header = 44
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(feedPadding), style.Align(style.Center), style.Gap(8)).Children(func() {
			if page != nil && len(page.Folders) > 0 {
				v.folderMenu(state, width, busy)
			}
			gui.Box().Style(style.Grow(1))
			if number > 1 || more {
				iconButton("library-previous", "上一页", backIcon).Disabled(busy || number == 1).OnClick(func() { v.turnLibraryPage(state, -1) })
				gui.Text(fmt.Sprintf("第 %d 页", number)).Style(style.FontSize(13), style.TextColor(secondaryInk))
				iconButton("library-next", "下一页", forwardIcon).Disabled(busy || !more).OnClick(func() { v.turnLibraryPage(state, 1) })
			}
			iconButton("library-refresh", "刷新", refreshIcon).Disabled(busy).OnClick(func() { v.doLibrary(state, LibraryAction{Refresh: true}) })
		})
		remaining := height - header
		message := ""
		switch {
		case state.Loading:
			message = "正在加载…"
		case state.Error != catalog.None:
			message = contentMessage(state.Error)
		case len(videos) == 0:
			message = "暂无视频"
		}
		if message != "" {
			remaining -= 44
			gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(feedPadding), style.Gap(12), style.Align(style.Center)).Children(func() {
				gui.Text(message).Style(style.MaxWidth(width-150), style.FontSize(13), style.TextColor(secondaryInk))
				if state.Error != catalog.None {
					gui.Button("重试").Key("library-retry").Style(style.Height(30)).Disabled(busy).OnClick(func() { v.doLibrary(state, LibraryAction{Retry: true}) })
				}
			})
		}
		if len(videos) == 0 {
			return
		}
		g := &l.grid
		g.list = state.Section == catalog.CloudHistory || state.Section == catalog.WatchLater
		g.cards = nil
		g.progress = make(map[catalog.VideoID]string)
		for _, item := range videos {
			g.cards = append(g.cards, item.Summary)
			if item.Completed {
				g.progress[item.ID] = "已看完 · 重新播放"
			} else if item.Position > 0 {
				g.progress[item.ID] = "继续播放 · " + clockText(item.Position) + " / " + clockText(item.Duration)
			}
		}
		g.covers = state.Covers
		g.open = func(entry catalog.Entry) error {
			return v.doLibrary(state, LibraryAction{Video: catalog.VideoID(entry.ID)})
		}
		g.grid(c, width, max(1, remaining), busy)
	})
}

func (v *Client) turnLibraryPage(state LibraryState, direction int) {
	if err := v.doLibrary(state, LibraryAction{Direction: direction}); err != nil || state.Section != catalog.WatchLater {
		return
	}
	l := &v.library
	next := l.localPage + direction
	if state != l.state || next < 0 || next*libraryPageSize >= len(state.Page.Videos) {
		return
	}
	l.localPage = next
	l.grid.changeLayout()
	v.paneEpoch++
	v.invalidate()
}

func (v *Client) folderMenu(state LibraryState, width float32, busy bool) {
	page := state.Page
	title := "收藏夹"
	for _, folder := range page.Folders {
		if folder.ID == page.Folder {
			title = folder.Title
			break
		}
	}
	open := gui.NewSignal(false)
	button := gui.ButtonBase().Key("library-folders").Label("切换收藏夹").HasPopup(gui.PopupMenu).Disabled(busy).
		Style(style.Height(32), style.Radius(16), style.Background(style.Palette.Surface), style.PaddingX(12), style.Gap(8), style.Align(style.Center))
	button.Children(func() {
		gui.Text(title).Style(style.SingleLine(true), style.MaxWidth(width-300), style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
		gui.Icon(downIcon).Style(style.Size(14), style.TextColor(secondaryInk))
	})
	button.OnClick(func() { open.Set(!open.Peek()) })
	gui.Popover(button, open, func(panel gui.Element) {
		gui.ScrollView().Style(style.Width(240), style.Height(float32(min(308, len(page.Folders)*38))), style.Gap(4)).Children(func() {
			for index, folder := range page.Folders {
				gui.Button(folder.Title).Key(fmt.Sprintf("library-folder-%d", index)).Style(style.Width(234), style.Height(34), style.Shrink(0)).
					AccessSelected(folder.ID == page.Folder).OnClick(func() {
					open.Set(false)
					if folder.ID != page.Folder {
						v.doLibrary(state, LibraryAction{Folder: folder.ID})
					}
				})
			}
		})
	})
}

func libraryTitle(tab clientRoute) string {
	switch tab {
	case followingTab:
		return "关注动态"
	case cloudTab:
		return "云历史"
	case laterTab:
		return "稍后再看"
	case favoritesTab:
		return "我的收藏"
	}
	return ""
}
