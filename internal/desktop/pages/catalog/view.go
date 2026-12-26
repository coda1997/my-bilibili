// Package catalogview presents discovery without owning source or window work.
package catalogview

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type Controller interface {
	State() catalog.SearchState
	Search(string) error
	NextPage() error
	Retry() error
}

type revisionSource interface {
	SearchRevision() (uint64, catalog.SearchPhase)
}

type View struct {
	Wake           func()
	Recent         func(bool)
	OpenCreator    func(int64) error
	Progress       map[catalog.VideoID]video.Progress
	controller     Controller
	open           func(catalog.Entry) error
	covers         video.Covers
	listQuery      string
	filter, order  int
	SetQuery       func(string)
	Typing         func() bool
	EditQuery      func(string)
	list           *gui.ListElement[catalog.Summary, catalog.VideoID]
	scroll         *gui.ScrollState
	paneSize       gui.Size
	first, last    int
	rows           *gui.Signal[[]catalog.Summary]
	status         *gui.Signal[searchStatus]
	phase          catalog.SearchPhase
	revision       uint64
	actionError    string
	hidden, closed bool
	opening        video.Opening
	restore        catalog.VideoID
}

type searchStatus struct {
	query                                  string
	page, total, filter, order             int
	initial, showFilters, empty            bool
	loading                                bool
	message, sourceError, actionError      string
	retryDisabled, nextDisabled            bool
	loadingMore, atLimit, hasRows, hasNext bool
}

func New(controller Controller, open func(catalog.Entry) error, covers video.Covers) (*View, error) {
	if controller == nil || open == nil || covers == nil {
		return nil, catalog.Invalid
	}
	return &View{controller: controller, open: open, covers: covers, scroll: gui.NewScrollState()}, nil
}

func contentError(code catalog.Code) string {
	if code == catalog.Restricted {
		return "当前内容受限，暂时无法查看。"
	}
	return feedback.ContentMessage(code)
}

func (v *View) action(fn func() error) {
	if v.closed || v.hidden {
		return
	}
	v.actionError = ""
	if v.Wake != nil {
		v.Wake()
	}
	if err := fn(); err != nil && !v.closed && !v.hidden {
		v.actionError = contentError(feedback.ContentCode(err))
	}
	v.Refresh()
}

func (v *View) AcceptsInput() bool {
	if source, ok := v.controller.(revisionSource); ok {
		_, phase := source.SearchRevision()
		return !v.closed && phase != catalog.SearchClosed
	}
	return !v.closed && v.controller.State().Phase != catalog.SearchClosed
}

func (v *View) Search(query string) error {
	if v.closed {
		return catalog.Closed
	}
	err := v.controller.Search(query)
	if v.Wake != nil {
		v.Wake()
	}
	v.Refresh()
	return err
}

func (v *View) Open(entry catalog.Entry) error {
	if v.closed {
		return catalog.Closed
	}
	return v.open(entry)
}

func (v *View) OpeningResult() video.Opening { return v.opening }

func (v *View) RestoreResult(id catalog.VideoID) bool {
	if v.closed || id == "" {
		return false
	}
	v.restore = id
	return true
}

func (v *View) snapshot() ([]catalog.Summary, searchStatus) {
	if source, ok := v.controller.(revisionSource); ok {
		v.revision, _ = source.SearchRevision()
	}
	state := v.controller.State()
	if state.Query != v.listQuery || state.Phase == catalog.SearchLoading && v.phase != catalog.SearchLoading {
		v.filter, v.order = 0, 0
		v.scroll.ScrollTo(0, 0)
		v.first, v.last = 0, 0
	}
	v.listQuery, v.phase = state.Query, state.Phase
	results := navigation.FilterDuration(state.Results, v.filter)
	if v.order != 0 {
		results = slices.Clone(results)
		slices.SortStableFunc(results, func(a, b catalog.Summary) int {
			if v.order == 1 {
				return cmp.Compare(b.Published, a.Published)
			}
			return cmp.Compare(b.Views, a.Views)
		})
	}
	status := searchStatus{
		query: state.Query, page: state.Page, total: state.TotalPages,
		filter: v.filter, order: v.order, initial: state.Phase == catalog.SearchInitial, showFilters: len(state.Results) > 0,
		sourceError: contentError(state.Error), actionError: v.actionError,
		loadingMore: state.LoadingMore, atLimit: state.AtLimit, hasRows: len(results) > 0,
		retryDisabled: state.LoadingMore || state.Phase == catalog.SearchLoading || state.Phase == catalog.SearchClosed,
		hasNext:       state.Phase == catalog.SearchReady && !state.AtLimit && state.Page < state.TotalPages,
	}
	status.nextDisabled = !status.hasNext || state.LoadingMore || state.Error != catalog.None
	switch state.Phase {
	case catalog.SearchInitial:
		status.message = "输入关键词搜索，或直接打开视频链接。"
	case catalog.SearchLoading:
		status.loading = true
		status.message = "正在搜索…"
	case catalog.SearchReady:
		status.empty = !status.hasRows && !status.loadingMore && state.Error == catalog.None
		if !status.hasRows && status.showFilters {
			status.message = "已加载的结果中暂无「" + navigation.DurationLabel(v.filter) + "」的视频"
		} else if !status.hasRows && !status.hasNext {
			status.message = "没有找到相关视频。"
		} else if !status.hasRows && !status.loadingMore {
			status.message = "本页没有可播放的视频。"
		}
	case catalog.SearchClosed:
		status.message = "当前内容会话已关闭。"
	}
	return results, status
}

func (v *View) Refresh() {
	if v.closed || v.hidden || v.status == nil {
		return
	}
	if source, ok := v.controller.(revisionSource); ok {
		revision, phase := source.SearchRevision()
		last := v.status.Peek()
		if revision == v.revision && phase == v.phase && last.filter == v.filter && last.order == v.order && last.actionError == v.actionError {
			return
		}
	}
	results, status := v.snapshot()
	if status.hasRows && !v.status.Peek().hasRows {
		v.list.ScrollTo(0, style.Start)
	}
	v.rows.Set(results)
	v.status.Set(status)
}

// Render consumes widget actions only. Ordinary construction reads copied
// controller state and presents covers; root pumps the asynchronous owners.
func (v *View) Render(c *gui.Context, width, height float32) {
	if v.closed {
		return
	}
	size := gui.Size{Width: width, Height: height}
	if size != v.paneSize {
		v.paneSize = size
		v.first, v.last = 0, 0
	}
	v.hidden = false
	results, initial := v.snapshot()
	status := gui.NewSignal(initial)
	rows := gui.NewSignalFunc(results, slices.Equal[[]catalog.Summary])
	v.status, v.rows = status, rows
	gui.OnCleanup(func() {
		if v.status == status {
			v.list, v.status, v.rows = nil, nil, nil
		}
	})
	content := max(width-24, 1)

	button := style.Of(style.Width(content), style.Height(32))
	gui.Column().Key("client-discovery").Style(style.Width(max(width, 1)), style.Height(max(height, 1)), style.Padding(12), style.Gap(10)).Children(func() {
		v.searchHeader(status, content)
		gui.Show(func() bool { return status.Get().actionError != "" }, func() {
			feedback.ErrorText("client-action-error", func() string { return status.Get().actionError }).Style(style.Width(content))
		})
		gui.Show(func() bool { return !status.Get().initial && status.Get().message != "" }, func() {
			gui.Column().Style(style.Width(content), style.Height(height*.4), style.Gap(12), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				gui.Show(func() bool { return status.Get().loading }, func() {
					basic.Spinner().Label("正在搜索").Style(style.Size(16))
				})
				basic.Text(func() string { return status.Get().message }).Key("client-search-state").Style(style.MaxWidth(max(1, content-26)), basic.Reading)
				gui.Show(func() bool { return status.Get().empty && status.Get().showFilters }, func() {
					basic.Button("清除筛选", basic.Primary).OnClick(func() { v.changeFilter(status, 0, v.order) })
				})
				gui.Show(func() bool {
					s := status.Get()
					return s.empty && !s.showFilters && s.query != "" && v.EditQuery != nil
				}, func() {
					basic.Button("修改关键词", basic.Primary).OnClick(func() {
						if v.status == status && !v.hidden {
							v.EditQuery(status.Peek().query)
						}
					})
				})
			})
		})
		retry := func(label string, size style.Attr) {
			feedback.ErrorText("client-search-error", func() string { return status.Get().sourceError }).Style(style.MaxWidth(max(1, content-132)))
			feedback.Retry("client-retry-search", label).Style(size).Disabled(func() bool { return status.Get().retryDisabled }).OnClick(func() {
				v.action(func() error { return v.controller.Retry() })
			})
		}
		gui.Show(func() bool { return status.Get().sourceError != "" && status.Get().page == 0 }, func() {
			retry("重试搜索", button)
		})
		list := gui.List(rows, func(value catalog.Summary) catalog.VideoID { return value.ID }, func(value catalog.Summary, _ gui.ListRow) {
			if v.status == status && !v.hidden {
				v.renderRow(value, content)
			}
		}).RowLabel(func(value catalog.Summary) string { return value.Title })
		list.Key("client-results").Label("搜索结果").Style(style.Width(content), style.Grow(1), style.Height(0)).TabStop(false)
		v.list = list
		if v.restore != "" {
			index := slices.IndexFunc(results, func(row catalog.Summary) bool { return row.ID == v.restore })
			if index < 0 {
				v.restore = ""
				list.AutoFocus()
			} else if index < v.first || index >= v.last {
				v.scroll = gui.NewScrollState()
				list.ScrollTo(index, style.Start)
			}
		}
		list.TrackScroll(v.scroll)
		navigation.WakeOnScroll(v.scroll, v.Wake)
		gui.Show(func() bool { return status.Get().sourceError != "" && status.Get().page > 0 }, func() {
			gui.Row().Style(style.Width(content), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
				retry("重试下一页", style.Of(style.Height(32), style.Shrink(0)))
			})
		})
		gui.Show(func() bool {
			s := status.Get()
			return s.sourceError == "" && (s.hasRows || s.hasNext)
		}, func() {
			v.pageButton(status, button)
		})
	})
}

func (v *View) pageButton(status *gui.Signal[searchStatus], size style.Attr) {
	next := basic.Action(basic.Pill).Label("加载下一页").Key("client-next-page").Style(size).Disabled(func() bool { return status.Get().nextDisabled })
	next.Children(func() {
		gui.DynamicOn(status.Get, func(current searchStatus) {
			label := basic.Body
			switch {
			case current.loadingMore:
				basic.LoadingLabel("正在加载下一页…")
			case current.atLimit:
				basic.Text("已达到本次搜索的显示上限。").Key("client-search-limit").Style(label)
			case !current.hasNext:
				basic.Text("已显示全部结果").Style(label)
			default:
				basic.Text("加载下一页").Style(label)
			}
		})
	})
	next.OnClick(func() { v.action(func() error { return v.controller.NextPage() }) })
}

func (v *View) renderRow(value catalog.Summary, content float32) {
	thumb := min(float32(176), content*.4)
	textWidth := max(content-thumb-28, 1)
	button := basic.Action(basic.Card).Label("播放视频").Key(fmt.Sprintf("client-result-%s", value.ID)).
		Style(style.Width(content), style.MinHeight(86), style.Padding(7), style.Gap(14), style.Align(style.Center))
	button.Description(value.Title + " · " + value.Creator + " · " + format.Clock(value.Duration) + " · " + v.Progress[value.ID].Label)
	var thumbnail gui.Element
	button.Children(func() {
		thumbnail = video.Thumbnail(v.covers, value, thumb, thumb*9/16, v.Progress[value.ID])
		gui.Column().Style(style.Width(textWidth), style.Gap(6)).Children(func() {
			video.Title(value.Title, textWidth)
			images, _ := v.covers.(creator.Avatars)
			creator.Byline(images, value.Creator, value.AvatarID, value.CreatorID, v.OpenCreator, textWidth, 24, 7, basic.Caption)
			date, exact := format.PublicationDate(value.Published, time.Now())
			gui.Row().Style(style.Width(textWidth), style.Gap(10), style.Align(style.Center)).Children(func() {
				if date != "" {
					basic.Text(date).Tooltip(exact).Style(basic.Caption)
				}
				if value.Views > 0 {
					basic.Text(format.ViewCount(value.Views)).Style(basic.Caption)
				}
				if progress := v.Progress[value.ID].Label; progress != "" {
					basic.Text(progress).Style(style.Width(0), style.Grow(1), style.SingleLine(true), basic.Caption).TooltipTruncated()
				}
			})
		})
	})
	if v.restore != "" && v.restore == value.ID {
		v.restore = ""
		basic.RestoreFocus(button)
	}
	button.OnClick(func() {
		v.opening = video.FromCard(value, v.covers, thumbnail)
		v.action(func() error { return v.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(value.ID)}) })
		v.opening = video.Opening{}
	})
}

// VisibleCoverIDs reports the last actual viewport, excluding list overscan.
// Root combines this copy with detail demand before updating the one presenter.
func (v *View) VisibleCoverIDs() []string {
	ids := []string{}
	if v.closed || v.hidden || v.list == nil {
		return ids
	}
	rows := v.rows.Peek()
	first, last := v.list.Visible()
	for index := max(first, 0); index < last && index < len(rows) && len(ids) < 20; index++ {
		id := rows[index].CoverID
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (v *View) Hide() {
	if v.list != nil {
		v.first, v.last = v.list.Visible()
	}
	v.hidden, v.restore = true, ""
}
func (v *View) Close() {
	v.closed, v.hidden = true, true
	v.controller, v.open, v.covers = nil, nil, nil
	v.listQuery, v.restore = "", ""
	v.Progress, v.SetQuery, v.Recent, v.OpenCreator = nil, nil, nil, nil
	v.Typing, v.EditQuery = nil, nil
	v.rows, v.list, v.status, v.scroll, v.actionError = nil, nil, nil, nil, ""
}

var Suggestions = []string{"美食制作", "游戏实况", "旅行记录", "科普"}

func (v *View) changeFilter(status *gui.Signal[searchStatus], filter, order int) {
	if v.status != status || v.hidden {
		return
	}
	v.filter, v.order = filter, order
	v.scroll.ScrollTo(0, 0)
	v.Refresh()
}

func (v *View) searchHeader(status *gui.Signal[searchStatus], content float32) {
	gui.Show(func() bool { return status.Get().initial && (v.Typing == nil || !v.Typing()) }, func() {
		gui.Column().Style(style.Width(content), style.Height(300), style.Align(style.Center), style.Justify(style.Center), style.Gap(16)).Children(func() {
			basic.Text(func() string { return status.Get().message }).Key("client-search-state").Style(basic.PageTitle)
			if v.Recent != nil {
				v.Recent(false)
			}
			gui.Row().Style(style.Width(content), style.Justify(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
				for _, query := range Suggestions {
					basic.Button(query, basic.SecondaryAction).Style(style.Height(30)).OnClick(func() {
						if v.status != status || v.hidden {
							return
						}
						if v.SetQuery != nil {
							v.SetQuery(query)
						}
						v.action(func() error { return v.Search(query) })
					})
				}
			})
		})
	})
	gui.Show(func() bool { return status.Get().query != "" }, func() {
		gui.Row().Style(style.Width(content), style.Gap(10), style.Align(style.Center)).Children(func() {
			if v.Recent != nil {
				v.Recent(true)
			}
			basic.Text(func() string { return "「" + status.Get().query + "」" }).Key("search-submitted").Style(style.Width(0), style.Grow(1), style.SingleLine(true), basic.Section).TooltipTruncated()
			basic.Text(func() string {
				s := status.Get()
				if s.page <= 0 || s.total <= 0 {
					return ""
				}
				return fmt.Sprintf("已加载 %d / %d 页", s.page, s.total)
			}).Style(basic.Caption)
		})
	})
	gui.Show(func() bool { return status.Get().showFilters }, func() {
		gui.DynamicOn(func() [2]int { s := status.Get(); return [2]int{s.filter, s.order} }, func(current [2]int) {
			gui.Row().Style(style.Width(content), style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				navigation.DurationFilters(current[0], false, func(filter int) { v.changeFilter(status, filter, current[1]) })
				basic.Spacer()
				basic.Text("已加载结果").Style(basic.Caption)
				basic.ToolbarGroup().Children(func() {
					for order, name := range []string{"综合", "最新", "播放量"} {
						active := order == current[1]
						b := navigation.Choice(name, func() bool { return active }).Style(style.PaddingX(8))
						b.OnClick(func() { v.changeFilter(status, current[0], order) })
					}
				})
			})
		})
	})
}
