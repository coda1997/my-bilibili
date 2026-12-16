// Package catalogview presents discovery without owning source or window work.
package catalogview

import (
	"errors"
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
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

type View struct {
	controller     Controller
	open           func(catalog.Entry) error
	covers         CoverRenderer
	listQuery      string
	list           *gui.ListElement[catalog.Summary, catalog.VideoID]
	scroll         *gui.ScrollState
	paneSize       gui.Size
	first, last    int
	rows           *gui.Signal[[]catalog.Summary]
	status         *gui.Signal[searchStatus]
	phase          catalog.SearchPhase
	actionError    string
	hidden, closed bool
	opening        catalog.VideoID
	restore        catalog.VideoID
}

type searchStatus struct {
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
	return !v.closed && v.controller.State().Phase != catalog.SearchClosed
}

func (v *View) Search(query string) error {
	if v.closed {
		return catalog.Closed
	}
	err := v.controller.Search(query)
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

func (v *View) RestoreResult(id catalog.VideoID) bool {
	if v.closed || id == "" {
		return false
	}
	v.restore = id
	return true
}

func (v *View) snapshot() ([]catalog.Summary, searchStatus) {
	state := v.controller.State()
	if state.Query != v.listQuery || state.Phase == catalog.SearchLoading && v.phase != catalog.SearchLoading {
		v.scroll.ScrollTo(0, 0)
		v.first, v.last = 0, 0
	}
	v.listQuery, v.phase = state.Query, state.Phase
	status := searchStatus{
		sourceError: contentError(state.Error), actionError: v.actionError,
		loadingMore: state.LoadingMore, atLimit: state.AtLimit, hasRows: len(state.Results) > 0,
		retryDisabled: state.LoadingMore || state.Phase == catalog.SearchLoading || state.Phase == catalog.SearchClosed,
		hasNext:       state.Phase == catalog.SearchReady && !state.AtLimit && state.Page < state.TotalPages,
	}
	status.nextDisabled = !status.hasNext || state.LoadingMore || state.Error != catalog.None
	switch state.Phase {
	case catalog.SearchInitial:
		status.message = "输入关键词搜索，或直接打开视频链接。"
	case catalog.SearchLoading:
		status.message = "正在搜索…"
	case catalog.SearchReady:
		if !status.hasRows && !status.hasNext {
			status.message = "没有找到相关视频。"
		} else if !status.hasRows && !status.loadingMore {
			status.message = "本页没有可播放的视频。"
		}
	case catalog.SearchClosed:
		status.message = "当前内容会话已关闭。"
	}
	return state.Results, status
}

func (v *View) Refresh() {
	if v.closed || v.hidden || v.status == nil {
		return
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
	muted := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	danger := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.Danger))
	button := style.Of(style.Width(content), style.Height(32))
	gui.Column().Key("client-discovery").Style(style.Width(max(width, 1)), style.Height(max(height, 1)), style.Padding(12), style.Gap(10)).Children(func() {
		gui.Show(func() bool { return status.Get().actionError != "" }, func() {
			gui.Text(func() string { return status.Get().actionError }).Key("client-action-error").Style(danger)
		})
		gui.Show(func() bool { return status.Get().message != "" }, func() {
			gui.Text(func() string { return status.Get().message }).Key("client-search-state").Style(muted)
		})
		gui.Show(func() bool { return status.Get().sourceError != "" }, func() {
			gui.Text(func() string { return status.Get().sourceError }).Key("client-search-error").Style(danger)
			gui.Button("重试搜索").Key("client-retry-search").Style(button).Disabled(func() bool { return status.Get().retryDisabled }).OnClick(func() {
				v.action(func() error { return v.controller.Retry() })
			})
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
		gui.Show(func() bool { return status.Get().loadingMore }, func() {
			gui.Text("正在加载下一页…").Style(muted)
		})
		gui.Show(func() bool { return status.Get().atLimit }, func() {
			gui.Text("已达到本次搜索的显示上限。").Key("client-search-limit").Style(muted)
		})
		gui.Show(func() bool { return status.Get().hasRows || status.Get().hasNext }, func() {
			gui.Button("加载下一页").Key("client-next-page").Style(button).Disabled(func() bool { return status.Get().nextDisabled }).OnClick(func() {
				v.action(func() error { return v.controller.NextPage() })
			})
		})
	})
}

func (v *View) renderRow(ctx *gui.Context, value catalog.Summary, content float32) {
	thumb := min(float32(176), content*.4)
	textWidth := max(content-thumb-28, 1)
	button := gui.ButtonBase().Label("播放视频").Key(fmt.Sprintf("client-result-%s", value.ID)).Tooltip(value.Title).
		Style(style.Width(content), style.MinHeight(86), style.Padding(7), style.Gap(14), style.Align(style.Center), style.Radius(12),
			style.Hover(style.Background(style.Palette.SurfaceHover)))
	button.Children(func() {
		gui.Box().Style(style.Width(thumb), style.Height(thumb*9/16), style.Radius(9), style.Overflow(style.Clip)).Children(func() {
			v.covers.Render(ctx, value.CoverID, thumb, thumb*9/16)
		})
		gui.Column().Style(style.Width(textWidth), style.Gap(6)).Children(func() {
			gui.Text(value.Title).Style(style.Width(textWidth), style.MaxLines(2), style.FontSize(14),
				style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
			gui.Text(value.Creator).Style(style.Width(textWidth), style.SingleLine(true), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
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
	v.rows, v.list, v.status, v.scroll, v.actionError = nil, nil, nil, nil, ""
}
