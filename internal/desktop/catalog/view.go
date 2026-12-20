// Package catalogview presents discovery without owning source or window work.
package catalogview

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
)

type Controller interface {
	State() catalog.SearchState
	Search(string) error
	NextPage() error
	Retry() error
}

type CoverRenderer interface {
	Render(*gui.Context, string, float32, float32)
}

type revisionSource interface {
	SearchRevision() (uint64, catalog.SearchPhase)
}

type View struct {
	Wake           func()
	Recent         func(bool)
	Author         func(CoverRenderer, catalog.Summary, float32)
	Progress       map[catalog.VideoID]controls.Progress
	controller     Controller
	open           func(catalog.Entry) error
	covers         CoverRenderer
	listQuery      string
	filter, order  int
	SetQuery       func(string)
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
	opening        catalog.VideoID
	restore        catalog.VideoID
}

type searchStatus struct {
	query                                  string
	page, total, filter, order             int
	initial, showFilters                   bool
	loading                                bool
	message, sourceError, actionError      string
	retryDisabled, nextDisabled            bool
	loadingMore, atLimit, hasRows, hasNext bool
}

func New(controller Controller, open func(catalog.Entry) error, covers CoverRenderer) (*View, error) {
	if controller == nil || open == nil || covers == nil {
		return nil, catalog.Invalid
	}
	return &View{controller: controller, open: open, covers: covers, scroll: gui.NewScrollState()}, nil
}

func contentError(code catalog.Code) string {
	switch code {
	case catalog.None:
		return ""
	case catalog.Invalid:
		return "输入内容不符合要求，请检查后重试。"
	case catalog.Unsupported:
		return "暂不支持此类内容或链接。"
	case catalog.Canceled:
		return "请求已取消。"
	case catalog.Timeout:
		return "请求超时，请重试。"
	case catalog.Network:
		return "网络暂时不可用，请重试。"
	case catalog.Restricted:
		return "当前内容受限，暂时无法查看。"
	case catalog.LoginRequired:
		return "需要登录后才能查看此内容。"
	case catalog.SessionExpired:
		return "登录已失效，请重新登录。"
	case catalog.VerificationRequired:
		return "服务需要进一步验证。"
	case catalog.RateLimited:
		return "请求过于频繁，请稍后重试。"
	case catalog.ServiceUnavailable:
		return "服务暂时不可用，请稍后重试。"
	case catalog.Closed:
		return "当前内容会话已关闭。"
	case catalog.QualityUnavailable:
		return "所选画质暂不可用。"
	default:
		return "当前内容暂不可用，请重试。"
	}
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
		var code catalog.Code
		if errors.As(err, &code) {
			v.actionError = contentError(code)
		} else {
			v.actionError = contentError(catalog.Unavailable)
		}
		if v.actionError == "" {
			v.actionError = contentError(catalog.Unavailable)
		}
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

func (v *View) OpeningResult() catalog.VideoID { return v.opening }

func (v *View) OpeningSummary() (catalog.Summary, CoverRenderer) {
	if v.opening != "" && v.rows != nil {
		for _, item := range v.rows.Peek() {
			if item.ID == v.opening {
				return item, v.covers
			}
		}
	}
	return catalog.Summary{}, nil
}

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
	results := controls.FilterDuration(state.Results, v.filter)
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
		if !status.hasRows && status.showFilters {
			status.message = "已加载的结果中暂无「" + controls.DurationLabel(v.filter) + "」的视频"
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
	danger := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.Danger))
	button := style.Of(style.Width(content), style.Height(32))
	gui.Column().Key("client-discovery").Style(style.Width(max(width, 1)), style.Height(max(height, 1)), style.Padding(12), style.Gap(10)).Children(func() {
		v.searchHeader(status, content)
		gui.Show(func() bool { return status.Get().actionError != "" }, func() {
			gui.Text(func() string { return status.Get().actionError }).Key("client-action-error").Style(danger)
		})
		gui.Show(func() bool { return !status.Get().initial && status.Get().message != "" }, func() {
			gui.Row().Style(style.Width(content), style.Height(height*.45), style.Gap(9), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				gui.Show(func() bool { return status.Get().loading }, func() {
					gui.Spinner().Label("正在搜索").Style(style.Size(16))
				})
				gui.Text(func() string { return status.Get().message }).Key("client-search-state").Style(style.MaxWidth(max(1, content-26)), style.FontSize(14), style.TextColor(style.Palette.Text))
			})
		})
		retry := func(label string, size style.Attr) {
			gui.Text(func() string { return status.Get().sourceError }).Key("client-search-error").Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			gui.Button(label).Key("client-retry-search").Style(size).Disabled(func() bool { return status.Get().retryDisabled }).OnClick(func() {
				v.action(func() error { return v.controller.Retry() })
			})
		}
		gui.Show(func() bool { return status.Get().sourceError != "" && status.Get().page == 0 }, func() {
			retry("重试搜索", button)
		})
		list := gui.List(rows, func(value catalog.Summary) catalog.VideoID { return value.ID }, func(value catalog.Summary, _ gui.ListRow) {
			if v.status == status && !v.hidden {
				v.renderRow(c, value, content)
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
				list.ScrollTo(index, 0)
			}
		}
		list.TrackScroll(v.scroll)
		controls.WakeOnScroll(v.scroll, v.Wake)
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
	next := gui.ButtonBase().Label("加载下一页").Key("client-next-page").Style(size, style.Radius(10), style.Background(style.Palette.Surface),
		style.Align(style.Center), style.Justify(style.Center), controls.BrowseInteraction).Disabled(func() bool { return status.Get().nextDisabled })
	next.Children(func() {
		gui.DynamicOn(status.Get, func(current searchStatus) {
			label := style.Of(style.FontSize(13), style.TextColor(style.Palette.Text))
			switch {
			case current.loadingMore:
				controls.LoadingLabel("正在加载下一页…")
			case current.atLimit:
				gui.Text("已达到本次搜索的显示上限。").Key("client-search-limit").Style(label)
			case !current.hasNext:
				gui.Text("已显示全部结果").Style(label)
			default:
				gui.Text("加载下一页").Style(label)
			}
		})
	})
	next.OnClick(func() { v.action(func() error { return v.controller.NextPage() }) })
}

func (v *View) renderRow(ctx *gui.Context, value catalog.Summary, content float32) {
	thumb := min(float32(176), content*.4)
	textWidth := max(content-thumb-28, 1)
	button := gui.ButtonBase().Label("播放视频").Key(fmt.Sprintf("client-result-%s", value.ID)).
		Style(style.Width(content), style.MinHeight(86), style.Padding(7), style.Gap(14), style.Align(style.Center), style.Radius(12),
			controls.BrowseInteraction)
	button.Description(value.Title + " · " + value.Creator + " · " + controls.Clock(value.Duration) + " · " + v.Progress[value.ID].Label)
	button.Children(func() {
		gui.Box().Style(style.Width(thumb), style.Height(thumb*9/16), style.Radius(9), style.Overflow(style.Clip)).Children(func() {
			v.covers.Render(ctx, value.CoverID, thumb, thumb*9/16)
			v.Progress[value.ID].Draw(thumb)
			if value.Duration > 0 {
				gui.Text(controls.Clock(value.Duration)).Style(style.Position(style.Absolute), style.Right(5), style.Bottom(5), style.Padding(2, 5), style.FontSize(11), style.Radius(4), style.Background(style.RGBA(0, 0, 0, .7)), style.TextColor(style.Hex("#ffffff")))
			}
		})
		gui.Column().Style(style.Width(textWidth), style.Gap(6)).Children(func() {
			gui.Text(value.Title).Style(style.Width(textWidth), controls.VideoTitle).TooltipTruncated()
			if v.Author != nil {
				v.Author(v.covers, value, textWidth)
			} else {
				gui.Text(value.Creator).Style(controls.Caption, style.MaxWidth(textWidth), style.SingleLine(true)).TooltipTruncated()
			}
			date, exact := controls.PublicationDate(value.Published, time.Now())
			gui.Row().Style(style.Width(textWidth), style.Gap(10), style.Align(style.Center)).Children(func() {
				if date != "" {
					gui.Text(date).Tooltip(exact).Style(controls.Caption)
				}
				if value.Views > 0 {
					gui.Text(controls.ViewCount(value.Views)).Style(controls.Caption)
				}
				if progress := v.Progress[value.ID].Label; progress != "" {
					gui.Text(progress).Style(style.Width(0), style.Grow(1), style.SingleLine(true), controls.Caption).TooltipTruncated()
				}
			})
		})
	})
	if v.restore != "" && v.restore == value.ID {
		v.restore = ""
		button.AutoFocus(gui.FocusOptions{PreventScroll: true})
	}
	button.OnClick(func() {
		v.opening = value.ID
		v.action(func() error { return v.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(value.ID)}) })
		v.opening = ""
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
	v.Progress, v.SetQuery, v.Recent, v.Author = nil, nil, nil, nil
	v.rows, v.list, v.status, v.scroll, v.actionError = nil, nil, nil, nil, ""
}

var Suggestions = []string{"美食制作", "游戏实况", "旅行记录", "科普"}

func (v *View) searchHeader(status *gui.Signal[searchStatus], content float32) {
	gui.Show(func() bool { return status.Get().initial }, func() {
		gui.Column().Style(style.Width(content), style.Height(300), style.Align(style.Center), style.Justify(style.Center), style.Gap(16)).Children(func() {
			gui.Text(func() string { return status.Get().message }).Key("client-search-state").Style(controls.PageTitle)
			if v.Recent != nil {
				v.Recent(false)
			}
			gui.Row().Style(style.Width(content), style.Justify(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
				for _, query := range Suggestions {
					gui.Button(query).Style(style.Height(30)).OnClick(func() {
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
			gui.Text(func() string { return "「" + status.Get().query + "」" }).Key("search-submitted").Style(style.Width(0), style.Grow(1), style.SingleLine(true), style.FontSize(15), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text)).TooltipTruncated()
			gui.Text(func() string {
				s := status.Get()
				if s.page <= 0 || s.total <= 0 {
					return ""
				}
				return fmt.Sprintf("已加载 %d / %d 页", s.page, s.total)
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
	})
	gui.Show(func() bool { return status.Get().showFilters }, func() {
		gui.DynamicOn(func() [2]int { s := status.Get(); return [2]int{s.filter, s.order} }, func(current [2]int) {
			change := func(filter, order int) {
				if v.status != status || v.hidden {
					return
				}
				v.filter, v.order = filter, order
				v.scroll.ScrollTo(0, 0)
				v.Refresh()
			}
			gui.Row().Style(style.Width(content), style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				controls.DurationFilters(current[0], false, func(filter int) { change(filter, current[1]) })
				gui.Box().Style(style.Grow(1))
				gui.Text("已加载结果").Style(controls.Caption)
				controls.ToolbarGroup().Children(func() {
					for order, name := range []string{"综合", "最新", "播放量"} {
						active := order == current[1]
						b := gui.ButtonBase().Label(name).AccessSelected(active).Style(style.PaddingX(8), controls.Segment(func() bool { return active }))
						b.Children(func() { gui.Text(name).Style(style.FontSize(13), style.TextColor(style.Palette.Text)) })
						b.OnClick(func() { change(current[0], order) })
					}
				})
			})
		})
	})
}
