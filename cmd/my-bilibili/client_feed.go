package main

import (
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
)

func (c *clientCore) feedEligible() bool {
	g := c.group
	if c.closing || g == nil || g.retiring || g.feed == nil {
		return false
	}
	s, bound, current := c.account.Snapshot(), g.scope.State(), c.config.service.State()
	return guestFeedAccount(s) &&
		!bound.Authenticated && !bound.Closed && !current.Closed && bound.Revision == current.Revision
}

func guestFeedAccount(s account.State) bool {
	return s.Phase == account.SignedOut && !s.Stored && !s.Unsaved && !s.Busy && !s.CloseRequested
}

// Recheck before accepting worker results, not just when rendering or clicking.
func (c *clientCore) tickFeed() {
	g := c.group
	if g == nil || g.feed == nil || g.retiring {
		return
	}
	eligible := c.feedEligible()
	if !eligible && g.feedEligible {
		if state := g.feed.State(); state.Blocked {
			g.feedBlocked = state.Error
		}
		g.feed.Close()
		g.feedReset = true
		c.retireCovers()
	}
	g.feedEligible = eligible
	if g.feedReset {
		if !eligible || !channelDone(g.feed.Done()) || g.feedBlocked != catalog.None {
			return
		}
		// Eligibility can be revoked without replacing the transport scope (for
		// example Begin then Cancel). Rejoin first and start with no old intent.
		feed, err := catalog.NewRecommendationFeed(c.config.newFeed(g.scope, g.catalog))
		if err != nil {
			c.navigationError = catalog.FailureCode(err)
			return
		}
		if err = feed.Start(g.scope.Context()); err != nil {
			feed.Close()
			c.navigationError = catalog.FailureCode(err)
			return
		}
		c.collectFeedMetrics()
		g.feedControlBase += g.feed.State().LifecycleRevision + 1
		g.feed, g.feedReset = feed, false
	}
	g.feed.Tick()
	if eligible && c.feedRoute {
		_ = g.feed.EnsureLoaded()
	}
}

func (c *clientCore) recommendationRoute(visible bool) {
	if c.feedRoute == visible {
		return
	}
	c.feedRoute = visible
	if g := c.group; g != nil && g.feed != nil && !visible {
		g.feed.LeaveRoute()
		c.coverDemand = nil
		if g.covers != nil && !g.coverRetiring {
			_ = g.covers.SetVisible(nil)
		}
	}
	c.tickFeed()
}

func (c *clientCore) feedAction(scope, revision uint64, retry bool) error {
	g := c.group
	if !c.feedEligible() || !c.feedRoute || g.scope.State().Revision != scope {
		return catalog.Invalid
	}
	// Admission must not use a revision superseded by a just-completed result.
	c.tickFeed()
	if !c.feedEligible() || g != c.group || g.feedReset || g.feed.State().LifecycleRevision+g.feedControlBase != revision {
		return catalog.Invalid
	}
	if retry {
		return g.feed.Retry(revision - g.feedControlBase)
	}
	return g.feed.Refresh(revision - g.feedControlBase)
}

func (c *clientCore) refreshFeed(scope, revision uint64) error {
	return c.feedAction(scope, revision, false)
}
func (c *clientCore) retryFeed(scope, revision uint64) error {
	return c.feedAction(scope, revision, true)
}

func (c *clientCore) feedNotice() string {
	s := c.account.Snapshot()
	if s.Phase == account.SignedIn {
		return "已登录账号的首页推荐尚未开放。请前往「发现」，或退出登录后浏览访客推荐。"
	}
	if s.Busy {
		return "账号操作正在进行，推荐暂不可用。你仍可前往「发现」搜索或打开视频。"
	}
	if s.Error == account.Storage {
		return "登录存储操作尚未完成，请先在账号页处理。你仍可前往「发现」搜索视频。"
	}
	if s.Phase == account.Expired || s.Phase == account.VerifyFailed {
		return "登录已失效或尚未验证，请先在账号页处理。你仍可前往「发现」搜索视频。"
	}
	return "当前账号状态无法使用访客推荐。请在账号页处理，或前往「发现」搜索视频。"
}

func (c *clientCore) collectFeedMetrics() {
	if g := c.group; g != nil && g.feed != nil {
		m := g.feed.Metrics()
		c.retiredFeedMetrics.Calls += m.Calls
		c.retiredFeedMetrics.Peak = max(c.retiredFeedMetrics.Peak, m.Peak)
	}
}
