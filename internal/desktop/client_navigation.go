package desktop

import (
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

type NavigationID struct {
	ScopeRevision uint64
	Sequence      uint64
}

type TemporaryPane uint8

const (
	HistoryPane TemporaryPane = iota + 1
	AccountPane
)

type returnBookmark struct {
	route  clientRoute
	scope  uint64
	field  bool
	card   catalog.VideoID
	result catalog.VideoID
	part   catalog.PartRef
	replay bool
	grid   gridBookmark
}

func (v *Client) landing() clientRoute {
	if v.feed.available {
		return feedTab
	}
	return catalogTab
}

func (v *Client) SetScope(revision uint64) {
	if v.scope == revision {
		return
	}
	v.scope = revision
	v.feed.hide()
	v.feed.scroll.Y = 0
	v.feed.restore = nil
	if v.Catalog != nil {
		v.Catalog.Hide()
	}
	landing := v.landing()
	if v.tab == playerTab || v.tab == catalogTab && !v.feed.live || v.tab == feedTab {
		v.show(landing)
	}
	if v.accountOrigin != historyTab {
		v.accountOrigin = landing
	}
	v.clearNavigation()
	v.navigationError = catalog.None
}

func (v *Client) AcceptOpen(id NavigationID) bool {
	if id.ScopeRevision == 0 || id.ScopeRevision != v.scope || id.Sequence <= v.sequence {
		return false
	}
	origin := v.tab
	if origin == accountTab {
		origin = v.accountOrigin
	}
	mark := returnBookmark{route: origin, scope: v.scope, field: v.openFromField}
	switch origin {
	case feedTab:
		mark.card, mark.grid = v.feed.opening, v.feed.bookmark()
	case catalogTab:
		if v.Catalog != nil {
			mark.result = v.Catalog.OpeningResult()
		}
	case historyTab:
		if v.History != nil {
			mark.part, mark.replay = v.History.OpeningRecord()
		}
	}
	if v.navigation != (NavigationID{}) && (origin == playerTab || !mark.field && mark.card == "" && mark.result == "" && mark.part == (catalog.PartRef{})) {
		mark = v.bookmark
	} else if origin == playerTab {
		mark.route = v.landing()
	}
	v.show(playerTab)
	v.clearNavigation()
	v.sequence, v.navigation, v.bookmark = id.Sequence, id, mark
	v.navigationError = catalog.None
	return true
}

func (v *Client) matches(id NavigationID) bool {
	return id != (NavigationID{}) && id == v.navigation && id.ScopeRevision == v.scope
}

func (v *Client) Mount(id NavigationID, player *View) bool {
	if !v.matches(id) || v.openError != catalog.None || player == nil {
		return false
	}
	if v.player != player {
		v.detachPlayer()
		v.player = player
	}
	return true
}

func (v *Client) OpenFailed(id NavigationID, code catalog.Code, retryable bool) bool {
	if !v.matches(id) || code == catalog.None {
		return false
	}
	if v.player != nil {
		v.detachPlayer()
		v.player = nil
	}
	v.openError, v.canRetry = code, retryable
	return true
}

func (v *Client) clearNavigation() {
	if v.player != nil {
		v.detachPlayer()
	}
	v.player = nil
	v.navigation, v.bookmark = NavigationID{}, returnBookmark{}
	v.openError, v.canRetry, v.suspendFailed = catalog.None, false, false
}

func (v *Client) Back(id NavigationID) bool {
	if !v.matches(id) {
		return false
	}
	mark := v.bookmark
	v.clearNavigation()
	v.navigationError = catalog.None
	v.show(mark.route)
	v.focusField = mark.field
	switch mark.route {
	case feedTab:
		v.feed.restore = &mark.grid
		v.feed.restore.focus = mark.card
		v.focusRoute = !mark.field && mark.card == ""
	case catalogTab:
		if !mark.field && (v.Catalog == nil || !v.Catalog.RestoreResult(mark.result)) {
			v.focusRoute = true
		}
	case historyTab:
		if !mark.field && (v.History == nil || !v.History.RestoreRecord(mark.part, mark.replay)) {
			v.focusRoute = true
		}
	}
	return true
}

func (v *Client) CommitSuspend(id NavigationID, pane TemporaryPane) bool {
	if !v.matches(id) || v.tab != playerTab || v.player == nil {
		return false
	}
	target, ok := pane.route()
	if !ok {
		return false
	}
	v.suspendFailed = false
	v.show(target)
	return true
}

func (v *Client) SuspendFailed(id NavigationID) {
	if v.matches(id) && v.tab == playerTab {
		v.suspendFailed = true
	}
}

func (pane TemporaryPane) route() (clientRoute, bool) {
	switch pane {
	case HistoryPane:
		return historyTab, true
	case AccountPane:
		return accountTab, true
	default:
		return catalogTab, false
	}
}

func (v *Client) temporary(pane TemporaryPane) {
	if v.tab == playerTab && v.navigation != (NavigationID{}) && v.Suspend != nil {
		v.suspendFailed = false
		v.Suspend(v.navigation, pane)
		return
	}
	if target, ok := pane.route(); ok {
		v.show(target)
	}
}

func (v *Client) browse(route clientRoute) {
	if v.navigation != (NavigationID{}) {
		id := v.navigation
		if v.Leave == nil {
			return
		}
		v.Leave(id)
		if v.matches(id) {
			return
		}
	}
	v.show(route)
}

func (v *Client) renderDetail(c *gui.Context, s ClientStatus, width, height float32, shortcuts bool) {
	if v.player != nil {
		v.paintPlayer(c, v.player, width, height, false, shortcuts)
		return
	}
	text := "正在准备视频…"
	if v.openError != catalog.None {
		text = contentMessage(v.openError)
	}
	gui.Column(c.Key("client-detail-state")).Size(width, height).Padding(24).Gap(12).Children(func() {
		gui.Text(c, text).FontSize(15).TextColor(c.Theme().TextMuted)
		id := v.navigation
		if v.canRetry && v.RetryOpen != nil && gui.Button(c.Key("client-retry-navigation"), "重试打开视频").Height(32).
			Disabled(s.Switching || s.Closing).Clicked() && v.matches(id) {
			err := v.RetryOpen(id)
			if v.matches(id) {
				v.navigationError = contentCode(err)
			}
			c.Invalidate()
		}
	})
}
