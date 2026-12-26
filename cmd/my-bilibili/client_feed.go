package main

import (
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
)

func (c *clientCore) feedEligible() bool {
	g := c.group
	if c.closing || g == nil || g.retiring || g.feed == nil {
		return false
	}
	s, bound, current := c.account.Snapshot(), g.scope.State(), c.config.service.State()
	return !current.Closed && bound.Revision == current.Revision && feedAccountMatches(s, bound)
}

// A pending restore, account change or failed save must never start a guest feed.
func feedAccountMatches(s account.State, bound transport.SessionState) bool {
	if s.Busy || s.Unsaved || s.CloseRequested || bound.Closed || s.SessionEpoch != bound.AccountEpoch {
		return false
	}
	switch s.Phase {
	case account.SignedIn:
		return s.Stored && bound.Authenticated && s.SessionEpoch != 0
	case account.SignedOut:
		return !s.Stored && !bound.Authenticated && s.SessionEpoch == 0
	default:
		return false
	}
}

// Check cached recommendations on UI updates and input. A hidden feed must
// not interrupt the user's search or playback. Painting only reads eligibility.
func (c *clientCore) checkFeedSession() bool {
	if !c.feedEligible() {
		return false
	}
	if c.feedRoute && c.group.scope.ExpireIfNeeded() {
		c.syncScope()
		return false
	}
	return true
}

// Recheck before accepting worker results, not just when rendering or clicking.
func (c *clientCore) tickFeed() {
	eligible := c.checkFeedSession()
	g := c.group
	if g == nil || g.feed == nil || g.retiring {
		return
	}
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
		c.clearCoverDemand()
	}
	c.tickFeed()
}

func (c *clientCore) feedAction(scope, revision uint64, action func(*catalog.RecommendationFeed, uint64) error) error {
	g := c.group
	if !c.feedEligible() || !c.feedRoute || g.scope.State().Revision != scope {
		return catalog.Invalid
	}
	// Admission must not use a revision superseded by a just-completed result.
	c.tickFeed()
	if !c.feedEligible() || g != c.group || g.feedReset || g.feed.State().LifecycleRevision+g.feedControlBase != revision {
		return catalog.Invalid
	}
	return action(g.feed, revision-g.feedControlBase)
}

func (c *clientCore) refreshFeed(scope, revision uint64) error {
	return c.feedAction(scope, revision, (*catalog.RecommendationFeed).Refresh)
}
func (c *clientCore) retryFeed(scope, revision uint64) error {
	return c.feedAction(scope, revision, (*catalog.RecommendationFeed).Retry)
}
func (c *clientCore) loadMoreFeed(scope, revision uint64) error {
	return c.feedAction(scope, revision, (*catalog.RecommendationFeed).LoadMore)
}

func (c *clientCore) feedNotice() string {
	s := c.account.Snapshot()
	if c.closing || s.CloseRequested {
		return "正在关闭客户端。"
	}
	if s.Busy {
		return "账号操作正在进行，推荐暂不可用。你仍可在「视频搜索」中输入关键词或粘贴链接。"
	}
	if s.Unsaved || s.Error == account.Storage {
		return "登录存储操作尚未完成，请先在账号页处理。你仍可使用「视频搜索」。"
	}
	if s.Phase == account.VerifyFailed {
		return "暂时无法确认登录状态，请重试。"
	}
	if s.Phase == account.Expired {
		return "登录已失效，请在账号页重新登录后查看推荐。"
	}
	if s.Phase == account.SignedIn {
		return "正在切换账号，请稍候。"
	}
	return "推荐暂不可用，请在账号页确认登录状态，或使用「视频搜索」。"
}

func (c *clientCore) collectFeedMetrics() {
	if g := c.group; g != nil && g.feed != nil {
		m := g.feed.Metrics()
		c.retiredFeedMetrics.Calls += m.Calls
		c.retiredFeedMetrics.Peak = max(c.retiredFeedMetrics.Peak, m.Peak)
	}
}
