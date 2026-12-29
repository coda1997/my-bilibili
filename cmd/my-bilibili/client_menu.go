package main

import (
	"github.com/egoist/mygo"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/desktop/components/navigation"
)

func (a *clientApplication) installMenu() {
	a.commands = make(map[desktop.Command]*mygo.MenuItem)
	item := func(command desktop.Command, label, key string, check bool) *mygo.MenuItem {
		entry := &mygo.MenuItem{Label: label, Accelerator: key, Disabled: true}
		if check {
			entry.Type = mygo.MenuItemCheckbox
		}
		entry.Click = func(_ *mygo.MenuItem, win *mygo.Window) {
			if a.closed || a.closeQueued || win != a.window {
				return
			}
			a.window.Update(func() {
				if a.closed || a.closeQueued || a.core.closing {
					return
				}
				a.shell.Perform(command)
				a.syncMenu()
			})
		}
		a.commands[command] = entry
		return entry
	}
	var durations []*mygo.MenuItem
	for i := range navigation.DurationCount {
		durations = append(durations, item(desktop.DurationAll+desktop.Command(i), navigation.DurationLabel(i), "", true))
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu}, {Role: mygo.RoleFileMenu}, {Role: mygo.RoleEditMenu},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			item(desktop.Search, "搜索视频", "Cmd+F", false),
			item(desktop.Sidebar, "显示侧栏", "Cmd+Ctrl+S", true), mygo.Separator(),
			item(desktop.Grid, "网格视图", "Cmd+1", true), item(desktop.List, "列表视图", "Cmd+2", true),
			{Label: "视频时长", Submenu: durations},
			item(desktop.Refresh, "刷新", "Cmd+R", false), mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Label: "前往", Submenu: []*mygo.MenuItem{
			item(desktop.Back, "返回", "Cmd+[", false), mygo.Separator(),
			item(desktop.GoFeed, "推荐", "", true),
			item(desktop.GoLive, "直播", "", true),
			item(desktop.GoCatalog, "视频搜索", "", true),
			item(desktop.GoFollowing, "关注动态", "", true), mygo.Separator(),
			item(desktop.GoHistory, "历史", "", true),
			item(desktop.GoLater, "稍后再看", "", true),
			item(desktop.GoFavorites, "我的收藏", "", true), mygo.Separator(),
			item(desktop.GoAccount, "我的账号", "", true),
		}},
		{Label: "播放", Submenu: []*mygo.MenuItem{
			item(desktop.PlayPause, "播放或暂停", "Cmd+Enter", true),
			item(desktop.Mute, "静音", "Cmd+Shift+M", true),
			item(desktop.Danmaku, "显示弹幕", "Cmd+Shift+D", true),
			item(desktop.Theater, "剧场模式", "Cmd+Shift+T", true),
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}

func (a *clientApplication) syncMenu() {
	for command, item := range a.commands {
		state := a.shell.CommandState(command)
		if item.IsEnabled() != state.Enabled {
			item.SetEnabled(state.Enabled)
		}
		if item.Type == mygo.MenuItemCheckbox && item.IsChecked() != state.Checked {
			item.SetChecked(state.Checked)
		}
	}
}
