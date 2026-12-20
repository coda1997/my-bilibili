package desktop

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
	"my-bilibili/internal/history"
)

type LibraryState struct {
	Section catalog.LibrarySection
	Page    *catalog.LibraryPage
	Number  int
	Loading bool
	Error   catalog.Code
	Covers  cardRenderer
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
	positions map[catalog.LibrarySection]libraryScroll
}

type libraryScroll struct {
	page      *catalog.LibraryPage
	scroll    *gui.ScrollState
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
		previous := l.state
		if state.Section == 0 {
			l.positions = nil
		} else if previous.Section != state.Section && previous.Page != nil {
			if l.positions == nil {
				l.positions = make(map[catalog.LibrarySection]libraryScroll)
			}
			l.positions[previous.Section] = libraryScroll{previous.Page, l.grid.scroll, l.localPage}
		}
		if state.Section != catalog.WatchLater || l.state.Section != state.Section {
			l.localPage = 0
		} else if state.Page != nil {
			l.localPage = min(l.localPage, max(0, len(state.Page.Videos)-1)/libraryPageSize)
		}
		scroll := gui.NewScrollState()
		if saved, ok := l.positions[state.Section]; ok && saved.page == state.Page {
			scroll, l.localPage = saved.scroll, saved.localPage
		}
		delete(l.positions, state.Section)
		if previous.Page != nil && state.Page != nil && previous.Section == state.Section && previous.Number == state.Number && previous.Page.Folder == state.Page.Folder {
			scroll = l.grid.scroll
		}
		l.grid.hide()
		l.grid = recommendationGrid{batch: l.grid.batch + 1, scroll: scroll}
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
		navigationToast(err)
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
	list := state.Section == catalog.CloudHistory || state.Section == catalog.WatchLater
	gui.Column().Style(style.Width(width), style.Height(height)).Children(func() {
		const header = 44
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(feedPadding), style.Align(style.Center), style.Gap(8)).Children(func() {
			if state.Section == catalog.CloudHistory {
				gui.Text("B 站历史 · 只读").Style(style.FontSize(13), style.TextColor(secondaryInk))
			}
			if page != nil && len(page.Folders) > 0 {
				v.folderMenu(state, width, busy)
			}
			gui.Box().Style(style.Grow(1))
			if state.Loading {
				if page == nil {
					controls.LoadingLabel("正在加载" + libraryTitle(v.tab) + "…")
				} else {
					gui.Spinner().Label("正在加载" + libraryTitle(v.tab)).Style(style.Size(15))
				}
			}
			if number > 1 || more {
				iconButton("library-previous", "上一页", backIcon).Disabled(busy || number == 1).OnClick(func() { v.turnLibraryPage(state, -1) })
				gui.Text(fmt.Sprintf("第 %d 页", number)).Style(style.FontSize(13), style.TextColor(secondaryInk))
				iconButton("library-next", "下一页", forwardIcon).Disabled(busy || !more).OnClick(func() { v.turnLibraryPage(state, 1) })
			}
			iconButton("library-refresh", "刷新", refreshIcon).Disabled(busy).OnClick(func() { v.doLibrary(state, LibraryAction{Refresh: true}) })
		})
		remaining := height - header
		if state.Error != catalog.None && !state.Loading {
			remaining -= 44
			gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(feedPadding), style.Gap(12), style.Align(style.Center)).Children(func() {
				gui.Text(contentMessage(state.Error)).Style(style.MaxWidth(width-150), style.FontSize(13), style.TextColor(secondaryInk))
				gui.Button("重试").Key("library-retry").Style(style.Height(30)).Disabled(busy).OnClick(func() { v.doLibrary(state, LibraryAction{Retry: true}) })
			})
		}
		if len(videos) == 0 {
			switch {
			case state.Loading:
				feedSkeleton(width, remaining, list)
			case state.Error != catalog.None:
				return
			case state.Section == catalog.Favorites && number > 1:
				browseMessage(width, remaining, favoriteIcon, "本页已空，请返回上一页")
			case state.Section == catalog.Favorites && page != nil && page.Folder != 0:
				browseMessage(width, remaining, favoriteIcon, "这个收藏夹里还没有视频")
			case state.Section == catalog.Favorites:
				browseMessage(width, remaining, favoriteIcon, "暂无收藏视频")
			case state.Section == catalog.Following:
				browseMessage(width, remaining, followingIcon, "关注的 UP 主还没有新投稿")
			case state.Section == catalog.WatchLater:
				browseMessage(width, remaining, laterIcon, "稍后再看里还没有视频")
			case state.Section == catalog.CloudHistory:
				browseMessage(width, remaining, cloudIcon, "暂无云端播放记录")
			default:
				browseMessage(width, remaining, tvMark, "暂无视频")
			}
			return
		}
		g := &l.grid
		g.wake = v.Wake
		g.list = list
		g.cards = nil
		g.openCreator = v.OpenCreator
		if v.SaveAction != nil && !busy && state.Section != catalog.CloudHistory {
			g.actions = v
		} else {
			g.actions = nil
		}
		g.progress = make(map[catalog.VideoID]controls.Progress)
		var records []history.Record
		if !list {
			g.progress = v.localProgress()
		} else if v.LocalHistory != nil {
			records = v.LocalHistory()
		}
		for _, item := range videos {
			g.cards = append(g.cards, item.Summary)
			if state.Section == catalog.Following && g.progress[item.ID].Label == "" && item.Published > 0 {
				if age := time.Since(time.Unix(item.Published, 0)); age >= 0 && age <= 24*time.Hour {
					g.progress[item.ID] = controls.Progress{Label: "24 小时内发布"}
				}
			}
			if !list {
				continue
			}
			item, local := history.ResumeTarget(item, records)
			details := ""
			if item.Completed {
				details = "已看完 · 重新播放"
			} else if item.Position > 0 {
				details = "继续播放 · " + controls.Clock(item.Position) + " / " + controls.Clock(item.Duration)
			}

			if item.PartTitle != "" && item.PartTitle != item.Title {
				details += " · " + item.PartTitle
			}
			if local {
				details = "本机" + details
			}
			if item.WatchedAt > 0 {
				details = time.Unix(item.WatchedAt, 0).Format("2006-01-02 15:04") + "  " + details
			}
			g.progress[item.ID] = controls.Progress{Label: details, Position: item.Position, Duration: item.Duration, Completed: item.Completed}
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
	v.trackPopup(open)
	button := gui.ButtonBase().Key("library-folders").Label("切换收藏夹").Description(title).Tooltip(title).HasPopup(gui.PopupMenu).Disabled(busy).
		Style(style.Height(32), style.Radius(16), style.Background(style.Palette.Surface), style.PaddingX(12), style.Gap(8), style.Align(style.Center))
	button.Children(func() {
		gui.Text(title).Style(style.SingleLine(true), style.MaxWidth(width-300), style.FontSize(14), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
		gui.Icon(downIcon).Style(style.Size(14), style.TextColor(secondaryInk))
	})
	button.OnClick(func() { open.Set(!open.Peek()) })
	gui.Popover(button, open, func(panel gui.Element) {
		panel.Style(controls.Panel).FocusGroup(gui.Vertical)
		gui.ScrollView().Style(style.Width(240), style.Height(float32(min(308, len(page.Folders)*38))), style.Gap(4)).Children(func() {
			for index, folder := range page.Folders {
				label := folder.Title
				if folder.ID == page.Folder {
					label = "✓  " + label
				}
				option := gui.Button(label).Label(folder.Title).Tooltip(folder.Title).Key(fmt.Sprintf("library-folder-%d", index)).Style(style.Width(234), style.Height(34), style.Shrink(0)).
					AccessSelected(folder.ID == page.Folder).OnClick(func() {
					open.Set(false)
					if folder.ID != page.Folder {
						v.doLibrary(state, LibraryAction{Folder: folder.ID})
					}
				})
				if folder.ID == page.Folder {
					option.AutoFocus()
				}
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
