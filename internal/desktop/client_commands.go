package desktop

import (
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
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
	GoFeed
	GoLive
	GoCatalog
	GoFollowing
	GoHistory
	GoLater
	GoFavorites
	GoAccount
	DurationAll
	DurationShort
	DurationMedium
	DurationLong
)

var destinations = map[Command]clientRoute{
	GoFeed: feedTab, GoLive: liveTab, GoCatalog: catalogTab, GoFollowing: followingTab, GoHistory: cloudTab,
	GoLater: laterTab, GoFavorites: favoritesTab, GoAccount: accountTab,
}

func (v *Client) destinationEnabled(tab clientRoute) bool {
	switch tab {
	case feedTab:
		return v.feed.Available()
	case liveTab:
		return v.LiveAction != nil
	case catalogTab:
		return v.Catalog != nil
	case accountTab:
		return v.Account != nil && v.tab != accountTab
	case cloudTab:
		return true
	default:
		return v.LibraryAction != nil
	}
}

// Menu and sidebar navigation share the same suspend and return paths.
func (v *Client) navigateTo(tab clientRoute) {
	if v.tab == tab && tab != catalogTab {
		return
	}
	switch tab {
	case cloudTab:
		v.temporary(HistoryPane)
	case accountTab:
		v.temporary(AccountPane)
	case catalogTab:
		v.ShowCatalog()
		v.focusField = v.tab == catalogTab
	default:
		v.browse(tab)
	}
	if v.tab == tab && tab != catalogTab && tab != accountTab {
		v.focusRoute = true
	}
	v.invalidate()
}

type CommandState struct{ Enabled, Checked bool }

func (v *Client) CommandState(command Command) CommandState {
	if v.presentation == nil {
		return CommandState{}
	}
	frame := v.presentation.Peek()
	player := v.player
	onPlayer := v.tab == playerTab && player != nil && v.PlayerVisible()
	blocked := frame.Closing || v.save.target != nil && v.save.target.Peek() != nil || v.popup != nil && v.popup.Peek()
	if onPlayer && player.BlocksCommands() {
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
	if tab, ok := destinations[command]; ok {
		return CommandState{Enabled: !frame.pane.full && !frame.Switching && v.destinationEnabled(tab), Checked: v.tab == tab}
	}
	switch command {
	case DurationAll, DurationShort, DurationMedium, DurationLong:
		return CommandState{Enabled: v.tab == feedTab && v.feed.CanChangeLayout(), Checked: v.tab == feedTab && v.feed.DurationFilter() == int(command-DurationAll)}
	case Back:
		return CommandState{Enabled: !frame.pane.full && !frame.Switching && (v.tab == playerTab && !frame.backDisabled || v.tab == accountTab || v.tab == creatorTab || v.tab == cloudTab && player != nil && v.matches(v.navigation))}
	case Sidebar:
		return CommandState{Enabled: !frame.pane.full, Checked: sidebarWidth(frame.pane, v.context.Size().Peek().Width) > 0}
	case Grid, List:
		return CommandState{Enabled: v.tab == feedTab && v.feed.CanChangeLayout(), Checked: v.tab == feedTab && v.feed.List() == (command == List)}
	case Refresh:
		if v.tab == feedTab {
			return CommandState{Enabled: v.feed.CanRefresh()}
		}
		if v.tab == liveTab {
			section := v.live.Section()
			eligible := section == browse.LiveRecommendSection || frame.AccountPhase == account.SignedIn
			return CommandState{Enabled: v.LiveAction != nil && eligible && v.live.State().Section == section && !v.live.State().Loading && !v.live.State().LoadingMore}
		}
		if onPlayer {
			state := player.Player.State()
			if state.Video.IsLive() {
				return CommandState{Enabled: !playerview.Closed(state) && state.ResolvingPart == ""}
			}
		}
		section := v.LibrarySection()
		return CommandState{Enabled: section != 0 && v.library.State().Section == section && !v.library.State().Loading && v.LibraryAction != nil}
	}
	if !onPlayer {
		return CommandState{}
	}
	state := player.Player.State()
	switch command {
	case PlayPause:
		return CommandState{Enabled: playerview.Usable(state), Checked: state.DesiredPlaying}
	case Mute:
		return CommandState{Enabled: playerview.Usable(state), Checked: state.Volume == 0}
	case Theater:
		return CommandState{Enabled: player.RealContent && !frame.pane.full && !playerview.Closed(state), Checked: player.Theater()}
	case Danmaku:
		return CommandState{Enabled: !state.Video.IsLive() && player.Danmaku != nil && !playerview.Closed(state), Checked: !state.Video.IsLive() && player.Danmaku != nil && player.Danmaku.Settings().Visible}
	}
	return CommandState{}
}

func (v *Client) Perform(command Command) {
	if !v.CommandState(command).Enabled {
		return
	}
	if tab, ok := destinations[command]; ok {
		v.navigateTo(tab)
		return
	}
	switch command {
	case DurationAll, DurationShort, DurationMedium, DurationLong:
		v.feed.SetDurationFilter(int(command - DurationAll))
	case Search:
		v.selectQuery()
	case Back:
		switch v.tab {
		case playerTab:
			v.leavePlayer(v.navigation)
		case accountTab:
			v.DismissAccount()
		case creatorTab:
			v.backCreator()
		case cloudTab:
			v.show(playerTab)
		}
	case Sidebar:
		v.toggleSidebar()
	case Grid, List:
		v.feed.SetList(command == List)
	case Refresh:
		if v.tab == feedTab {
			v.feed.Refresh()
		} else if v.tab == liveTab {
			_ = v.doLive(v.live.State(), browse.LiveAction{Section: v.live.Section(), Refresh: true})
		} else if v.tab == playerTab && v.player != nil && v.player.Player.State().Video.IsLive() {
			v.player.RefreshLive()
		} else {
			v.doLibrary(v.library.State(), browse.Action{Refresh: true})
		}
	case PlayPause:
		v.player.TogglePlayback()
	case Mute:
		v.player.ToggleMute()
	case Theater:
		v.player.ToggleTheater()
	case Danmaku:
		v.player.ToggleDanmaku()
	}
	v.invalidate()
}

func (v *Client) toggleSidebar() {
	if v.tab == playerTab {
		v.playerSidebar = !v.playerSidebar
	} else {
		if v.tab == feedTab {
			v.feed.PrepareReflow()
		} else if v.tab == liveTab {
			v.live.PrepareReflow()
		}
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
