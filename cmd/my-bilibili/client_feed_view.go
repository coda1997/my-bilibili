package main

import (
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
)

func (a *clientApplication) syncFeed() {
	a.core.tickFeed()
	a.publishFeed()
	a.core.recommendationRoute(a.shell.RecommendationsVisible())
}

func (a *clientApplication) publishFeed() {
	c, g := a.core, a.core.group
	if !c.feedEligible() {
		state := catalog.RecommendationState{}
		var retry func(uint64, uint64) error
		if s := c.account.Snapshot(); s.Phase == account.VerifyFailed && s.Stored && !s.Busy && !s.CloseRequested {
			state.Retryable = true
			state.LifecycleRevision = s.Generation
			retry = func(_, generation uint64) error {
				if !c.feedRoute || c.account.Snapshot().Generation != generation {
					return catalog.Canceled
				}
				err := c.account.RetryVerify()
				a.wake()
				a.publishFeed()
				return err
			}
		}
		a.shell.SetRecommendationFeed(0, state, false, c.feedNotice(), nil, nil, nil, retry, nil)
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
	// Input can discover an expired session between scheduled UI updates.
	result := func(err error) error {
		a.wake()
		if err != nil && !c.feedEligible() {
			a.publishFeed()
		}
		return err
	}
	open := func(entry catalog.Entry) error {
		if !c.feedRoute || c.group != g || g.scope.State().Revision != scope {
			return catalog.Invalid
		}
		if !c.checkFeedSession() {
			return result(catalog.Invalid)
		}
		return c.OpenEntry(entry)
	}
	refresh := func(scope, revision uint64) error { return result(c.refreshFeed(scope, revision)) }
	retry := func(scope, revision uint64) error { return result(c.retryFeed(scope, revision)) }
	more := func(scope, revision uint64) error { return result(c.loadMoreFeed(scope, revision)) }
	a.shell.SetRecommendationFeed(scope, state, true, "", scopeCoverView{g}, open, refresh, retry, more)
}
