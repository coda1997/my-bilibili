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
)

type State struct {
	Section             catalog.LibrarySection
	Page                *catalog.LibraryPage
	Generation          uint64
	Loading             bool
	LoadingMore, Capped bool
	Error               catalog.Code
	MoreError           catalog.Code
	Covers              video.Images
}

type Action struct {
	Change         catalog.LibraryChange
	Filter         *catalog.LibraryFilter
	Video          catalog.VideoID
	Folder         int64
	LoadMore       bool
	Refresh, Retry bool
}

type Library struct {
	state State
	grid
	positions map[catalog.LibrarySection]libraryScroll
}

type libraryScroll struct {
	page   *catalog.LibraryPage
	scroll *gui.ScrollState
}

// Appends publish new immutable snapshots without changing the list generation.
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
			l.positions[previous.Section] = libraryScroll{previous.Page, l.grid.scroll}
		}
		scroll := gui.NewScrollState()
		if saved, ok := l.positions[state.Section]; ok && saved.page == state.Page {
			scroll = saved.scroll
		}
		delete(l.positions, state.Section)
		if previous.Page == nil || state.Page == nil || previous.Section != state.Section || previous.Generation != state.Generation || previous.Page.Folder != state.Page.Folder {
			next := grid{batch: l.grid.batch + 1, scroll: scroll}
			if previous.Section == state.Section && previous.Page == nil {
				next.restore = l.grid.restore
			}
			l.grid = next
		} else {
			l.grid.batch++
		}
		if state.Page != nil {
			l.grid.cards = make([]catalog.Summary, len(state.Page.Videos))
			for i, item := range state.Page.Videos {
				l.grid.cards[i] = item.Summary
			}
		}
	}
	l.state = state
	return true
}

type LibraryOptions struct {
	CardOptions
	Section    catalog.LibrarySection
	Title      string
	SignedIn   bool
	SignIn     func()
	TrackPopup func(*gui.Signal[bool])
	Do         func(State, Action) error
}

func (l *Library) State() State { return l.state }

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
	if page != nil {
		videos = page.Videos
	}
	busy := closing || state.Loading || state.LoadingMore
	more := page != nil && page.Next.Section != 0
	list := state.Section == catalog.CloudHistory || state.Section == catalog.WatchLater
	gui.Column().Style(style.Width(width), style.Height(height)).Children(func() {
		header := float32(44)
		manage := libraryControls{state: state, opts: &opts, busy: busy, dialog: gui.NewSignal[*libraryDialog](nil)}
		if page != nil && (state.Section == catalog.Favorites || state.Section == catalog.CloudHistory) && width < 560 {
			header += 44
			gui.Row().Style(style.Width(width), style.Height(44), style.Align(style.Center), style.PaddingX(video.Padding), style.Gap(8)).Children(func() { manage.search(width - 130) })
		}
		gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(video.Padding), style.Align(style.Center), style.Gap(8)).Children(func() {
			if page != nil {
				manage.header(width, header == 44)
			}
			basic.Spacer()
			if state.Loading {
				if page == nil {
					basic.LoadingLabel("正在加载" + opts.Title + "…")
				} else {
					basic.Spinner().Label("正在加载" + opts.Title).Style(style.Size(15))
				}
			}
			basic.IconButton("library-refresh", "刷新", basic.RefreshIcon).Disabled(busy).OnClick(func() { opts.Do(state, Action{Refresh: true}) })
		})
		if page != nil {
			manage.dialogs()
		}
		remaining := height - header
		if state.Error != catalog.None && !state.Loading {
			remaining -= 44
			gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(video.Padding), style.Gap(12), style.Align(style.Center)).Children(func() {
				basic.Text(feedback.ContentMessage(state.Error)).Style(style.MaxWidth(width-150), basic.Secondary)
				feedback.Retry("library-retry", "重试").Style(style.Height(30)).Disabled(busy).OnClick(func() { opts.Do(state, Action{Retry: true}) })
			})
		}
		if len(videos) == 0 && (!more || state.Loading || state.Error != catalog.None) {
			switch {
			case state.Loading:
				feedback.Skeleton(width, remaining, list)
			case state.Error != catalog.None:
				return
			case page != nil && page.Keyword != "":
				feedback.Centered(width, remaining, basic.SearchIcon, "没有找到匹配的视频")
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
		if closing || state.Loading {
			opts.Actions = nil
		} else if state.Section == catalog.CloudHistory || state.Section == catalog.Favorites {
			manage.cardMenu()
		}
		if list {
			opts.progressAt = func(i int) video.Progress { return libraryProgress(videos[i]) }
		} else if state.Section == catalog.Following {
			opts.progressAt = func(i int) video.Progress {
				item := videos[i]
				if age := time.Since(time.Unix(item.Published, 0)); item.Published > 0 && age >= 0 && age <= 24*time.Hour {
					return video.Progress{Label: "24 小时内发布"}
				}
				return video.Progress{}
			}
		}
		g.covers = state.Covers
		g.open = func(entry catalog.Entry) error {
			return opts.Do(state, Action{Video: catalog.VideoID(entry.ID)})
		}
		footer := &continuation{paused: true}
		if !state.Loading && state.Error == catalog.None {
			footer = &continuation{loading: state.LoadingMore, capped: state.Capped, err: state.MoreError}
			if state.MoreError != catalog.None {
				footer.retry = func() { opts.Do(state, Action{Retry: true}) }
			} else if more && !busy {
				footer.more = func() { opts.Do(state, Action{LoadMore: true}) }
			}
		}
		mark := g.restore
		g.renderGrid(opts.Title+"列表", width, max(1, remaining), closing || state.Loading, opts.CardOptions, footer, nil)
		if state.Loading {
			// A disabled cached card cannot take focus until revalidation settles.
			g.restore = mark
		}
	})
}

func libraryProgress(item catalog.LibraryVideo) video.Progress {
	details := ""
	if item.Completed {
		details = "已看完 · 重新播放"
	} else if item.Position > 0 {
		details = "继续播放 · " + format.Clock(item.Position) + " / " + format.Clock(item.Duration)
	}

	if item.PartTitle != "" && item.PartTitle != item.Title {
		details += " · " + item.PartTitle
	}
	if item.WatchedAt > 0 {
		details = time.Unix(item.WatchedAt, 0).Format("2006-01-02 15:04") + "  " + details
	}
	return video.Progress{Label: details, Position: item.Position, Duration: item.Duration, Completed: item.Completed}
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
		basic.Text(title).Style(style.SingleLine(true), style.MaxWidth(max(48, width-510)), basic.Headline)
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
