// Package historyview presents copied history and explicit recovery actions.
package historyview

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
	"my-bilibili/internal/history"
)

type Controller interface {
	State() history.State
	Delete(catalog.PartRef) error
	Clear() error
	ResetCorrupt() error
	Retry() error
}

type Actions struct {
	Continue     func(history.Record) error
	Replay       func(history.Record) error
	RequestClose func(bool)
}

type confirmation uint8

const (
	noConfirmation confirmation = iota
	deleteRecord
	clearRecords
	resetRecords
)

type coverRenderer interface {
	Render(*gui.Context, string, float32, float32)
}

type artwork struct {
	creator, cover string
}

type View struct {
	Wake        func()
	media       map[catalog.VideoID]artwork
	covers      coverRenderer
	controller  Controller
	actions     Actions
	list        *gui.ListElement[catalog.PartRef, catalog.PartRef]
	scroll      *gui.ScrollState
	paneSize    gui.Size
	first, last int
	status      *gui.Signal[historyStatus]
	rows        *gui.Signal[[]history.Record]
	rowRevision uint64
	readyRows   []history.Record
	closing     bool
	confirm     confirmation
	ref         catalog.PartRef
	popup       *gui.Signal[bool]
	actionError string
	closed      bool
	opening     catalog.PartRef
	replay      bool
	restore     catalog.PartRef
	focusReplay bool
}

type historyStatus struct {
	phase                       history.Phase
	message, actionError        string
	mutable, empty, reset, busy bool
	dirty                       bool
}

func New(controller Controller, actions Actions) (*View, error) {
	if controller == nil || actions.Continue == nil || actions.Replay == nil || actions.RequestClose == nil {
		return nil, history.Invalid
	}
	return &View{controller: controller, actions: actions, scroll: gui.NewScrollState()}, nil
}

// Only the current catalog session can resolve its opaque cover IDs.
func (v *View) ResetMedia() {
	v.media = nil
	v.covers = nil
}

func (v *View) RememberVideo(video catalog.Video, covers coverRenderer) {
	if v.closed || video.ID == "" {
		return
	}
	if v.media == nil {
		v.media = make(map[catalog.VideoID]artwork)
	}
	if len(v.media) >= 500 {
		active := make(map[catalog.VideoID]artwork)
		for _, record := range v.controller.State().Records {
			if data, ok := v.media[record.Ref.Video]; ok {
				active[record.Ref.Video] = data
			}
		}
		v.media = active
	}
	v.covers = covers
	v.media[video.ID] = artwork{video.Creator, video.CoverID}
}

func (v *View) VisibleCoverIDs() []string {
	if v.list == nil || v.rows == nil || v.paneSize.Width < 324 {
		return nil
	}
	rows := v.rows.Peek()
	first, last := v.list.Visible()
	var ids []string
	for index := max(first, 0); index < min(last, len(rows)); index++ {
		id := v.media[rows[index].Ref.Video].cover
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func storageText(s history.State, closing bool) string {
	if closing && s.Phase == history.Failed && !s.Dirty {
		return "历史记录清理未完成，请重试。"
	}
	if s.Error == history.Uncertain || s.Dirty && s.Phase == history.Failed {
		return "最新播放进度尚未确认保存，请重试。"
	}
	switch s.Error {
	case history.InUse:
		return "本机历史记录被占用，播放进度暂时无法保存。请退出其他版本的 My Bilibili，应用会自动重试。"
	case history.LockUnsupported:
		return "当前系统无法安全访问本地历史记录。当前播放进度暂不保存。"
	case history.Corrupt:
		return "本地历史记录无法读取，原文件已保留。"
	case history.UnsupportedVersion:
		return "历史记录来自不支持的版本，原文件已保留。"
	case history.Storage:
		return "本地历史记录暂时不可用，请重试。"
	case history.Invalid:
		return "当前无法执行此历史记录操作。"
	case history.Closed:
		return "历史记录已关闭。"
	case history.None:
		return ""
	default:
		return "历史记录操作未完成，请重试。"
	}
}

func safeAction(err error) string {
	var storage history.Code
	if errors.As(err, &storage) {
		return storageText(history.State{Error: storage}, false)
	}
	var content catalog.Code
	if errors.As(err, &content) {
		switch content {
		case catalog.LoginRequired:
			return "需要登录后才能继续播放。"
		case catalog.SessionExpired:
			return "登录已失效，请重新登录。"
		case catalog.Network, catalog.Timeout:
			return "暂时无法连接播放服务，请重试。"
		case catalog.Restricted, catalog.Unsupported:
			return "此内容暂时无法播放。"
		}
	}
	return "操作未完成，请重试。"
}

// RetryInUse is also available from the global toast while this pane is hidden.
// A stale toast must never retry a different operation, such as a failed save.
func (v *View) RetryInUse() {
	if v.closed {
		return
	}
	s := v.controller.State()
	if s.Phase == history.Failed && s.Error == history.InUse && !s.Busy && !s.Dirty {
		_ = v.controller.Retry()
	}
}

func (v *View) action(fn func() error) {
	if v.status == nil {
		return
	}
	v.actionError = ""
	if err := fn(); err != nil && v.status != nil {
		v.actionError = safeAction(err)
	}
	v.Refresh()
}

func (v *View) dismiss() {
	open := v.popup
	v.confirm, v.ref, v.popup = noConfirmation, catalog.PartRef{}, nil
	if open != nil {
		open.Set(false)
	}
}

func (v *View) ask(anchor gui.Element, kind confirmation, ref catalog.PartRef, disabled func() bool, fn func() error) {
	var key, question, label string
	switch kind {
	case deleteRecord:
		label = "删除这条记录"
		key, question = "history-delete-confirmation", "确认删除这条本地播放记录？"
	case clearRecords:
		label = "清空本机历史"
		key, question = "history-clear-confirmation", "确认清空这台设备上的全部历史记录？"
	case resetRecords:
		label = "重置本机历史"
		key, question = "history-reset-confirmation", "重置会删除这台设备上的历史记录，是否继续？"
	}
	status := v.status
	open := gui.NewSignal(v.confirm == kind && v.ref == ref)
	if open.Peek() {
		v.popup = open
	}
	anchor.Disabled(disabled).OnClick(func() {
		if v.status != status {
			return
		}
		v.dismiss()
		v.confirm, v.ref, v.popup = kind, ref, open
		open.Set(true)
	})
	gui.Watch(open.Get, func(shown, _ bool) {
		if !shown && v.popup == open {
			v.dismiss()
		}
	})
	gui.Popover(anchor, open, func(panel gui.Element) {
		panel.Key(key).Style(controls.Panel)
		gui.Column().Style(style.Width(240), style.Gap(8)).Children(func() {
			gui.Text(question).Style(style.Width(240), style.FontSize(13))
			if kind == deleteRecord {
				for _, record := range v.rows.Peek() {
					if record.Ref == ref {
						gui.Text("《"+record.Title+"》").Style(style.Width(240), style.FontSize(14), style.FontWeight(style.Semibold), style.MaxLines(4)).Tooltip(record.Title)
						gui.Text("分集 · "+record.PartTitle).Style(style.Width(240), style.FontSize(13), style.MaxLines(3)).Tooltip(record.PartTitle)
						break
					}
				}
			}
			gui.Button("取消").Key("cancel").Style(style.Width(240), style.Height(32)).AutoFocus().OnClick(func() { open.Set(false) })
			gui.Button(label).Key("confirm").Style(style.Width(240), style.Height(32)).Disabled(disabled).OnClick(func() {
				if v.status == status && v.popup == open && open.Peek() {
					v.dismiss()
					v.action(fn)
				}
			})

		})
	})
}

func progress(position, duration time.Duration) string {
	clock := func(value time.Duration) string {
		seconds := int(max(value, 0) / time.Second)
		return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	}
	return clock(position) + " / " + clock(duration)
}

func (v *View) OpeningRecord() (catalog.PartRef, bool) { return v.opening, v.replay }

func (v *View) RestoreRecord(ref catalog.PartRef, replay bool) bool {
	if v.closed || ref == (catalog.PartRef{}) {
		return false
	}
	v.restore, v.focusReplay = ref, replay
	return true
}

func (v *View) open(record history.Record, replay bool) {
	if v.status == nil || !v.status.Peek().mutable || record.Ref == (catalog.PartRef{}) {
		return
	}
	v.opening, v.replay = record.Ref, replay
	action := v.actions.Continue
	if replay {
		action = v.actions.Replay
	}
	v.action(func() error { return action(record) })
	v.opening, v.replay = catalog.PartRef{}, false
}

func (v *View) readState() history.State {
	if source, ok := v.controller.(interface{ Status() history.State }); ok {
		state := source.Status()
		if state.Phase == history.Ready && v.readyRows != nil && state.Revision == v.rowRevision {
			state.Records = v.readyRows
			return state
		}
	}
	state := v.controller.State()
	if state.Phase == history.Ready {
		v.readyRows, v.rowRevision = state.Records, state.Revision
	} else {
		v.readyRows = nil
	}
	return state
}

func (v *View) snapshot() ([]history.Record, historyStatus) {
	state := v.readState()
	return state.Records, historyStatus{
		phase: state.Phase, message: storageText(state, v.closing), actionError: v.actionError,
		mutable: !v.closing && (state.Phase == history.Ready || state.Phase == history.Failed && state.Dirty),
		reset:   !v.closing && state.Phase == history.Failed && (state.Error == history.Corrupt || state.Error == history.UnsupportedVersion),
		empty:   len(state.Records) == 0, busy: state.Busy, dirty: state.Dirty,
	}
}

func (v *View) validConfirmation(records []history.Record, status historyStatus) bool {
	switch v.confirm {
	case deleteRecord:
		return status.mutable && slices.ContainsFunc(records, func(record history.Record) bool { return record.Ref == v.ref })
	case clearRecords:
		return status.mutable && !status.empty
	case resetRecords:
		return status.reset
	default:
		return true
	}
}

func (v *View) Refresh() {
	if v.status == nil {
		return
	}
	records, status := v.snapshot()
	if !v.validConfirmation(records, status) {
		v.dismiss()
	}
	v.status.Set(status)
	v.rows.Set(records)
}

func (v *View) Render(_ *gui.Context, width, height float32, closing bool) {
	if v.closed {
		return
	}
	size := gui.Size{Width: width, Height: height}
	if size != v.paneSize {
		v.paneSize = size
		v.first, v.last = 0, 0
	}
	v.closing = closing
	records, initial := v.snapshot()
	if !v.validConfirmation(records, initial) {
		v.confirm, v.ref, v.popup = noConfirmation, catalog.PartRef{}, nil
	}
	status := gui.NewSignal(initial)
	v.status, v.rows = status, gui.NewSignalFunc(records, slices.Equal[[]history.Record])
	gui.OnCleanup(func() {
		if v.status == status {
			v.status, v.list, v.rows, v.popup = nil, nil, nil, nil
		}
	})
	content := max(width-24, 1)
	button := style.Of(style.Width(content), style.Height(32))
	muted := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	danger := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.Danger))
	gui.Column().Key("history-pane").Style(style.Width(max(width, 1)), style.Height(max(height, 1)), style.Padding(12), style.Gap(10)).Children(func() {
		gui.Row().Style(style.Width(content), style.Height(34), style.Align(style.Center)).Children(func() {
			gui.Text("本地历史记录").Style(style.FontSize(15), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
			if content >= 410 {
				gui.Text("  ·  进度仅保存在这台设备").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
			gui.Box().Style(style.Grow(1))
			clearButton := gui.Button("清空历史记录…").Key("history-clear").Style(style.Height(30), style.Width(118))
			v.ask(clearButton, clearRecords, catalog.PartRef{}, func() bool { return !status.Get().mutable || status.Get().empty }, func() error { return v.controller.Clear() })
		})
		gui.Show(func() bool { return status.Get().message != "" }, func() {
			gui.Text(func() string { return status.Get().message }).Key("history-error").Style(danger)
		})
		gui.Show(func() bool { return status.Get().actionError != "" }, func() {
			gui.Text(func() string { return status.Get().actionError }).Key("history-action-error").Style(danger)
		})
		gui.Show(func() bool { return status.Get().phase == history.Initial || status.Get().phase == history.Loading }, func() {
			controls.LoadingLabel("正在读取本地历史记录…")
		})
		gui.Show(func() bool { return status.Get().phase == history.Closing }, func() {
			gui.Text("正在结束历史记录操作…").Style(muted)
		})
		gui.Show(func() bool { return status.Get().phase == history.Ready && status.Get().empty }, func() {
			gui.Box().Style(style.Width(content), style.Height(height*.62), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				gui.Text("还没有播放记录。").Key("history-empty").Style(style.FontSize(15), style.TextColor(style.Palette.Text))
			})
		})
		gui.Show(func() bool { return status.Get().phase == history.Failed }, func() {
			busy := func() bool { return status.Get().busy }
			gui.Button("重试").Key("history-retry").Style(button).Disabled(busy).OnClick(func() {
				v.action(func() error { return v.controller.Retry() })
			})
			gui.Show(func() bool { return status.Get().reset }, func() {
				resetButton := gui.Button("重置历史记录…").Key("history-reset").Style(button)
				v.ask(resetButton, resetRecords, catalog.PartRef{}, busy, func() error { return v.controller.ResetCorrupt() })
			})
			gui.Show(func() bool { return status.Get().dirty }, func() {
				gui.Button("不确认保存并关闭").Key("history-discard-close").Style(button).Disabled(busy).OnClick(func() { v.requestClose(true) })
			}, func() {
				if !closing {
					gui.Button("关闭应用").Key("history-close").Style(button).OnClick(func() { v.requestClose(false) })
				}
			})
		})
		v.renderList(content)
	})
}

func (v *View) requestClose(discard bool) {
	if v.status != nil {
		v.actions.RequestClose(discard)
		v.Refresh()
	}
}

func (v *View) renderList(content float32) {
	rows, status := v.rows, v.status
	refs := gui.NewMemoFunc(func() []catalog.PartRef {
		records := rows.Get()
		refs := make([]catalog.PartRef, len(records))
		for index, record := range records {
			refs[index] = record.Ref
		}
		return refs
	}, slices.Equal[[]catalog.PartRef])
	byRef := gui.NewMemoFunc(func() map[catalog.PartRef]history.Record {
		records := rows.Get()
		index := make(map[catalog.PartRef]history.Record, len(records))
		for _, record := range records {
			index[record.Ref] = record
		}
		return index
	}, nil)
	list := gui.List(refs, func(ref catalog.PartRef) catalog.PartRef { return ref }, func(ref catalog.PartRef, row gui.ListRow) {
		if v.status != status {
			return
		}
		current := gui.NewMemo(func() history.Record { return byRef.Get()[ref] })
		row.Element().Label(func() string { return current.Get().Title + " · " + current.Get().PartTitle })
		v.renderRow(content, ref, current)
	})
	list.Key("history-records").Label("本地历史列表").Style(style.Width(content), style.Grow(1), style.Height(0)).TabStop(false)
	v.list = list
	if v.restore != (catalog.PartRef{}) {
		index := slices.Index(refs.Peek(), v.restore)
		if index < 0 || !status.Peek().mutable {
			v.restore = catalog.PartRef{}
			list.AutoFocus()
		} else if index < v.first || index >= v.last {
			v.scroll = gui.NewScrollState()
			list.ScrollTo(index, 0)
		}
	}
	list.TrackScroll(v.scroll)
	controls.WakeOnScroll(v.scroll, v.Wake)
}

const recordActionsWidth = 3*94 + 2*8

func (v *View) renderRow(content float32, ref catalog.PartRef, current *gui.Memo[history.Record]) {
	gui.Column().Style(style.Width(content), style.PaddingY(12), style.Gap(10)).Children(func() {
		if content >= 700 {
			gui.Row().Style(style.Width(content), style.Gap(24), style.Align(style.Center)).Children(func() {
				v.recordDetails(content-recordActionsWidth-24, current)
				v.recordActions(recordActionsWidth, ref, current)
			})
			return
		}
		v.recordDetails(content, current)
		v.recordActions(content, ref, current)
	})
}

func (v *View) recordDetails(content float32, current *gui.Memo[history.Record]) {
	status := v.status
	media := v.media[current.Peek().Ref.Video]
	button := gui.ButtonBase().Label(func() string { return "播放 · " + current.Get().Title + " · " + current.Get().PartTitle }).Disabled(func() bool { return !status.Get().mutable }).Style(style.Width(content), style.Radius(8), controls.BrowseInteraction)
	button.OnClick(func() {
		if v.status == status {
			record := current.Peek()
			v.open(record, record.Completed)
		}
	})
	button.Children(func() {
		gui.Row().Style(style.Width(content), style.Align(style.Center), style.Gap(12)).Children(func() {
			if content >= 300 && media.cover != "" && v.covers != nil {
				gui.Box().Style(style.Size(128, 72), style.Radius(10), style.Overflow(style.Clip)).Children(func() { v.covers.Render(gui.Current(), media.cover, 128, 72) })
				content -= 140
			}
			muted := style.Of(style.Width(content), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			gui.Column().Style(style.Width(content), style.Gap(6)).Children(func() {
				gui.Text(func() string { return current.Get().Title }).TooltipTruncated().Style(style.Width(content), controls.VideoTitle)
				gui.Text(func() string {
					r := current.Get()
					part := r.PartTitle
					if part == "" {
						part = "正片"
					}
					if media.creator != "" {
						part += " · " + media.creator
					}
					if !r.UpdatedAt.IsZero() {
						return r.UpdatedAt.Local().Format("2006-01-02 15:04") + " · " + part
					}
					return part
				}).Style(muted, style.SingleLine(true)).TooltipTruncated()
				gui.Row().Style(style.Width(content), style.Gap(10), style.Align(style.Center)).Children(func() {
					gui.ProgressBar(func() float64 {
						record := current.Get()
						if record.Completed {
							return 1
						}
						if record.Duration <= 0 {
							return 0
						}
						return min(1, max(0, float64(record.Position)/float64(record.Duration)))
					}).Label("已观看进度").Style(style.Width(0), style.Grow(1), style.MaxWidth(220), style.Height(3), style.Radius(1.5))
					gui.Text(func() string {
						record := current.Get()
						text := progress(record.Position, record.Duration)
						if record.Completed {
							text += " · 已看完"
						}
						return text
					}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			})
		})
	})
}

func (v *View) recordActions(content float32, ref catalog.PartRef, current *gui.Memo[history.Record]) {
	key := "-" + string(ref.Video) + "-" + string(ref.Part)
	status := v.status
	disabled := func() bool { return !status.Get().mutable }
	button := style.Of(style.Width(94), style.Height(30), style.Radius(9))
	if content < recordActionsWidth {
		button = style.Of(style.Width(content), style.Height(30))
	}
	gui.Row().Style(style.Width(content), style.Gap(8), style.Wrap(true), style.Justify(style.End)).Children(func() {
		gui.Show(func() bool { return !current.Get().Completed }, func() {
			resume := gui.PrimaryButton("继续播放").Key("history-continue" + key).Style(button).Disabled(disabled)
			if ref == v.restore && !v.focusReplay {
				v.restore = catalog.PartRef{}
				resume.AutoFocus(gui.FocusOptions{PreventScroll: true})
			}
			resume.OnClick(func() { v.open(current.Peek(), false) })
		})
		replay := gui.Button("从头播放").Key("history-replay" + key).Style(button).Disabled(disabled)
		if ref == v.restore && (v.focusReplay || current.Peek().Completed) {
			v.restore = catalog.PartRef{}
			replay.AutoFocus(gui.FocusOptions{PreventScroll: true})
		}
		replay.OnClick(func() { v.open(current.Peek(), true) })
		if content > recordActionsWidth+8 {
			gui.Box().Style(style.Grow(1))
		}
		remove := gui.Button("删除记录…").Key("history-delete" + key).Style(button)
		v.ask(remove, deleteRecord, ref, disabled, func() error { return v.controller.Delete(ref) })
	})
}

func (v *View) Hide() {
	if v.list != nil {
		v.first, v.last = v.list.Visible()
	}
	v.dismiss()
	v.restore, v.actionError = catalog.PartRef{}, ""
	v.list, v.rows, v.status = nil, nil, nil
}
func (v *View) Close() {
	v.ResetMedia()
	v.Hide()
	v.closed = true
	v.controller, v.actions, v.scroll = nil, Actions{}, nil
}
