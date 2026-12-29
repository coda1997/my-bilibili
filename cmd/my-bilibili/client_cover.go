package main

import (
	"slices"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/covers"
)

const maxVisibleCovers = 20

type scopeCoverView struct{ owner *clientScope }

func (v scopeCoverView) Render(c *gui.Context, id string, w, h float32) {
	v.withPresenter(func(presenter *covers.Presenter) {
		if presenter != nil {
			presenter.Render(c, id, w, h)
		}
	})
}

func (v scopeCoverView) Avatar(id, name string, size float32, fallback func()) {
	v.withPresenter(func(presenter *covers.Presenter) {
		if presenter == nil {
			fallback()
			return
		}
		presenter.Avatar(id, name, size, fallback)
	})
}

func (v scopeCoverView) presenter() *covers.Presenter {
	if v.owner.coverView == nil {
		v.owner.coverView = gui.NewSignal(v.owner.covers)
	}
	return v.owner.coverView.Get()
}

func (v scopeCoverView) CachedCover(id string) *gui.Bitmap {
	if p := v.presenter(); p != nil {
		return p.CachedCover(id)
	}
	return nil
}

func (v scopeCoverView) withPresenter(render func(*covers.Presenter)) {
	gui.DynamicOn(v.presenter, render)
}

func (a *clientApplication) coverDemand() {
	g := a.core.group
	if a.core.closing || g == nil || g.retiring {
		return
	}
	if a.shell.LibrarySection() != 0 && !a.libraryEligible(g) {
		a.core.clearCoverDemand()
		return
	}
	if a.shell.LiveVisible() && !a.liveEligible(g, a.shell.LiveSection()) {
		a.core.clearCoverDemand()
		return
	}
	if g.feed != nil && a.shell.RecommendationsVisible() && !a.core.feedEligible() {
		a.core.clearCoverDemand()
		return
	}
	if a.backend.verify != nil && (g.video == nil || g.video.session.State().DetailPhase != app.DetailReady) {
		return
	}
	ids := []string{}
	if a.mounted != nil && a.shell.PlayerVisible() && !a.mounted.player.Fullscreen() && !a.mounted.player.Theater() {
		state := a.mounted.session.State()
		if state.DetailPhase == app.DetailReady && state.Video.CoverID != "" {
			ids = append(ids, state.Video.CoverID)
		}
	}
	for _, id := range a.shell.VisibleCoverIDs() {
		if !slices.Contains(ids, id) && len(ids) < maxVisibleCovers {
			ids = append(ids, id)
		}
	}
	if a.backend.verify != nil {
		ids = a.backend.verify.FilterCovers(ids)
	}
	a.core.showAvatars = a.backend.verify == nil
	if a.backend.verify == nil && g.covers != nil {
		g.covers.SetNearby(a.shell.NearbyCoverIDs())
	}
	if err := a.core.SetCoverDemand(ids); err != nil {
		a.core.navigationError = catalog.FailureCode(err)
	}
}

func (c *clientCore) SetCoverDemand(ids []string) error {
	if c.closing {
		return catalog.Closed
	}
	if len(ids) > maxVisibleCovers {
		return catalog.Invalid
	}
	c.coverDemand = append(c.coverDemand[:0], ids...)
	return nil
}

func (c *clientCore) clearCoverDemand() {
	c.coverDemand = nil
	c.showAvatars = false
	if g := c.group; g.covers != nil && !g.coverRetiring {
		_ = g.covers.SetVisible(nil)
	}
}

// A replacement presenter becomes visible to mounted views only after Start.
func (c *clientCore) tickCovers() {
	g := c.group
	if g.covers == nil {
		presenter, err := covers.New(g.coverSource)
		if err == nil {
			err = presenter.Start(g.scope.Context())
		}
		if err != nil {
			if presenter != nil {
				presenter.Close()
			}
			c.navigationError = catalog.FailureCode(err)
			return
		}
		g.covers = presenter
		if g.coverView != nil {
			g.coverView.Set(presenter)
		}
	}
	if err := g.covers.SetViewport(c.coverDemand, c.showAvatars); err != nil {
		c.navigationError = catalog.FailureCode(err)
	}
	g.covers.Tick()
}

func (c *clientCore) retireCovers() {
	c.coverDemand = nil
	c.showAvatars = false
	if c.group != nil && c.group.covers != nil && !c.group.coverRetiring {
		c.group.covers.Close()
		c.group.coverRetiring = true
	}
}
