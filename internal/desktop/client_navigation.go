package desktop

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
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
	CreatorPane
)

type returnBookmark struct {
	route   clientRoute
	scope   uint64
	field   bool
	result  catalog.VideoID
	grid    browse.Bookmark
	creator *CreatorVisit
}

func (v *Client) landing() clientRoute {
	if v.feed.Available() {
		return feedTab
	}
	return catalogTab
}

func (v *Client) SetScope(revision uint64) {
	if v.scope == revision {
		return
	}
	v.dismissSave()
	v.save.last = nil
	for _, marks := range v.save.marks {
		marks.Set(make(map[catalog.VideoID]bool))
	}
	v.SetSaveBusy(false)
	v.scope = revision
	if v.recent != nil {
		v.recent.Set(nil)
		// Text editing history belongs to the signal, including undo after a remount.
		v.query = gui.NewSignal("")
	}
	v.paneEpoch++
	v.feed.ResetScroll()
	v.SetLibrary(browse.State{})
	v.live.Reset()
	if v.Catalog != nil {
		v.Catalog.Hide()
	}
	landing := v.landing()
	if v.tab == playerTab || v.tab == catalogTab && !v.feed.Live() || v.tab == feedTab || v.tab == creatorTab {
		v.show(landing)
	}
	v.creator, v.pendingCreator = nil, nil
	if v.accountOrigin != cloudTab {
		v.accountOrigin = landing
	}
	v.clearNavigation()
	v.invalidate()
}

func (v *Client) AcceptOpen(id NavigationID) bool {
	return v.AcceptOpenEntry(id, catalog.Entry{})
}

func openingMatchesEntry(cardID catalog.VideoID, entry catalog.Entry) bool {
	switch entry.Kind {
	case catalog.BVEntry:
		return string(cardID) == entry.ID
	case catalog.LiveEntry:
		return string(cardID) == "live:"+entry.ID
	default:
		return false
	}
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
	var opening video.Opening
	mark := returnBookmark{route: origin, scope: v.scope, field: v.openFromField}
	switch origin {
	case feedTab:
		mark.grid, opening = v.feed.Opening()
	case liveTab:
		mark.grid, opening = v.live.Opening()
	case creatorTab:
		mark.creator = v.creator
		mark.grid, opening = v.creator.view.Opening()
	case followingTab, cloudTab, laterTab, favoritesTab:
		mark.grid, opening = v.library.Opening()
	case catalogTab:
		if v.Catalog != nil {
			opening = v.Catalog.OpeningResult()
			mark.result = opening.Card.ID
		}
	case playerTab:
		if v.player != nil && v.player.Panel != nil {
			opening = v.player.Panel.Opening()
		}
	}
	if v.returnPicture == nil && v.navigation != (NavigationID{}) && (origin == playerTab || origin != creatorTab && !mark.field && mark.grid.Focus == "" && mark.result == "") {
		mark = v.bookmark
	} else if origin == playerTab {
		mark.route = v.landing()
	}
	if v.canRetry && origin == playerTab && entry == v.entry && entry.ID != "" {
		opening = video.Opening{Card: v.opening.Card, Images: v.opening.Images}
	} else if entry.ID != "" && !openingMatchesEntry(opening.Card.ID, entry) {
		opening = video.Opening{}
	}
	v.show(playerTab)
	v.clearNavigation()
	v.sequence, v.navigation, v.bookmark, v.entry = id.Sequence, id, mark, entry
	v.opening = opening
	v.invalidate()
	return true
}

func (v *Client) matches(id NavigationID) bool {
	return id != (NavigationID{}) && id == v.navigation && id.ScopeRevision == v.scope
}

func (v *Client) Mount(id NavigationID, player *playerview.View) bool {
	if !v.matches(id) || v.openError != catalog.None || player == nil {
		return false
	}
	if v.returnPicture != nil {
		return true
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
	v.pendingCreator = nil
	v.returnPicture = nil
	if v.player != nil {
		v.detachPlayer()
	}
	v.player = nil
	v.navigation, v.bookmark = NavigationID{}, returnBookmark{}
	v.entry = catalog.Entry{}
	v.opening = video.Opening{}
	v.openError, v.canRetry, v.suspendFailed = catalog.None, false, false
}

func (v *Client) Back(id NavigationID) bool {
	if !v.matches(id) {
		return false
	}
	mark, floating := v.bookmark, v.returnPicture != nil
	v.clearNavigation()
	if floating {
		v.invalidate()
	} else {
		v.restoreBookmark(mark)
	}
	return true
}

// FloatPlayer keeps the visit but releases the main window's input and
// presentation. Browsing must not suspend or retire this visit.
func (v *Client) FloatPlayer(id NavigationID, restore func()) bool {
	if !v.matches(id) || v.tab != playerTab || v.player == nil || v.player.Fullscreen() || restore == nil {
		return false
	}
	v.restoreBookmark(v.bookmark)
	v.player, v.returnPicture = nil, restore
	return true
}

func (v *Client) RestorePlayer(id NavigationID, player *playerview.View) bool {
	if !v.matches(id) || v.returnPicture == nil || player == nil {
		return false
	}
	v.bookmark = v.browseBookmark()
	v.returnPicture, v.player = nil, player
	v.show(playerTab)
	return true
}

func (v *Client) browseBookmark() returnBookmark {
	route := v.tab
	if route == accountTab {
		route = v.accountOrigin
	}
	mark := returnBookmark{route: route, scope: v.scope}
	switch route {
	case feedTab:
		mark.grid = v.feed.Bookmark()
	case liveTab:
		mark.grid = v.live.Bookmark()
	case followingTab, cloudTab, laterTab, favoritesTab:
		mark.grid = v.library.Bookmark()
	case creatorTab:
		mark.creator = v.creator
		mark.grid = v.creator.view.Bookmark()
	}
	return mark
}

func (v *Client) restoreBookmark(mark returnBookmark) {
	v.show(mark.route)
	v.focusField = mark.field
	switch mark.route {
	case creatorTab:
		v.creator = mark.creator
		v.creator.view.Restore(mark.grid)
	case feedTab:
		v.feed.Restore(mark.grid)
		v.focusRoute = !mark.field && mark.grid.Focus == ""
	case liveTab:
		v.live.Restore(mark.grid)
		v.focusRoute = !mark.field && mark.grid.Focus == ""
	case followingTab, cloudTab, laterTab, favoritesTab:
		v.library.Restore(mark.grid)
		v.focusRoute = !mark.field && mark.grid.Focus == ""
	case catalogTab:
		if !mark.field && (v.Catalog == nil || !v.Catalog.RestoreResult(mark.result)) {
			v.focusRoute = true
		}
	}
}

func (v *Client) CommitSuspend(id NavigationID, pane TemporaryPane) bool {
	if !v.matches(id) || v.tab != playerTab || v.player == nil {
		return false
	}
	target, ok := pane.route()
	if !ok {
		return false
	}
	if pane == CreatorPane {
		if v.pendingCreator == nil {
			return false
		}
		v.creator, v.pendingCreator = v.pendingCreator, nil
	}
	v.suspendFailed = false
	v.show(target)
	if pane == HistoryPane {
		v.focusRoute = true
	}
	return true
}

func (v *Client) SuspendFailed(id NavigationID) {
	if v.matches(id) && v.tab == playerTab {
		v.pendingCreator = nil
		v.suspendFailed = true
		v.invalidate()
	}
}

func (pane TemporaryPane) route() (clientRoute, bool) {
	switch pane {
	case HistoryPane:
		return cloudTab, true
	case AccountPane, SaveAccountPane:
		return accountTab, true
	case CreatorPane:
		return creatorTab, true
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
	if v.returnPicture == nil && v.navigation != (NavigationID{}) {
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

func (v *Client) RestoreOpening(id NavigationID, card catalog.Summary, images video.Images) {
	if v.matches(id) && v.player == nil {
		v.opening = video.Opening{Card: card, Images: images}
	}
}

func (v *Client) renderDetail(context *gui.Context, pane clientPane, width, height float32, shortcuts func() bool) {
	if pane.player != nil {
		v.paintPlayer(context, pane.player, width, height, false, shortcuts)
		return
	}
	live := v.entry.Kind == catalog.LiveEntry
	text := "正在准备视频…"
	retryLabel := "重试打开视频"
	if live {
		text = "正在准备直播间…"
		retryLabel = "重试打开直播间"
	}
	if pane.openError != catalog.None {
		text = feedback.ContentMessage(pane.openError)
	}
	status := func() {
		basic.Text(text).Style(basic.Hint, basic.Status, style.MaxWidth(max(1, width-76)))
		if pane.canRetry {
			basic.Button(retryLabel, basic.SecondaryAction).Key("client-retry-navigation").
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
	}
	if live {
		playerview.LiveOpeningPage(width, height, v.opening, status)
		return
	}
	playerview.OpeningPage(width, height, v.opening, status)
}
