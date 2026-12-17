package desktop

import (
	"fmt"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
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
}

func (v *Client) SetSaveBusy(busy bool) {
	if v.save.busy != nil {
		v.save.busy.Set(busy)
	}
}

func (v *Client) SetSaveStatus(target *SaveTarget, status *SaveStatus) {
	if v.save.target != nil && v.save.target.Peek() == target && target.Scope == v.scope {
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
		v.SetSaveStatus(target, &SaveStatus{Error: contentCode(err)})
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
	v.save = d
	gui.OnCleanup(func() { v.save = saveDialog{} })
	gui.DialogFor(d.target, func(target *SaveTarget, panel gui.Element) {
		scroll := gui.NewScrollState()
		heading := "收藏到"
		if target.Section == catalog.WatchLater {
			heading = "稍后再看"
		}
		panel.Key("save-dialog").Label(heading).Style(controls.Panel, style.Gap(12), style.Padding(18))
		gui.Text(heading).Style(style.FontSize(17), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text))
		gui.Text(target.Title).Style(style.Width(300), style.MaxLines(2), style.FontSize(13), style.TextColor(secondaryInk)).TooltipTruncated()
		gui.DynamicOn(d.status.Get, func(status *SaveStatus) {
			switch {
			case status == nil:
				controls.LoadingLabel("正在核对…")
			case status.Changing && status.Error == catalog.None && status.Message == "":
				controls.LoadingLabel("正在保存更改…")
			case status.Error == catalog.LoginRequired:
				message, action := "登录 B 站后可以收藏或加入稍后再看", "前往登录"
				if v.presentation.Peek().AccountPhase == account.SignedIn {
					message, action = "当前登录无法保存，请退出账号后重新扫码登录。", "管理账号"
				}
				gui.Text(message).Style(style.Width(300), style.FontSize(13), style.TextColor(style.Palette.Text))
				gui.PrimaryButton(action).Key("save-login").Style(style.Width(300), style.Height(34)).OnClick(func() {
					if d.target.Peek() == target {
						v.dismissSave()
						v.temporary(SaveAccountPane)
					}
				})
			case status.Error != catalog.None:
				message := contentMessage(status.Error)
				if status.Error == catalog.Restricted {
					message = "视频受限，暂时无法更改保存状态。"
				} else if status.Changing {
					message = "暂时无法确认更改。" + message
				}
				gui.Text(message).Style(style.Width(300), style.FontSize(13), style.TextColor(style.Palette.Danger))
				gui.Button("重新核对").Key("save-reload").Style(style.Width(300), style.Height(34)).OnClick(func() { v.submitSave(target, status, 0) })
			default:
				v.saveChoices(target, status, scroll)
			}
		})
		v.save.close = gui.Button("关闭").Key("save-close").AutoFocus().Style(style.Height(32), style.Width(300)).OnClick(v.dismissSave)
	})
}

func (v *Client) saveChoices(target *SaveTarget, status *SaveStatus, scroll *gui.ScrollState) {
	choices := status.Item.Destinations
	if len(choices) == 0 {
		gui.Text("还没有可用的收藏夹").Style(style.FontSize(13), style.TextColor(secondaryInk))
		return
	}
	if status.Message != "" {
		gui.Text(status.Message).Key("save-feedback").Style(style.Width(300), style.MaxLines(2), style.FontSize(13), style.TextColor(selectedInk)).TooltipTruncated()
	}
	gui.ScrollView().TrackScroll(scroll).Style(style.Width(300), style.Height(min(232, float32(len(choices)*46))), style.Gap(4)).Children(func() {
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
			button := gui.ButtonBase().Key(fmt.Sprintf("save-destination-%d", i)).Label(label).AccessSelected(destination.Saved).
				Style(style.Width(292), style.Height(42), style.Shrink(0), style.PaddingX(10), style.Radius(9),
					style.Align(style.Center), style.Background(style.Palette.Surface), controls.BrowseInteraction)
			button.Children(func() {
				gui.Text(title).Style(style.Width(0), style.Grow(1), style.SingleLine(true), style.FontSize(14), style.TextColor(style.Palette.Text)).TooltipTruncated()
				gui.Text(action).Style(style.FontSize(13), style.TextColor(selectedInk))
			})
			button.OnClick(func() { v.submitSave(target, status, destination.ID) })
		}
	})
}

// Keep the card and its actions as siblings so each can be reached by
// keyboard and exposed as a distinct button to assistive technology.
func cardWithSave(v *Client, video catalog.Summary, width, height, thumb float32, render func()) {
	if v == nil {
		render()
		return
	}
	hovered := gui.NewSignal(false)
	open := gui.NewSignal(false)
	v.trackPopup(open)
	menu := v.videoMenu(video)
	card := gui.Box().Style(style.Width(width), style.Height(height), style.Shrink(0)).OnHover(hovered.Set).ContextMenu(menu)
	card.Children(func() {
		render()
		gui.Box().Style(style.Position(style.Absolute), style.Width(98), style.Height(30), style.Top(6), style.Left(thumb-104), style.Dynamic(func() style.Attr {
			if hovered.Get() || card.FocusWithin() || open.Get() {
				return style.Opacity(1)
			}
			return style.Opacity(0)
		}), style.Direction(style.Horizontal), style.Gap(4)).Children(func() {
			v.saveButtons(video.ID, video.Title, true)
			more := gui.ButtonBase().Key("more-"+string(video.ID)).Label("更多 · "+video.Title).Tooltip("更多").Disabled(func() bool { return v.presentation.Get().Closing }).Style(style.Size(30), style.Radius(15), style.Background(style.RGBA(10, 10, 14, .72)), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(style.Hex("#ac2554"))))
			more.Children(func() { gui.Icon(moreIcon).Style(style.Size(17), style.TextColor(style.Hex("#ffffff"))) })
			more.PopoverMenuButton(menu, gui.PopoverMenuButtonOptions{Open: open, Panel: controls.Panel})
		})
	})
}

// The same pair is used on a cover, next to a related video and by the player.
func (v *Client) saveButtons(video catalog.VideoID, title string, overlay bool) {
	if v.SaveAction == nil || video == "" {
		return
	}
	scope := v.scope
	row := gui.Row().Style(style.Gap(4), style.Align(style.Center))
	options := []struct {
		section   catalog.LibrarySection
		name, key string
		icon      *gui.SVG
	}{
		{catalog.Favorites, "收藏", "favorite", favoriteIcon}, {catalog.WatchLater, "稍后再看", "later", laterIcon},
	}
	row.Children(func() {
		for _, option := range options {
			button := gui.ButtonBase().Key("save-"+option.key+"-"+string(video)).Label(option.name+" · "+title).Tooltip(option.name).
				Disabled(func() bool { return v.presentation.Get().Closing || v.save.busy.Get() }).
				Style(style.Height(30), style.Radius(15), style.Align(style.Center), style.Justify(style.Center), style.Gap(5))
			if v.tab == playerTab && v.player != nil {
				v.player.playbackButton(button)
			}
			ink := style.Palette.Text
			if overlay {
				ink = style.Hex("#ffffff")
				button.Style(style.Width(30), style.Background(style.RGBA(10, 10, 14, .68)), style.Hover(style.Background(brand)))
			} else {
				button.Style(style.PaddingX(10), style.Background(style.Palette.Surface), controls.BrowseInteraction)
			}
			button.Children(func() {
				gui.Icon(option.icon).Style(style.Size(17), style.TextColor(ink))
				if !overlay {
					gui.Text(option.name).Style(style.FontSize(13), style.TextColor(ink))
				}
			})
			button.OnClick(func() { v.beginSave(scope, option.section, video, title) })
		}
	})
}

func (v *Client) beginSave(scope uint64, section catalog.LibrarySection, video catalog.VideoID, title string) {
	if scope != v.scope || v.presentation == nil || v.presentation.Peek().Closing || v.save.busy == nil || v.save.busy.Peek() {
		return
	}
	target := &SaveTarget{Scope: scope, Section: section, Video: video, Title: title}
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
