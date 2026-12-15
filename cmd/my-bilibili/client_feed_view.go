package main

import "my-bilibili/internal/catalog"

func (a *clientApplication) syncFeed() {
	a.core.tickFeed()
	a.publishFeed()
	a.core.recommendationRoute(a.shell.RecommendationsVisible())
}

func (a *clientApplication) publishFeed() {
	c, g := a.core, a.core.group
	if !c.feedEligible() {
		a.shell.SetRecommendationFeed(0, catalog.RecommendationState{}, false, c.feedNotice(), nil, nil, nil, nil)
		return
	}
	state := g.feed.State()
	state.LifecycleRevision += g.feedControlBase
	if g.feedReset {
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
	a.shell.SetRecommendationFeed(scope, state, true, c.feedNotice(), scopeCoverView{g},
		open, c.refreshFeed, c.retryFeed)
}
