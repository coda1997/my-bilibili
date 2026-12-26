package desktop

import (
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

type CreatorAction uint8

const (
	CheckCreator CreatorAction = iota + 1
	ToggleFollow
	LoadSubmissions
)

// The bookmark retains this visit, not the player or any network workers.
type CreatorVisit struct {
	MID          int64
	view         browse.Creator
	origin       returnBookmark
	reopenPlayer func() error
}

func (visit *CreatorVisit) State() browse.CreatorState { return visit.view.State() }

func (v *Client) ActiveCreator() *CreatorVisit {
	if v.tab == creatorTab {
		return v.creator
	}
	return nil
}

func (v *Client) SetCreator(visit *CreatorVisit, state browse.CreatorState) {
	if visit.origin.scope == v.scope && visit.view.Update(state) && v.ActiveCreator() == visit {
		v.paneEpoch++
		v.invalidate()
	}
}

func (v *Client) ShowCreator(mid int64, reopenPlayer func() error) {
	visit := &CreatorVisit{MID: mid, origin: returnBookmark{route: v.tab, scope: v.scope}, reopenPlayer: reopenPlayer}
	switch v.tab {
	case playerTab:
		visit.origin = v.bookmark
		v.pendingCreator = visit
		v.temporary(CreatorPane)
		return
	case feedTab:
		visit.origin.grid = v.feed.Bookmark()
	case followingTab, cloudTab, laterTab, favoritesTab:
		visit.origin.grid = v.library.Bookmark()
	case creatorTab:
		visit.origin.creator = v.creator
		visit.origin.grid = v.creator.view.Bookmark()
	}
	v.show(creatorTab)
	v.creator = visit
}

func (v *Client) backCreator() {
	visit := v.ActiveCreator()
	if visit == nil || visit.origin.scope != v.scope {
		return
	}
	if visit.reopenPlayer != nil && v.matches(v.navigation) && v.player != nil {
		v.show(playerTab)
		return
	}
	if visit.reopenPlayer == nil {
		v.restoreBookmark(visit.origin)
	} else {
		if err := visit.reopenPlayer(); err != nil {
			navigationToast(err)
		} else {
			v.bookmark = visit.origin
		}
	}
}

func (v *Client) renderCreator(width, height float32, closing bool) {
	visit := v.creator
	s := visit.State()
	do := func(action CreatorAction) func() {
		return func() {
			if v.ActiveCreator() == visit && visit.State() == s && v.CreatorAction != nil {
				navigationToast(v.CreatorAction(visit, action))
			}
		}
	}
	opts := v.cardOptions()
	opts.OpenCreator = nil
	opts.Progress = v.localProgress()
	visit.view.Render(width, height, closing, browse.CreatorOptions{
		CardOptions: opts,
		Open: func(entry catalog.Entry) error {
			if v.ActiveCreator() != visit || v.Catalog == nil {
				return catalog.Canceled
			}
			err := v.Catalog.Open(entry)
			navigationToast(err)
			return err
		},
		SignIn: func() { v.temporary(AccountPane) }, Videos: do(LoadSubmissions),
		Follow: do(ToggleFollow), Check: do(CheckCreator),
	})
}
