package desktop

import (
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

func (v *Client) LibrarySection() catalog.LibrarySection {
	switch v.tab {
	case followingTab:
		return catalog.Following
	case cloudTab:
		return catalog.CloudHistory
	case laterTab:
		return catalog.WatchLater
	case favoritesTab:
		return catalog.Favorites
	}
	return 0
}

func (v *Client) SetLibrary(state browse.State) {
	if v.library.Update(state) && v.LibrarySection() != 0 {
		v.libraryChanged()
	}
}

func (v *Client) libraryChanged() {
	v.paneEpoch++
	v.invalidate()
}

func (v *Client) doLibrary(state browse.State, action browse.Action) error {
	if v.LibraryAction == nil || state != v.library.State() || state.Section != v.LibrarySection() || state.Loading {
		return catalog.Canceled
	}
	err := v.LibraryAction(state, action)
	if err != nil && state == v.library.State() {
		navigationToast(err)
		v.invalidate()
	}
	return err
}

func (v *Client) cardOptions() browse.CardOptions {
	return browse.CardOptions{Wake: v.Wake, OpenCreator: v.OpenCreator, Actions: v.cardActions()}
}

func (v *Client) renderLibrary(width, height float32, closing bool) {
	section := v.LibrarySection()
	options := v.cardOptions()
	if section != catalog.WatchLater && section != catalog.CloudHistory {
		options.Progress = v.localProgress()
	}
	v.library.Render(width, height, closing, browse.LibraryOptions{
		CardOptions: options, Section: section, Title: libraryTitle(v.tab), SignedIn: v.presentation.Peek().AccountPhase == account.SignedIn,
		SignIn: func() { v.temporary(AccountPane) }, TrackPopup: v.trackPopup, LocalHistory: v.LocalHistory, Do: v.doLibrary, Changed: v.libraryChanged,
	})
}

func libraryTitle(tab clientRoute) string {
	switch tab {
	case followingTab:
		return "关注动态"
	case cloudTab:
		return "B 站历史"
	case laterTab:
		return "稍后再看"
	case favoritesTab:
		return "我的收藏"
	}
	return ""
}
