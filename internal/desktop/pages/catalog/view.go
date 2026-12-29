// Package catalogview presents discovery without owning source or window work.
package catalogview

import (
	"fmt"
	"slices"
	"strconv"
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
	SearchWithOptions(string, catalog.SearchOptions) error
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
	controller     Controller
	open           func(catalog.Entry) error
	covers         video.Covers
	listQuery      string
	options        catalog.SearchOptions
	SetQuery       func(string)
	Typing         func() bool
	EditQuery      func(string)
	list           *gui.ListElement[searchRow, rowID]
	scroll         *gui.ScrollState
	paneSize       gui.Size
	first, last    int
	rows           *gui.Signal[[]searchRow]
	status         *gui.Signal[searchStatus]
	phase          catalog.SearchPhase
	revision       uint64
	actionError    string
	hidden, closed bool
	opening        video.Opening
	restore        catalog.VideoID
}

type searchRow struct {
	video   catalog.Summary
	creator catalog.Creator
	live    catalog.LiveRoom
}

type rowID struct {
	video   catalog.VideoID
	creator int64
	live    int64
}

type searchStatus struct {
	query                                  string
	options                                catalog.SearchOptions
	page, count                            int
	initial, noMatches                     bool
	loading                                bool
	message, sourceError, actionError      string
	retryDisabled                          bool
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
	v.actionError = ""
	err := v.controller.SearchWithOptions(query, v.options)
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

func (v *View) snapshot() ([]searchRow, searchStatus) {
	if source, ok := v.controller.(revisionSource); ok {
		v.revision, _ = source.SearchRevision()
	}
	state := v.controller.State()
	if state.Query != v.listQuery || state.Options != v.options || state.Phase == catalog.SearchLoading && v.phase != catalog.SearchLoading {
		v.scroll.ScrollTo(0, 0)
		v.first, v.last = 0, 0
	}
	v.listQuery, v.phase = state.Query, state.Phase
	if state.Phase != catalog.SearchInitial {
		v.options = state.Options
	}
	results := make([]searchRow, 0, len(state.Results)+len(state.Creators)+len(state.LiveRooms))
	for _, video := range state.Results {
		results = append(results, searchRow{video: video})
	}
	for _, creator := range state.Creators {
		results = append(results, searchRow{creator: creator})
	}
	for _, room := range state.LiveRooms {
		results = append(results, searchRow{live: room})
	}
	status := searchStatus{
		query: state.Query, page: state.Page, count: len(results),
		options: v.options, initial: state.Phase == catalog.SearchInitial,
		sourceError: contentError(state.Error), actionError: v.actionError,
		loadingMore: state.LoadingMore, atLimit: state.AtLimit, hasRows: len(results) > 0,
		retryDisabled: state.LoadingMore || state.Phase == catalog.SearchLoading || state.Phase == catalog.SearchClosed,
		hasNext:       state.Phase == catalog.SearchReady && !state.AtLimit && state.Page < state.TotalPages,
	}
	switch state.Phase {
	case catalog.SearchInitial:
		status.message = "输入关键词搜索，或直接打开视频、直播链接。"
	case catalog.SearchLoading:
		status.loading = true
		status.message = "正在搜索…"
	case catalog.SearchReady:
		if status.hasRows || status.loadingMore || state.Error != catalog.None {
			break
		}
		status.noMatches = state.Page >= state.TotalPages
		switch {
		case status.hasNext:
			status.message = "本页暂无结果，可继续加载。"
		case !status.noMatches:
			status.message = "已加载的页面中暂无结果。"
		case v.options.Creators:
			status.message = "没有找到相关 UP 主。"
		case v.options.Live:
			status.message = "没有找到相关直播间。"
		case status.filtered():
			status.message = "没有符合筛选条件的视频。"
		default:
			status.message = "没有找到相关视频。"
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
		if revision == v.revision && phase == v.phase && last.options == v.options && last.actionError == v.actionError {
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
	rows := gui.NewSignalFunc(results, slices.Equal[[]searchRow])
	v.status, v.rows = status, rows
	gui.OnCleanup(func() {
		if v.status == status {
			v.list, v.status, v.rows = nil, nil, nil
		}
	})
	content := max(width-24, 1)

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
				gui.Show(func() bool {
					s := status.Get()
					return s.noMatches && !s.filtered() && s.query != "" && v.EditQuery != nil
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
			retry("重试搜索", style.Of(style.Width(112), style.Height(32)))
		})
		loadMore := func() {
			s := status.Peek()
			if v.status != status || v.closed || v.hidden || !s.hasNext || s.loadingMore || s.sourceError != "" {
				return
			}
			v.action(v.controller.NextPage)
		}
		list := gui.List(rows, func(row searchRow) rowID { return rowID{row.video.ID, row.creator.ID, row.live.RoomID} }, func(row searchRow, _ gui.ListRow) {
			if v.status == status && !v.hidden {
				if row.creator.ID > 0 {
					v.renderCreator(row.creator, content)
				} else if row.live.RoomID > 0 {
					v.renderLiveRoom(row.live, content)
				} else {
					v.renderRow(row.video, content)
				}
			}
		}).RowLabel(func(row searchRow) string {
			if row.creator.ID > 0 {
				return row.creator.Name
			}
			if row.live.RoomID > 0 {
				return row.live.Title
			}
			return row.video.Title
		})
		list.NearEnd(3).EndReached(func(int) { loadMore() })
		list.Key("client-results").Label("搜索结果").Style(style.Width(content), style.Grow(1), style.Height(0)).TabStop(false)
		v.list = list
		if v.restore != "" {
			index := slices.IndexFunc(results, func(row searchRow) bool {
				return row.video.ID == v.restore || row.live.RoomID > 0 && catalog.VideoID("live:"+strconv.FormatInt(row.live.RoomID, 10)) == v.restore
			})
			if index < 0 {
				v.restore = ""
				list.AutoFocus()
			} else if index < v.first || index >= v.last {
				v.scroll = gui.NewScrollState()
				list.ScrollTo(index, style.Start)
			}
		}
		list.TrackScroll(v.scroll)
		basic.ScrollEdge(list.Element, v.scroll)
		navigation.WakeOnScroll(v.scroll, v.Wake)
		gui.Show(func() bool {
			s := status.Get()
			return s.hasRows || s.hasNext || s.atLimit || s.page > 0 && s.sourceError != ""
		}, func() {
			gui.Row().Role(gui.RoleGroup).Label("加载下一页").Style(style.Width(content), style.MinHeight(32), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
				gui.DynamicOn(status.Get, func(s searchStatus) {
					switch {
					case s.sourceError != "":
						retry("重试加载更多", style.Of(style.Height(32), style.Shrink(0)))
					case s.loadingMore:
						basic.LoadingLabel("正在加载更多…")
					case s.atLimit:
						basic.Text("已达加载上限").Key("client-search-limit").Style(basic.Caption)
					case !s.hasNext:
						basic.Text("已加载全部结果").Style(basic.Caption)
					default:
						// EndReached needs a scroll, which short or filtered lists may not allow.
						basic.Button("加载更多", basic.SecondaryAction).Key("client-next-page").Style(style.Height(32)).OnClick(loadMore)
					}
				})
			})
		})
	})
}

func (v *View) renderCreator(c catalog.Creator, content float32) {
	const size = 56
	width := max(1, content-size-30)
	stats := fmt.Sprintf("%s 粉丝 · %s 投稿 · UID %d", format.ShortCount(c.Fans), format.ShortCount(c.Videos), c.ID)
	b := basic.Action(basic.Card).Key(fmt.Sprintf("search-creator-%d", c.ID)).Label("查看"+c.Name+"的投稿").
		Description(c.Certification+" "+c.Bio+" "+stats).
		Style(style.Width(content), style.Padding(8), style.Gap(14), style.Align(style.Center))
	b.Children(func() {
		images, _ := v.covers.(creator.Avatars)
		creator.Avatar(images, c.AvatarID, c.Name, size)
		gui.Column().Style(style.Width(width), style.Gap(5)).Children(func() {
			gui.Row().Style(style.Width(width), style.Align(style.Center), style.Gap(8)).Children(func() {
				basic.Text(c.Name).Style(style.MaxWidth(width), style.Shrink(1), style.SingleLine(true), basic.Section).TooltipTruncated()
				if c.Certification != "" {
					basic.Text(c.Certification).Style(style.MaxWidth(width*.45), style.SingleLine(true), basic.Caption, basic.BrandInk).TooltipTruncated()
				}
			})
			if c.Bio != "" {
				basic.Text(c.Bio).Style(style.Width(width), style.SingleLine(true), basic.Body).TooltipTruncated()
			}
			basic.Text(stats).Style(style.Width(width), style.SingleLine(true), basic.Caption).TooltipTruncated()
		})
	})
	b.Disabled(v.OpenCreator == nil).OnClick(func() {
		v.action(func() error { return v.OpenCreator(c.ID) })
	})
}

func (v *View) renderRow(value catalog.Summary, content float32) {
	thumb := min(float32(176), content*.4)
	textWidth := max(content-thumb-28, 1)
	button := basic.Action(basic.Card).Label("播放视频").Key(fmt.Sprintf("client-result-%s", value.ID)).
		Style(style.Width(content), style.MinHeight(86), style.Padding(7), style.Gap(14), style.Align(style.Center))
	button.Description(value.Title + " · " + value.Creator + " · " + format.Clock(value.Duration))
	var thumbnail gui.Element
	button.Children(func() {
		thumbnail = video.Thumbnail(v.covers, value, thumb, thumb*9/16, video.Progress{})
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

func (v *View) renderLiveRoom(room catalog.LiveRoom, content float32) {
	thumb := min(float32(176), content*.4)
	textWidth := max(content-thumb-28, 1)
	roomKey := strconv.FormatInt(room.RoomID, 10)
	videoID := catalog.VideoID("live:" + roomKey)
	statusText := "未开播"
	switch room.Status {
	case catalog.LiveStreaming:
		statusText = "直播中"
	case catalog.LiveRound:
		statusText = "轮播中"
	}
	button := basic.Action(basic.Card).Label("打开直播间").Key("search-live-"+roomKey).
		Style(style.Width(content), style.MinHeight(86), style.Padding(7), style.Gap(14), style.Align(style.Center))
	button.Description(room.Title + " · " + room.Creator + " · " + statusText)
	var thumbnail gui.Element
	button.Children(func() {
		thumbnail = video.Cover(v.covers, room.CoverID, thumb, thumb*9/16).Children(func() {
			basic.Text(statusText).Style(style.Position(style.Absolute), style.Top(6), style.Left(6), basic.Badge, basic.MediaCaption)
		})
		gui.Column().Style(style.Width(textWidth), style.Gap(6)).Children(func() {
			video.Title(room.Title, textWidth)
			images, _ := v.covers.(creator.Avatars)
			creator.Byline(images, room.Creator, room.AvatarID, room.CreatorID, v.OpenCreator, textWidth, 24, 7, basic.Caption)
			gui.Row().Style(style.Width(textWidth), style.Gap(10), style.Align(style.Center)).Children(func() {
				if room.AreaName != "" {
					basic.Text(room.AreaName).Style(basic.Caption)
				}
				if room.Online > 0 {
					basic.Text(format.ShortCount(room.Online) + " 人气").Style(basic.Caption)
				}
				basic.Text("房间 " + roomKey).Style(basic.Caption)
			})
		})
	})
	if v.restore != "" && v.restore == videoID {
		v.restore = ""
		basic.RestoreFocus(button)
	}
	button.OnClick(func() {
		summary := catalog.Summary{
			ID: videoID, Title: room.Title, Creator: room.Creator, CreatorID: room.CreatorID,
			CoverID: room.CoverID, AvatarID: room.AvatarID, Views: room.Online,
		}
		v.opening = video.FromCard(summary, v.covers, thumbnail)
		v.action(func() error { return v.Open(catalog.Entry{Kind: catalog.LiveEntry, ID: roomKey}) })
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
		id := rows[index].video.CoverID
		if id == "" {
			id = rows[index].live.CoverID
		}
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
	v.SetQuery, v.Recent, v.OpenCreator = nil, nil, nil
	v.Typing, v.EditQuery = nil, nil
	v.rows, v.list, v.status, v.scroll, v.actionError = nil, nil, nil, nil, ""
}

var Suggestions = []string{"美食制作", "游戏实况", "旅行记录", "科普"}

func (v *View) searchHeader(status *gui.Signal[searchStatus], content float32) {
	v.searchControls(status, content)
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
				if s.page <= 0 {
					return ""
				}
				return fmt.Sprintf("已加载 %d 条", s.count)
			}).Style(basic.Caption)
		})
	})
}
