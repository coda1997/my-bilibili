package main

import "my-bilibili/internal/catalog"

func (a *clientApplication) syncFeed() {
	c, g := a.core, a.core.group
	c.tickFeed()
	eligible := c.feedEligible()
	state := g.feed.State()
	state.LifecycleRevision += g.feedControlBase
	if !eligible {
		state = catalog.RecommendationState{}
	} else if g.feedReset {
		state = catalog.RecommendationState{Phase: catalog.RecommendationInitial}
		if g.feedBlocked != catalog.None {
			state.Phase, state.Error, state.Blocked = catalog.RecommendationFailed, g.feedBlocked, true
		}
	}
	scope := g.scope.State().Revision
	open := func(entry catalog.Entry) error {
		if !c.feedEligible() || !c.feedRoute || c.group != g || g.scope.State().Revision != scope {
			return catalog.Invalid
		}
		return c.OpenEntry(entry)
	}
	a.shell.SetRecommendationFeed(g.scope.State().Revision, state, eligible, c.feedNotice(), scopeCoverView{g},
		open, c.refreshFeed, c.retryFeed)
	c.recommendationRoute(a.shell.RecommendationsVisible())
}
