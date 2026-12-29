package desktop

import (
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

func (v *Client) LiveVisible() bool { return v.tab == liveTab }

func (v *Client) LiveSection() browse.LiveSection { return v.live.Section() }

func (v *Client) ShowLive() {
	if v.LiveAction != nil {
		v.browse(liveTab)
	}
}

func (v *Client) SetLive(state browse.LiveState) {
	if v.live.Update(state) && v.tab == liveTab {
		v.paneEpoch++
		v.invalidate()
	}
}

func (v *Client) doLive(state browse.LiveState, action browse.LiveAction) error {
	if v.LiveAction == nil {
		return catalog.Canceled
	}
	if !action.SwitchSection && (state != v.live.State() || state.Loading) {
		return catalog.Canceled
	}
	err := v.LiveAction(state, action)
	if err != nil && (action.SwitchSection || state == v.live.State()) {
		navigationToast(err)
	}
	v.paneEpoch++
	v.invalidate()
	return err
}

func (v *Client) renderLive(width, height float32, closing bool) {
	v.live.Render(width, height, closing, browse.LiveOptions{
		Wake:        v.Wake,
		OpenCreator: v.OpenCreator,
		SignedIn:    v.presentation.Peek().AccountPhase == account.SignedIn,
		SignIn:      func() { v.temporary(AccountPane) },
		Do:          v.doLive,
	})
}
