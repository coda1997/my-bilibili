package browse

import (
	"fmt"
	"slices"
	"strconv"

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

type LiveSection uint8

const (
	LiveRecommendSection LiveSection = iota
	LiveFollowingSection
)

type LiveState struct {
	Section             LiveSection
	Page                *catalog.LiveListPage
	Generation          uint64
	Loading             bool
	LoadingMore, Capped bool
	Error               catalog.Code
	MoreError           catalog.Code
	Covers              video.Images
}

type LiveAction struct {
	Section        LiveSection
	SwitchSection  bool
	RoomID         int64
	LoadMore       bool
	Refresh, Retry bool
}

type LiveOptions struct {
	Wake        func()
	OpenCreator func(int64) error
	SignedIn    bool
	SignIn      func()
	Do          func(LiveState, LiveAction) error
}

type liveScroll struct {
	page   *catalog.LiveListPage
	scroll *gui.ScrollState
}

type Live struct {
	section              LiveSection
	state                LiveState
	positions            map[LiveSection]liveScroll
	scroll               *gui.ScrollState
	pitch, height        float32
	columns              int
	visible              bool
	opening              video.Opening
	restore              *Bookmark
	focused, reflowFocus catalog.VideoID
	anchor               Bookmark
	anchorY              float32
	reflow               bool
	focusFallback        bool
	batch                uint64
}

func liveVideoID(roomID int64) catalog.VideoID {
	return catalog.VideoID("live:" + strconv.FormatInt(roomID, 10))
}

func liveRoomSummary(room catalog.LiveRoom) catalog.Summary {
	return catalog.Summary{
		ID:        liveVideoID(room.RoomID),
		Title:     room.Title,
		Creator:   room.Creator,
		CreatorID: room.CreatorID,
		CoverID:   room.CoverID,
		AvatarID:  room.AvatarID,
		Views:     room.Online,
	}
}

func LiveStatusLabel(status catalog.LiveStatus) string {
	switch status {
	case catalog.LiveStreaming:
		return "直播中"
	case catalog.LiveRound:
		return "轮播中"
	default:
		return "未开播"
	}
}

func liveRoomStat(room catalog.LiveRoom) string {
	if room.WatchedText != "" {
		return room.WatchedText
	}
	if room.Online > 0 {
		return format.ShortCount(room.Online) + " 人气"
	}
	return ""
}

func (l *Live) Section() LiveSection { return l.section }

func (l *Live) SetSection(section LiveSection) {
	if l.section == section {
		return
	}
	l.section = section
}

func (l *Live) State() LiveState { return l.state }

func (l *Live) Update(state LiveState) bool {
	if l.state == state {
		return false
	}
	if l.state.Page != state.Page || l.state.Section != state.Section {
		previous := l.state
		if state.Page == nil && previous.Page == nil && previous.Section != state.Section {
			l.positions = nil
		} else if previous.Section != state.Section && previous.Page != nil {
			if l.positions == nil {
				l.positions = make(map[LiveSection]liveScroll)
			}
			l.positions[previous.Section] = liveScroll{previous.Page, l.scroll}
		}
		scroll := gui.NewScrollState()
		if saved, ok := l.positions[state.Section]; ok && saved.page == state.Page {
			scroll = saved.scroll
		}
		delete(l.positions, state.Section)
		if previous.Page == nil || state.Page == nil || previous.Section != state.Section || previous.Generation != state.Generation {
			l.batch++
			l.scroll = scroll
			l.anchor = Bookmark{}
			l.focused, l.reflowFocus, l.reflow = "", "", false
			if previous.Section != state.Section || previous.Page != nil {
				l.restore = nil
			}
		} else {
			l.batch++
		}
	}
	l.state = state
	return true
}

func (l *Live) Reset() {
	l.section = LiveRecommendSection
	l.state = LiveState{}
	l.positions = nil
	l.scroll = nil
	l.Hide()
	l.batch++
}

func (l *Live) Opening() (Bookmark, video.Opening) {
	mark := l.Bookmark()
	mark.Focus = l.opening.Card.ID
	return mark, l.opening
}

func (l *Live) Restore(mark Bookmark) { l.restore = &mark }

func (l *Live) PrepareReflow() {
	l.reflow = true
	l.reflowFocus = l.focused
}

func (l *Live) Hide() {
	l.focused, l.reflowFocus, l.reflow = "", "", false
	l.anchor = Bookmark{}
	l.visible, l.focusFallback = false, false
	l.restore = nil
}

func (l *Live) rooms() []catalog.LiveRoom {
	if l.state.Page == nil {
		return nil
	}
	return l.state.Page.Rooms
}

func (l *Live) index(id catalog.VideoID) int {
	return slices.IndexFunc(l.rooms(), func(room catalog.LiveRoom) bool { return liveVideoID(room.RoomID) == id })
}

func (l *Live) Bookmark() Bookmark {
	mark := Bookmark{pitch: l.pitch, Columns: l.columns}
	rooms := l.rooms()
	if l.scroll != nil && l.pitch > 0 && l.columns > 0 && len(rooms) > 0 {
		offset := basic.ScrollOffset(l.scroll)
		row := min(max(0, int((offset-video.GridTop)/l.pitch)), (len(rooms)-1)/l.columns)
		if offset >= video.GridTop+float32(row+1)*l.pitch-video.Gap && (row+1)*l.columns < len(rooms) {
			row++
		}
		mark.Anchor = liveVideoID(rooms[row*l.columns].RoomID)
		mark.offset = offset - video.GridTop - float32(row)*l.pitch
	}
	return mark
}

func (l *Live) VisibleCoverIDs() []string {
	var ids []string
	rooms := l.rooms()
	if !l.visible || l.scroll == nil || l.columns == 0 || l.pitch <= 0 || len(rooms) == 0 {
		return ids
	}
	offset := l.scroll.Y()
	for index := max(0, int((offset-video.GridTop)/l.pitch)) * l.columns; index < len(rooms) && len(ids) < 20; index++ {
		top := video.GridTop + float32(index/l.columns)*l.pitch
		if top-offset >= l.height {
			break
		}
		cover := rooms[index].CoverID
		if top+l.pitch-video.Gap > offset && cover != "" && !slices.Contains(ids, cover) {
			ids = append(ids, cover)
		}
	}
	return ids
}

func (l *Live) NearbyCoverIDs() []string {
	rooms := l.rooms()
	if !l.visible || l.scroll == nil || l.columns <= 0 || l.pitch <= 0 || len(rooms) == 0 {
		return nil
	}
	bottom := l.scroll.Y() + l.height
	for i := max(0, int((bottom-video.GridTop)/l.pitch)) * l.columns; i < len(rooms); i += l.columns {
		if video.GridTop+float32(i/l.columns)*l.pitch < bottom {
			continue
		}
		var ids []string
		for _, room := range rooms[i:min(i+l.columns, len(rooms))] {
			if room.CoverID != "" {
				ids = append(ids, room.CoverID)
			}
		}
		return ids
	}
	return nil
}

func (l *Live) Render(width, height float32, closing bool, opts LiveOptions) {
	state := l.state
	activeSection := l.section
	busy := closing || state.Loading || state.LoadingMore
	followingLabel := "关注正在直播"
	if state.Section == LiveFollowingSection && state.Page != nil && state.Page.LiveCount > 0 {
		followingLabel = fmt.Sprintf("关注直播 (%d)", state.Page.LiveCount)
	}
	gui.Column().Key("client-live-pane").Style(style.Width(width), style.Height(height)).Children(func() {
		header := float32(44)
		gui.Row().Style(style.Width(width), style.Height(header), style.PaddingX(video.Padding), style.Align(style.Center), style.Gap(8)).Children(func() {
			basic.ContentTabs("直播分类").Children(func() {
				tabs := []struct {
					section LiveSection
					label   string
					key     string
				}{
					{LiveRecommendSection, "推荐直播", "live-tab-recommend"},
					{LiveFollowingSection, followingLabel, "live-tab-following"},
				}
				for _, item := range tabs {
					selected := activeSection == item.section
					navigation.Tab(item.label, 108, func() bool { return selected }).Key(item.key).Disabled(closing).OnClick(func() {
						if l.section == item.section {
							return
						}
						l.section = item.section
						if opts.Do != nil {
							_ = opts.Do(state, LiveAction{Section: item.section, SwitchSection: true})
						}
					})
				}
			})
			basic.Spacer()
			if state.Section == activeSection && state.Loading {
				if state.Page == nil {
					basic.LoadingLabel("正在加载直播…")
				} else {
					basic.Spinner().Label("正在刷新直播").Style(style.Size(15))
				}
			}
			canRefresh := activeSection == LiveRecommendSection || opts.SignedIn
			if canRefresh {
				basic.IconButton("live-refresh", "刷新直播", basic.RefreshIcon).Disabled(busy || opts.Do == nil).OnClick(func() {
					if opts.Do != nil {
						_ = opts.Do(state, LiveAction{Section: activeSection, Refresh: true})
					}
				})
			}
		})
		remaining := max(1, height-header)
		if activeSection == LiveFollowingSection && !opts.SignedIn {
			l.visible = false
			if closing {
				feedback.Centered(width, remaining, nil, "正在关闭…")
				return
			}
			feedback.Centered(width, remaining, basic.AccountIcon, "登录后查看关注主播的直播").Children(func() {
				basic.Button("前往登录", basic.SecondaryAction).Key("live-sign-in").Style(style.Height(34), style.Width(114)).OnClick(opts.SignIn)
			})
			return
		}
		if state.Section != activeSection {
			l.visible = false
			feedback.Centered(width, remaining, nil, "正在准备直播列表…")
			return
		}
		if state.Error != catalog.None && !state.Loading {
			remaining = max(1, remaining-44)
			gui.Row().Style(style.Width(width), style.Height(44), style.PaddingX(video.Padding), style.Gap(12), style.Align(style.Center)).Children(func() {
				basic.Text(feedback.ContentMessage(state.Error)).Key("live-error").Style(style.MaxWidth(max(1, width-150)), basic.Secondary)
				feedback.Retry("live-retry", "重试").Style(style.Height(30)).Disabled(busy || opts.Do == nil).OnClick(func() {
					if opts.Do != nil {
						_ = opts.Do(state, LiveAction{Section: activeSection, Retry: true})
					}
				})
			})
		}
		rooms := l.rooms()
		more := state.Page != nil && state.Page.HasMore
		if len(rooms) == 0 && (!more || state.Loading || state.Error != catalog.None) {
			l.visible = false
			switch {
			case state.Loading:
				feedback.Skeleton(width, remaining, false)
			case state.Error != catalog.None:
				return
			case activeSection == LiveFollowingSection:
				feedback.Centered(width, remaining, basic.LiveIcon, "关注的主播暂未开播")
			default:
				feedback.Centered(width, remaining, basic.LiveIcon, "暂无推荐直播")
			}
			return
		}
		var footer *continuation
		if activeSection == LiveFollowingSection {
			footer = &continuation{paused: true}
			if !state.Loading && state.Error == catalog.None {
				footer = &continuation{loading: state.LoadingMore, capped: state.Capped, err: state.MoreError}
				if state.MoreError != catalog.None && opts.Do != nil {
					footer.retry = func() { _ = opts.Do(state, LiveAction{Section: activeSection, Retry: true}) }
				} else if more && !busy && opts.Do != nil {
					footer.more = func() { _ = opts.Do(state, LiveAction{Section: activeSection, LoadMore: true}) }
				}
			}
		}
		mark := l.restore
		l.renderRooms(width, remaining, closing || state.Loading, rooms, state, opts, footer)
		if state.Loading {
			l.restore = mark
		}
	})
}

func (l *Live) renderRooms(width, height float32, disabled bool, rooms []catalog.LiveRoom, state LiveState, opts LiveOptions, footer *continuation) {
	columns, cardWidth, cardHeight, coverHeight := video.Dimensions(width, false)
	pitch := cardHeight + video.Gap
	if l.scroll == nil {
		l.scroll = gui.NewScrollState()
	}
	navigation.WakeOnScroll(l.scroll, opts.Wake)
	mark := l.restore
	if mark == nil && l.columns != 0 && (columns != l.columns || pitch != l.pitch) {
		previous := l.Bookmark()
		if l.anchor.Anchor != "" && basic.AtScrollTarget(l.scroll, l.anchorY) {
			previous = l.anchor
		}
		mark = &previous
	}
	l.visible, l.height, l.pitch, l.columns = true, height, pitch, columns
	l.restore = nil
	reflow, reflowFocus := l.reflow, l.reflowFocus
	l.reflow, l.reflowFocus = false, ""
	focus := -1
	if mark != nil {
		focus = l.index(mark.Focus)
		l.focusFallback = mark.Focus != "" && focus == -1
		if anchor := l.index(mark.Anchor); anchor >= 0 {
			if focus < 0 || mark.Columns == columns && mark.pitch == pitch {
				offset := mark.offset
				if offset > 0 && pitch != mark.pitch {
					offset *= (pitch - video.Gap) / (mark.pitch - video.Gap)
				}
				l.anchor = *mark
				l.anchor.Focus = ""
				l.anchorY = video.GridTop + float32(anchor/columns)*pitch + offset
				l.scroll.ScrollTo(0, l.anchorY)
			} else {
				l.anchor = Bookmark{}
				l.scroll.ScrollTo(0, float32(focus/columns)*pitch)
			}
		}
	}
	var reveal style.Attr
	anchorIndex, focusedIndex := -1, -1
	if reflow {
		reveal = basic.Reflow()
		anchorIndex, focusedIndex = l.index(l.anchor.Anchor), l.index(reflowFocus)
	}
	rows := make([]int, 0, len(rooms)/columns+2)
	for start := 0; start < len(rooms); start += columns {
		rows = append(rows, start)
	}
	if footer != nil {
		rows = append(rows, len(rooms))
	}
	list := gui.List(rows, func(start int) int { return start }, func(start int, _ gui.ListRow) {
		if start == len(rooms) {
			footer.render(width, disabled)
			return
		}
		row := gui.Row().Style(style.Gap(video.Gap), style.Height(pitch), style.Padding(video.GridTop, video.Padding, video.Gap-video.GridTop, video.Padding))
		contains := func(index int) bool { return index >= start && index < start+columns }
		if reflow && !contains(anchorIndex) && !contains(focusedIndex) {
			row.Style(reveal)
		}
		row.Children(func() {
			for index := start; index < min(start+columns, len(rooms)); index++ {
				room := rooms[index]
				id := liveVideoID(room.RoomID)
				l.roomCard(room, state, opts, cardWidth, cardHeight, coverHeight, disabled, index == focus, id == reflowFocus)
				if index == focus {
					focus = -1
				}
				if id == reflowFocus {
					reflowFocus = ""
				}
			}
		})
	}).RowHeight(pitch).Overscan(1).RowLabel(func(start int) string {
		if start == len(rooms) {
			return "列表底部"
		}
		return fmt.Sprintf("第 %d 行", start/columns+1)
	})
	list.Key("client-live-grid").Label("直播列表").Style(style.Width(width), style.Height(height)).TrackScroll(l.scroll).TabStop(false)
	basic.ScrollEdge(list.Element, l.scroll)
	if l.focusFallback {
		l.focusFallback = false
		list.AutoFocus()
	}
	if footer != nil && !disabled && !footer.loading && footer.err == catalog.None && footer.more != nil {
		list.NearEnd(1).EndReached(func(int) {
			if list.Valid() && l.visible {
				footer.more()
			}
		})
	}
}

func (l *Live) roomCard(room catalog.LiveRoom, state LiveState, opts LiveOptions, width, height, coverHeight float32, disabled, focus, keepFocus bool) {
	batch := l.batch
	id := liveVideoID(room.RoomID)
	statusLabel := LiveStatusLabel(room.Status)
	label := fmt.Sprintf("%s · %s · %s", room.Title, room.Creator, statusLabel)
	item := basic.Action(basic.Card).Key(fmt.Sprintf("live-room-%d", room.RoomID)).
		Style(style.Width(width), style.Height(height), basic.ContentBackground).
		Role(gui.RoleButton).Label(label).FocusRing(true).FocusRingOffset(-1)
	if stat := liveRoomStat(room); stat != "" {
		item.Description(stat)
	}
	var thumbnail gui.Element
	item.Children(func() {
		gui.Column().Style(style.Width(width), style.Height(height), style.Gap(9)).Children(func() {
			thumbnail = video.Cover(state.Covers, room.CoverID, width, coverHeight).Children(func() {
				basic.Text(statusLabel).Style(style.Position(style.Absolute), style.Top(6), style.Left(6), basic.Badge, basic.MediaCaption)
				if width >= 180 {
					if stat := liveRoomStat(room); stat != "" {
						basic.Text(stat).Style(style.Position(style.Absolute), style.Bottom(6), style.Left(6), style.MaxWidth(max(1, width-96)), style.SingleLine(true), basic.Badge, basic.MediaCaption).TooltipTruncated()
					}
				}
				if room.AreaName != "" {
					basic.Text(room.AreaName).Style(style.Position(style.Absolute), style.Bottom(6), style.Right(6), style.MaxWidth(88), style.SingleLine(true), basic.Badge, basic.MediaCaption).TooltipTruncated()
				}
			})
			gui.Row().Style(style.Width(width), style.Gap(9), style.Align(style.Start)).Children(func() {
				creator.Action(room.Creator, room.CreatorID, opts.OpenCreator, true, func() {
					creator.Avatar(state.Covers, room.AvatarID, room.Creator, 28)
				})
				textWidth := max(width-38, 1)
				gui.Column().Style(style.Width(textWidth), style.Gap(4)).Children(func() {
					video.Title(room.Title, textWidth)
					creator.Action(room.Creator, room.CreatorID, opts.OpenCreator, false, func() {
						basic.Text(room.Creator).Style(style.MaxWidth(textWidth), style.SingleLine(true), basic.Caption).TooltipTruncated()
					})
				})
			})
		})
	})
	item.Disabled(disabled || opts.Do == nil)
	item.OnFocus(func(on bool) {
		if on {
			l.focused = id
		} else if l.focused == id {
			l.focused = ""
		}
	})
	if focus {
		basic.RestoreFocus(item)
	} else if keepFocus {
		item.AutoFocus(gui.FocusOptions{PreventScroll: true})
	}
	item.OnClick(func() {
		if !l.visible || l.batch != batch || opts.Do == nil {
			return
		}
		l.opening = video.FromCard(liveRoomSummary(room), state.Covers, thumbnail)
		_ = opts.Do(state, LiveAction{Section: state.Section, RoomID: room.RoomID})
		l.opening = video.Opening{}
	})
}
