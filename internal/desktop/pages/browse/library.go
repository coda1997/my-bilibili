package browse

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
	"my-bilibili/internal/history"
)

type State struct {
	Section catalog.LibrarySection
	Page    *catalog.LibraryPage
	Number  int
	Loading bool
	Error   catalog.Code
	Covers  video.Images
}

type Action struct {
	Video          catalog.VideoID
	Folder         int64
	Direction      int
	Refresh, Retry bool
}

type Library struct {
	state State
	grid
	localPage int
	positions map[catalog.LibrarySection]libraryScroll
}

type libraryScroll struct {
	page      *catalog.LibraryPage
	scroll    *gui.ScrollState
	localPage int
}

// Pages are immutable and scoped. A repaint or a trip to the player keeps the
// grid's scroll position. A new page (including a scope reset) retires it.
func (l *Library) Update(state State) bool {
	if l.state == state {
		return false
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
		l.grid = grid{batch: l.grid.batch + 1, scroll: scroll}
	}
	l.state = state
	return true
}

type LibraryOptions struct {
	CardOptions
	Section      catalog.LibrarySection
	Title        string
	SignedIn     bool
	SignIn       func()
	TrackPopup   func(*gui.Signal[bool])
	LocalHistory func() []history.Record
	Do           func(State, Action) error
	Changed      func()
}

func (l *Library) State() State { return l.state }

const libraryPageSize = 20

func (l *Library) Render(width, height float32, closing bool, opts LibraryOptions) {
	state := l.state
	if state.Section != opts.Section {
		if opts.SignedIn || closing {
			feedback.Centered(width, height, nil, "正在准备…")
			return
		}
		feedback.Centered(width, height, basic.AccountIcon, "登录后查看"+opts.Title).Children(func() {
			basic.Button("前往登录", basic.SecondaryAction).Key("library-sign-in").Style(style.Height(34), style.Width(114)).OnClick(opts.SignIn)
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
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(video.Padding), style.Align(style.Center), style.Gap(8)).Children(func() {
			if state.Section == catalog.CloudHistory {
				basic.Text(opts.Title + " · 只读").Style(basic.Secondary)
			}
			if page != nil && len(page.Folders) > 0 {
				opts.folderMenu(state, width, busy)
			}
			basic.Spacer()
			if state.Loading {
				if page == nil {
					basic.LoadingLabel("正在加载" + opts.Title + "…")
				} else {
					basic.Spinner().Label("正在加载" + opts.Title).Style(style.Size(15))
				}
			}
			if number > 1 || more {
				basic.IconButton("library-previous", "上一页", basic.BackIcon).Disabled(busy || number == 1).OnClick(func() { l.turnPage(opts, state, -1) })
				basic.Text(fmt.Sprintf("第 %d 页", number)).Style(basic.Secondary)
				basic.IconButton("library-next", "下一页", basic.ForwardIcon).Disabled(busy || !more).OnClick(func() { l.turnPage(opts, state, 1) })
			}
			basic.IconButton("library-refresh", "刷新", basic.RefreshIcon).Disabled(busy).OnClick(func() { opts.Do(state, Action{Refresh: true}) })
		})
		remaining := height - header
		if state.Error != catalog.None && !state.Loading {
			remaining -= 44
			gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(video.Padding), style.Gap(12), style.Align(style.Center)).Children(func() {
				basic.Text(feedback.ContentMessage(state.Error)).Style(style.MaxWidth(width-150), basic.Secondary)
				feedback.Retry("library-retry", "重试").Style(style.Height(30)).Disabled(busy).OnClick(func() { opts.Do(state, Action{Retry: true}) })
			})
		}
		if len(videos) == 0 {
			switch {
			case state.Loading:
				feedback.Skeleton(width, remaining, list)
			case state.Error != catalog.None:
				return
			case state.Section == catalog.Favorites && number > 1:
				feedback.Centered(width, remaining, basic.FavoriteIcon, "本页已空，请返回上一页")
			case state.Section == catalog.Favorites && page != nil && page.Folder != 0:
				feedback.Centered(width, remaining, basic.FavoriteIcon, "这个收藏夹里还没有视频")
			case state.Section == catalog.Favorites:
				feedback.Centered(width, remaining, basic.FavoriteIcon, "暂无收藏视频")
			case state.Section == catalog.Following:
				feedback.Centered(width, remaining, basic.FollowingIcon, "关注的 UP 主还没有新投稿")
			case state.Section == catalog.WatchLater:
				feedback.Centered(width, remaining, basic.LaterIcon, "稍后再看里还没有视频")
			case state.Section == catalog.CloudHistory:
				feedback.Centered(width, remaining, basic.CloudIcon, "暂无云端播放记录")
			default:
				feedback.Centered(width, remaining, basic.TVMark, "暂无视频")
			}
			return
		}
		g := &l.grid
		g.list = list
		g.cards = nil
		if busy || state.Section == catalog.CloudHistory {
			opts.Actions = nil
		}
		var records []history.Record
		if list {
			opts.Progress = make(map[catalog.VideoID]video.Progress)
			if opts.LocalHistory != nil {
				records = opts.LocalHistory()
			}
		}
		for _, item := range videos {
			g.cards = append(g.cards, item.Summary)
			if state.Section == catalog.Following && opts.Progress[item.ID].Label == "" && item.Published > 0 {
				if age := time.Since(time.Unix(item.Published, 0)); age >= 0 && age <= 24*time.Hour {
					opts.Progress[item.ID] = video.Progress{Label: "24 小时内发布"}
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
				details = "继续播放 · " + format.Clock(item.Position) + " / " + format.Clock(item.Duration)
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
			opts.Progress[item.ID] = video.Progress{Label: details, Position: item.Position, Duration: item.Duration, Completed: item.Completed}
		}
		g.covers = state.Covers
		g.open = func(entry catalog.Entry) error {
			return opts.Do(state, Action{Video: catalog.VideoID(entry.ID)})
		}
		g.renderGrid(opts.Title+"列表", width, max(1, remaining), busy, opts.CardOptions, nil)
	})
}

func (l *Library) turnPage(opts LibraryOptions, state State, direction int) {
	if err := opts.Do(state, Action{Direction: direction}); err != nil || state.Section != catalog.WatchLater {
		return
	}

	next := l.localPage + direction
	if state != l.state || next < 0 || next*libraryPageSize >= len(state.Page.Videos) {
		return
	}
	l.localPage = next
	l.grid.resetLayout()
	opts.Changed()
}

func (opts LibraryOptions) folderMenu(state State, width float32, busy bool) {
	page := state.Page
	title := "收藏夹"
	for _, folder := range page.Folders {
		if folder.ID == page.Folder {
			title = folder.Title
			break
		}
	}
	open := gui.NewSignal(false)
	opts.TrackPopup(open)
	button := basic.Action(basic.Pill).Key("library-folders").Label("切换收藏夹").Tooltip(title).HasPopup(gui.PopupMenu).Disabled(busy)
	button.Children(func() {
		basic.Text(title).Style(style.SingleLine(true), style.MaxWidth(width-300), basic.Headline)
		basic.Icon(basic.DownIcon, 14, basic.SecondaryInk)
	})
	button.OnClick(func() { open.Set(!open.Peek()) })
	basic.Popover(button, open, basic.PopupOptions{Menu: true}, func() {
		menuWidth := min(float32(420), width-40)
		gui.ScrollView().Style(style.Width(menuWidth), style.Height(float32(min(308, len(page.Folders)*38))), style.Gap(4)).Children(func() {
			for index, folder := range page.Folders {
				selected := folder.ID == page.Folder
				option := basic.MenuRow(menuWidth-6, func() bool { return selected }).Label(folder.Title).Tooltip(folder.Title).
					Key(fmt.Sprintf("library-folder-%d", index)).Style(style.Height(34), style.Shrink(0)).AccessSelected(selected)
				option.Children(func() {
					basic.Text(folder.Title).Style(style.SingleLine(true), style.Width(0), style.Grow(1))
				})
				option.OnClick(func() {
					open.Set(false)
					if !selected {
						opts.Do(state, Action{Folder: folder.ID})
					}
				})
				if selected {
					option.AutoFocus()
				}
			}
		})
	})
}
