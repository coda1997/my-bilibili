package desktop

import (
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

// The native menu and keyboard navigation use the same targets as the
// toolbar. Read again when handling a command, since delivery is asynchronous.
type Command uint8

const (
	Search Command = iota
	Back
	Sidebar
	Grid
	List
	Refresh
	PlayPause
	Mute
	Theater
	Danmaku
)

type CommandState struct{ Enabled, Checked bool }

func (v *Client) CommandState(command Command) CommandState {
	if v.presentation == nil {
		return CommandState{}
	}
	frame := v.presentation.Peek()
	player := v.player
	onPlayer := v.tab == playerTab && player != nil && v.PlayerVisible()
	blocked := frame.Closing || v.save.target != nil && v.save.target.Peek() != nil || v.popup != nil && v.popup.Peek()
	if onPlayer && (player.menuOpen() || player.seek.pressed || player.volume.pressed) {
		blocked = true
	}
	if command == Search {
		return CommandState{Enabled: !blocked && !frame.inputDisabled && !frame.pane.full && v.searchInput != nil}
	}
	state := v.commandState(command, frame, onPlayer)
	if blocked || v.context.FocusTakesText() {
		state.Enabled = false
	}
	return state
}

func (v *Client) commandState(command Command, frame clientPresentation, onPlayer bool) CommandState {
	player := v.player
	switch command {
	case Back:
		return CommandState{Enabled: !frame.pane.full && !frame.Switching && (v.tab == playerTab && !frame.backDisabled || v.tab == accountTab || (v.tab == historyTab || v.tab == cloudTab) && player != nil && v.matches(v.navigation))}
	case Sidebar:
		return CommandState{Enabled: !frame.pane.full, Checked: sidebarWidth(frame.pane, v.context.Size().Peek().Width) > 0}
	case Grid, List:
		return CommandState{Enabled: v.tab == feedTab && (len(v.feed.cards) > 0 || v.feed.filter != 0), Checked: v.tab == feedTab && v.feed.list == (command == List)}
	case Refresh:
		if v.tab == feedTab {
			f := v.feed.snapshot()
			return CommandState{Enabled: f.live && f.eligible && f.canRefresh && !f.pending && (f.phase == catalog.RecommendationReady || f.phase == catalog.RecommendationEmpty)}
		}
		section := v.LibrarySection()
		return CommandState{Enabled: section != 0 && v.library.state.Section == section && !v.library.state.Loading && v.LibraryAction != nil}
	}
	if !onPlayer {
		return CommandState{}
	}
	state := player.Player.State()
	switch command {
	case PlayPause:
		return CommandState{Enabled: usable(state), Checked: state.DesiredPlaying}
	case Mute:
		return CommandState{Enabled: usable(state), Checked: state.Volume == 0}
	case Theater:
		return CommandState{Enabled: player.RealContent && !frame.pane.full && !closed(state), Checked: player.theater}
	case Danmaku:
		return CommandState{Enabled: player.Danmaku != nil && !closed(state), Checked: player.Danmaku != nil && player.Danmaku.Settings().Visible}
	}
	return CommandState{}
}

func (v *Client) Perform(command Command) {
	if !v.CommandState(command).Enabled {
		return
	}
	switch command {
	case Search:
		v.searchInput.Focus()
	case Back:
		switch v.tab {
		case playerTab:
			v.leavePlayer(v.navigation)
		case accountTab:
			v.DismissAccount()
		case historyTab, cloudTab:
			v.show(playerTab)
		}
	case Sidebar:
		v.toggleSidebar()
	case Grid, List:
		v.feed.setList(command == List)
	case Refresh:
		if v.tab == feedTab {
			v.feed.requestRefresh(v.feed.snapshot())
		} else {
			v.doLibrary(v.library.state, LibraryAction{Refresh: true})
		}
	case PlayPause:
		v.player.action(v.player.Player.Toggle)
	case Mute:
		v.player.action(v.player.Player.ToggleMute)
	case Theater:
		v.player.toggleTheater()
	case Danmaku:
		v.player.toggleDanmaku()
	}
	v.invalidate()
}

func (v *Client) toggleSidebar() {
	if v.tab == playerTab {
		v.playerSidebar = !v.playerSidebar
	} else {
		v.sidebarHidden = !v.sidebarHidden
	}
	v.invalidate()
}

func (v *Client) trackPopup(open *gui.Signal[bool]) {
	gui.Watch(open.Get, func(active, _ bool) {
		if active {
			v.popup = open
		} else if v.popup == open {
			v.popup = nil
		}
	})
	gui.OnCleanup(func() {
		if v.popup == open {
			v.popup = nil
		}
	})
}
