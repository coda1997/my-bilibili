package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	catalogview "my-bilibili/internal/desktop/catalog"
)

type NavigationID struct {
	ScopeRevision uint64
	Sequence      uint64
}

type TemporaryPane uint8

const (
	HistoryPane TemporaryPane = iota + 1
	AccountPane
	SaveAccountPane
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
	if v.History != nil {
		v.History.ResetMedia()
	}
	v.dismissSave()
	v.SetSaveBusy(false)
	v.scope = revision
	if v.recent != nil {
		v.recent.Set(nil)
		// Text editing history belongs to the signal, including undo after a remount.
		v.query = gui.NewSignal("")
	}
	v.paneEpoch++
	v.feed.hide()
	v.feed.scroll = gui.NewScrollState()
	v.feed.restore = nil
	v.SetLibrary(LibraryState{})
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
	v.invalidate()
}

func (v *Client) AcceptOpen(id NavigationID) bool {
	return v.AcceptOpenEntry(id, catalog.Entry{})
}

func (v *Client) AcceptOpenEntry(id NavigationID, entry catalog.Entry) bool {
	if id.ScopeRevision == 0 || id.ScopeRevision != v.scope || id.Sequence <= v.sequence {
		return false
	}
	v.dismissSave()
	origin := v.tab
	if origin == accountTab {
		origin = v.accountOrigin
	}
	var card catalog.Summary
	var images catalogview.CoverRenderer
	mark := returnBookmark{route: origin, scope: v.scope, field: v.openFromField}
	switch origin {
	case feedTab:
		mark.card, mark.grid = v.feed.opening, v.feed.bookmark()
		if i := v.feed.index(mark.card); i >= 0 {
			card, images = v.feed.cards[i], v.feed.covers
		}
	case followingTab, cloudTab, laterTab, favoritesTab:
		mark.card, mark.grid = v.library.grid.opening, v.library.grid.bookmark()
		if i := v.library.grid.index(mark.card); i >= 0 {
			card, images = v.library.grid.cards[i], v.library.grid.covers
		}
	case catalogTab:
		if v.Catalog != nil {
			mark.result = v.Catalog.OpeningResult()
			card, images = v.Catalog.OpeningSummary()
		}
	case playerTab:
		if v.player != nil && v.player.Panel != nil && v.player.Panel.Result != nil {
			for _, item := range v.player.Panel.Result.Videos {
				if string(item.ID) == entry.ID {
					card, images = item, v.player.Panel.Covers
					break
				}
			}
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
	v.openingCard, v.openingImages = card, images
	v.invalidate()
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
		v.invalidate()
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
	if v.openError != code || v.canRetry != retryable {
		v.openError, v.canRetry = code, retryable
		v.invalidate()
	}
	return true
}

func (v *Client) clearNavigation() {
	if v.player != nil {
		v.detachPlayer()
	}
	v.player = nil
	v.navigation, v.bookmark = NavigationID{}, returnBookmark{}
	v.openingCard, v.openingImages = catalog.Summary{}, nil
	v.openError, v.canRetry, v.suspendFailed = catalog.None, false, false
}

func (v *Client) Back(id NavigationID) bool {
	if !v.matches(id) {
		return false
	}
	mark := v.bookmark
	v.clearNavigation()
	v.show(mark.route)
	v.focusField = mark.field
	switch mark.route {
	case feedTab:
		v.feed.restore = &mark.grid
		v.feed.restore.focus = mark.card
		v.focusRoute = !mark.field && mark.card == ""
	case followingTab, cloudTab, laterTab, favoritesTab:
		v.library.grid.restore = &mark.grid
		v.library.grid.restore.focus = mark.card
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
		v.invalidate()
	}
}

func (pane TemporaryPane) route() (clientRoute, bool) {
	switch pane {
	case HistoryPane:
		return historyTab, true
	case AccountPane, SaveAccountPane:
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

func (v *Client) openingPreview(width float32, ink style.Color) {
	if v.openingCard.Title == "" {
		return
	}
	gui.Row().Style(style.Width(max(1, width)), style.Gap(12), style.Align(style.Center)).Children(func() {
		if v.openingImages != nil && v.openingCard.CoverID != "" && width > 240 {
			gui.Box().Style(style.Size(128, 72), style.Radius(8), style.Overflow(style.Clip)).Children(func() { v.openingImages.Render(gui.Current(), v.openingCard.CoverID, 128, 72) })
		}
		gui.Text(v.openingCard.Title).Style(style.Width(0), style.Grow(1), style.FontSize(16), style.FontWeight(style.Semibold), style.MaxLines(2), style.TextColor(ink))
	})
}

func (v *Client) renderDetail(context *gui.Context, pane clientPane, width, height float32, shortcuts func() bool) {
	if pane.player != nil {
		v.paintPlayer(context, pane.player, width, height, false, shortcuts)
		return
	}
	text := "正在准备视频…"
	if pane.openError != catalog.None {
		text = contentMessage(pane.openError)
	}
	gui.Column().Key("client-detail-state").Style(style.Width(width), style.Height(height), style.Padding(24), style.Gap(12)).Children(func() {
		v.openingPreview(width-48, style.Palette.Text)
		gui.Text(text).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		if pane.canRetry {
			gui.Button("重试打开视频").Key("client-retry-navigation").Style(style.Height(32)).
				Disabled(func() bool { return pane.closing || v.presentation.Get().Switching }).OnClick(func() {
				if !v.matches(pane.navigation) || !v.canRetry || v.RetryOpen == nil {
					return
				}
				err := v.RetryOpen(pane.navigation)
				if v.matches(pane.navigation) {
					navigationToast(err)
				}
				v.invalidate()
			})
		}
	})
}
