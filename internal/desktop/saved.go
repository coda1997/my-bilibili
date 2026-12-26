package desktop

import (
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
)

// A fresh target identifies one opening of the dialog, even for the same BV.
type SaveTarget struct {
	Scope   uint64
	Video   catalog.VideoID
	Title   string
	Section catalog.LibrarySection
}

type SaveStatus struct {
	Item     catalog.SavedItem
	Error    catalog.Code
	Message  string
	Changing bool
}

type SaveAction func(target *SaveTarget, from *SaveStatus, folder int64) error

type saveDialog struct {
	target *gui.Signal[*SaveTarget]
	status *gui.Signal[*SaveStatus]
	busy   *gui.Signal[bool]
	close  gui.Element
	marks  map[catalog.LibrarySection]*gui.Signal[map[catalog.VideoID]bool]
	last   *SaveTarget
}

// Only freshly accepted pages are evidence. Returning to a cached page must
// not undo a newer receipt or resurrect a mark after an uncertain write.
func (v *Client) MarkLibraryPage(section catalog.LibrarySection, page catalog.LibraryPage) {
	marks := v.save.marks[section]
	if marks == nil {
		return
	}
	next := make(map[catalog.VideoID]bool, len(page.Videos))
	if section == catalog.Favorites {
		// One folder page cannot rule out membership in other folders.
		maps.Copy(next, marks.Peek())
	}
	for _, item := range page.Videos {
		next[item.ID] = true
	}
	marks.Set(next)
}

func (v *Client) SetSaveBusy(busy bool) {
	if v.save.busy != nil {
		v.save.busy.Set(busy)
	}
}

func (v *Client) MarkSaved(scope uint64, section catalog.LibrarySection, video catalog.VideoID, saved bool) {
	marks := v.save.marks[section]
	if scope != v.scope || marks == nil || marks.Peek()[video] == saved {
		return
	}
	next := maps.Clone(marks.Peek())
	if saved {
		next[video] = true
	} else {
		delete(next, video)
	}
	marks.Set(next)
}

func (v *Client) SetSaveStatus(target *SaveTarget, status *SaveStatus) {
	if target == nil || target != v.save.last || target.Scope != v.scope {
		return
	}
	if status != nil && (status.Error == catalog.None || status.Changing) {
		item := status.Item
		saved := status.Error == catalog.None && item.Video == target.Video && item.Section == target.Section &&
			slices.ContainsFunc(item.Destinations, func(d catalog.Destination) bool { return d.Saved })
		v.MarkSaved(target.Scope, target.Section, target.Video, saved)
	}
	if v.save.target.Peek() == target {
		v.save.status.Set(status)
	}
}

func (v *Client) dismissSave() {
	if v.save.target != nil {
		v.save.target.Set(nil)
		v.save.status.Set(nil)
	}
}

func (v *Client) submitSave(target *SaveTarget, from *SaveStatus, folder int64) {
	if v.save.target.Peek() != target || v.save.status.Peek() != from || v.save.busy.Peek() || target.Scope != v.scope {
		return
	}
	var previous *SaveStatus
	if from != nil && from.Error == catalog.None {
		previous = from
	}
	if err := v.SaveAction(target, previous, folder); err != nil {
		v.SetSaveStatus(target, &SaveStatus{Error: feedback.ContentCode(err)})
		return
	}
	if from != nil {
		v.save.close.Focus()
	}
	if previous == nil {
		v.SetSaveStatus(target, nil)
	} else {
		v.SetSaveStatus(target, &SaveStatus{Changing: true})
	}
}

func (v *Client) setupSave() {
	if v.SaveAction == nil {
		return
	}
	d := saveDialog{target: gui.NewSignal[*SaveTarget](nil), status: gui.NewSignal[*SaveStatus](nil), busy: gui.NewSignal(false)}
	d.marks = make(map[catalog.LibrarySection]*gui.Signal[map[catalog.VideoID]bool])
	for _, section := range []catalog.LibrarySection{catalog.Favorites, catalog.WatchLater} {
		d.marks[section] = gui.NewSignalFunc(make(map[catalog.VideoID]bool), maps.Equal[map[catalog.VideoID]bool, map[catalog.VideoID]bool])
	}
	v.save = d
	gui.OnCleanup(func() { v.save = saveDialog{} })
	basic.Dialog(d.target, func(target *SaveTarget, panel gui.Element) {
		scroll := gui.NewScrollState()
		heading := "收藏到"
		bodyHeight := float32(138) // Three folder rows, or two plus confirmation.
		if target.Section == catalog.WatchLater {
			heading = "稍后再看"
			bodyHeight = 92
		}
		panel.Key("save-dialog").Label(heading)
		basic.Text(heading).Style(basic.Title)
		basic.Text(target.Title).Style(style.Width(300), style.MaxLines(2), basic.Secondary).TooltipTruncated()
		// A response must never move a destination under the pointer over Close.
		gui.Column().Style(style.Width(300), style.Height(bodyHeight), style.Gap(10)).Children(func() {
			gui.DynamicOn(d.status.Get, func(status *SaveStatus) {
				v.saveBody(target, status, scroll)
			})
		})
		v.save.close = basic.Button("关闭", basic.SecondaryAction).Key("save-close").AutoFocus().Style(style.Width(300)).OnClick(v.dismissSave)
	})
}

func (v *Client) saveBody(target *SaveTarget, status *SaveStatus, scroll *gui.ScrollState) {
	switch {
	case status == nil:
		basic.LoadingLabel("正在核对…")
	case status.Changing && status.Error == catalog.None && status.Message == "":
		basic.LoadingLabel("正在保存更改…")
	case status.Error == catalog.LoginRequired:
		message, action := "登录 B 站后可以收藏或加入稍后再看", "前往登录"
		if v.presentation.Peek().AccountPhase == account.SignedIn {
			message, action = "当前登录无法保存，请退出账号后重新扫码登录。", "管理账号"
		}
		basic.Text(message).Style(style.Width(300), basic.Body)
		basic.Button(action, basic.Primary).Key("save-login").Style(style.Width(300), style.Height(34)).OnClick(func() {
			if v.save.target.Peek() == target {
				v.dismissSave()
				v.temporary(SaveAccountPane)
			}
		})
	case status.Error != catalog.None:
		message := feedback.ContentMessage(status.Error)
		if status.Error == catalog.Restricted {
			message = "视频受限，暂时无法更改保存状态。"
		} else if status.Changing {
			message = "暂时无法确认更改。" + message
		}
		basic.Text(message).Style(style.Width(300), basic.Danger)
		basic.Button("重新核对", basic.SecondaryAction).Key("save-reload").Style(style.Width(300), style.Height(34)).OnClick(func() { v.submitSave(target, status, 0) })
	default:
		v.saveChoices(target, status, scroll)
	}
}

func (v *Client) saveChoices(target *SaveTarget, status *SaveStatus, scroll *gui.ScrollState) {
	choices := status.Item.Destinations
	if len(choices) == 0 {
		basic.Text("还没有可用的收藏夹").Style(basic.Secondary)
		return
	}
	gui.ScrollView().TrackScroll(scroll).Style(style.Width(300), style.Height(0), style.Grow(1), style.Gap(4)).Children(func() {
		for i, destination := range choices {
			label := "收藏到" + destination.Title
			title := destination.Title
			action := "收藏"
			if destination.Saved {
				label = "从" + title + "移除"
				title = "✓  " + title
				action = "移除"
			}
			if target.Section == catalog.WatchLater {
				title, label, action = "稍后再看", "加入稍后再看", "加入"
				if destination.Saved {
					title, label, action = "✓  已在稍后再看", "移出稍后再看", "移出"
				}
			}
			button := basic.Action(basic.Destination).Key(fmt.Sprintf("save-destination-%d", i)).Label(label).AccessSelected(destination.Saved).
				Style(style.Width(292), style.Height(42), style.Shrink(0))
			button.Children(func() {
				basic.Text(title).Style(style.Width(0), style.Grow(1), style.SingleLine(true), basic.Reading).TooltipTruncated()
				ink := basic.SelectedInk
				if destination.Saved {
					ink = basic.Danger
				}
				basic.Text(action).Style(basic.Body, ink)
			})
			button.OnClick(func() { v.submitSave(target, status, destination.ID) })
		}
	})
	if status.Message != "" {
		basic.Text(status.Message).Key("save-feedback").Style(style.Width(300), style.MaxLines(2), basic.Body, basic.SelectedInk).TooltipTruncated()
	}
}

func (v *Client) cardActions() *video.Actions {
	if v.SaveAction == nil {
		return nil
	}
	return &video.Actions{TrackPopup: v.trackPopup, Menu: v.videoMenu, SaveButtons: v.saveButtons, Closing: func() bool { return v.presentation.Get().Closing }}
}

// The same pair is used on a cover, next to a related video and by the player.
func (v *Client) saveButtons(controls video.SaveControls) {
	id, title := controls.Video, controls.Title
	if v.SaveAction == nil || id == "" {
		return
	}
	scope := v.scope
	gap := float32(4)
	if !controls.Overlay {
		gap = 8
	}
	row := gui.Row().Style(style.Gap(gap), style.Align(style.Center))
	options := []struct {
		section   catalog.LibrarySection
		name, key string
		icon      *gui.SVG
	}{
		{catalog.Favorites, "收藏", "favorite", basic.FavoriteIcon}, {catalog.WatchLater, "稍后再看", "later", basic.LaterIcon},
	}
	row.Children(func() {
		for _, option := range options {
			marks := v.save.marks[option.section]
			selected := func() bool { return scope == v.scope && marks.Get()[id] }
			name := option.name
			var button gui.Element
			if !controls.Overlay && option.section == catalog.Favorites {
				button = basic.ReactionButton(option.icon, func() string { return controls.FavoriteCount }, selected)
				if controls.FavoriteCount != "" {
					name += " · " + controls.FavoriteCount
				}
			} else {
				button = basic.LabeledIconButton(name, option.icon, controls.Overlay, selected)
			}
			tooltip := func() string {
				if !selected() {
					return name
				}
				if option.section == catalog.Favorites {
					return "已" + name + " · 管理收藏夹"
				}
				return "已在稍后再看 · 管理"
			}
			button.Key("save-" + option.key + "-" + string(id)).Label(name + " · " + title).Tooltip(tooltip).
				Disabled(func() bool { return v.presentation.Get().Closing })
			basic.Busy(button, v.save.busy)
			if v.tab == playerTab && v.player != nil {
				v.player.PlaybackButton(button)
			}
			button.OnClick(func() {
				// An accessibility press can activate the button without focusing it.
				if !button.Focused() {
					button.Focus(gui.FocusOptions{PreventScroll: true})
				}
				v.beginSave(scope, option.section, id, title)
			})
		}
	})
}

func (v *Client) beginSave(scope uint64, section catalog.LibrarySection, video catalog.VideoID, title string) {
	if scope != v.scope || v.presentation == nil || v.presentation.Peek().Closing || v.save.busy == nil || v.save.busy.Peek() {
		return
	}
	target := &SaveTarget{Scope: scope, Section: section, Video: video, Title: title}
	v.save.last = target
	v.save.status.Set(nil)
	v.save.target.Set(target)
	if v.presentation.Peek().AccountPhase != account.SignedIn {
		v.SetSaveStatus(target, &SaveStatus{Error: catalog.LoginRequired})
	} else {
		v.submitSave(target, nil, 0)
	}
}

func (v *Client) videoMenu(video catalog.Summary) func(*gui.Menu) {
	scope := v.scope
	return func(m *gui.Menu) {
		busy := scope != v.scope || v.presentation == nil || v.presentation.Peek().Closing || v.save.busy == nil || v.save.busy.Peek()
		m.Item("收藏或取消收藏…").Disabled(busy).OnClick(func() { v.beginSave(scope, catalog.Favorites, video.ID, video.Title) })
		m.Item("加入或移出稍后再看…").Disabled(busy).OnClick(func() { v.beginSave(scope, catalog.WatchLater, video.ID, video.Title) })
		m.Separator()
		for i, label := range []string{"复制视频链接", "在浏览器中打开"} {
			m.Item(label).Disabled(v.VideoLink == nil).OnClick(func() {
				if scope != v.scope || v.presentation == nil || v.presentation.Peek().Closing || v.VideoLink == nil {
					return
				}
				open := i == 1
				message := "已复制视频链接"
				if err := v.VideoLink(video.ID, open); err != nil {
					message = label + "失败，请重试"
				} else if open {
					return
				}
				gui.Current().AddToast(gui.Toast{ID: "toast-video-link", Title: message})
			})
		}
	}
}
