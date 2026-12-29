package main

import (
	"slices"

	gui "github.com/egoist/mygo/ui"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/desktop/covers"
	catalogview "my-bilibili/internal/desktop/pages/catalog"
)

type clientScope struct {
	retiredReads            []<-chan struct{}
	profile                 desktop.AccountProfile
	profileFace             string
	saving                  *saveOperation
	engaging                *engagementOperation
	coinFloor               map[catalog.VideoID]int
	savedTarget             *desktop.SaveTarget
	saved                   *desktop.SaveStatus
	scope                   *transport.Scope
	catalog                 *catalogapi.Client
	browser                 *catalog.Browser
	library                 clientLibrary
	live                    clientLive
	creator                 clientCreator
	cloud                   *cloudHistory
	covers                  *covers.Presenter
	coverView               *gui.Signal[*covers.Presenter]
	view                    *catalogview.View
	video                   *clientVideo
	retiring, coverRetiring bool
	coverSource             catalog.CoverSource
	feed                    *catalog.RecommendationFeed
	feedEligible            bool
	feedReset               bool
	feedBlocked             catalog.Code
	feedControlBase         uint64
}

// A retired panel or danmaku loader has no access to the new player. Keep
// ownership of its completion until the worker exits, even across rapid Back.
func (g *clientScope) drainVideoReads(v *clientVideo) {
	for _, done := range []<-chan struct{}{v.related.done, v.comments.done} {
		if done != nil && !channelDone(done) {
			g.retiredReads = append(g.retiredReads, done)
		}
	}
	if v.loader != nil && !channelDone(v.loader.Done()) {
		g.retiredReads = append(g.retiredReads, v.loader.Done())
	}
}

// Check account expiry before accepting results. Keep a retiring scope until
// all of its workers have joined, including those from a partial bind.
func (c *clientCore) syncScope() {
	if g := c.group; g != nil {
		g.retiredReads = slices.DeleteFunc(g.retiredReads, channelDone)
	}
	state := c.config.service.State()
	if state.ExpiredEpoch != 0 {
		c.account.SessionExpired(state.ExpiredEpoch)
		state = c.config.service.State()
	}
	if g := c.group; g != nil && (g.scope.State().Closed || g.scope.State().Revision != state.Revision) {
		c.cancelPendingVideo()
		c.lastRequest = nil
		c.navigationError, c.openError = catalog.None, catalog.None
		c.retireScope()
	}
	if c.group != nil && c.group.retiring && scopeDone(c.group) {
		c.collectFeedMetrics()
		c.group = nil
	}
	if c.group == nil && !state.Closed {
		c.bindScope()
	}
}

func (c *clientCore) bindScope() {
	bound, err := c.config.service.Bind()
	if err != nil {
		c.navigationError = catalog.FailureCode(err)
		return
	}
	g := &clientScope{scope: bound}
	if c.config.fixedReads {
		g.catalog = catalogapi.New(bound, c.config.coverTransport)
	} else {
		g.catalog = catalogapi.NewInteractive(bound, c.config.coverTransport, c.config.imageCache)
	}
	g.coverSource = g.catalog
	if c.config.newCoverSource != nil {
		g.coverSource = c.config.newCoverSource(bound, g.catalog)
	}
	g.browser, err = catalog.NewBrowser(&countedSearch{source: g.catalog, metrics: c.config.metrics})
	if err == nil {
		g.covers, err = covers.New(g.coverSource)
	}
	if err == nil {
		g.view, err = catalogview.New(g.browser, c.OpenEntry, scopeCoverView{g})
	}
	c.group = g
	if err == nil {
		err = g.browser.Start(bound.Context())
	}
	if err == nil {
		err = g.covers.Start(bound.Context())
	}
	if err == nil && c.config.newFeed != nil {
		g.feed, err = catalog.NewRecommendationFeed(c.config.newFeed(bound, g.catalog))
		if err == nil {
			err = g.feed.Start(bound.Context())
		}
	}
	if err != nil {
		c.navigationError = catalog.FailureCode(err)
		c.retireScope()
	}
}

func (c *clientCore) retireScope() {
	g := c.group
	if g == nil || g.retiring {
		return
	}
	g.retiring = true
	g.library.clear()
	g.live.clear()
	g.cancelCreator()
	if g.saving != nil {
		g.saving.cancel()
	}
	g.savedTarget, g.saved = nil, nil
	if g.video != nil {
		c.observeHistory(g.video)
		c.retireVideo(g.video)
	}
	if g.browser != nil {
		g.browser.Close()
	}
	if g.feed != nil {
		g.feed.Close()
	}
	if g.view != nil {
		g.view.Close()
	}
	c.retireCovers()
	if g.cloud != nil {
		g.retiredReads = append(g.retiredReads, g.cloud.done)
		if c.closing {
			close(g.cloud.wake)
			return
		}
		g.cloud.cancel()
	}
	g.catalog.Close()
}

func scopeDone(g *clientScope) bool {
	return g == nil || len(g.retiredReads) == 0 && (g.saving == nil || channelDone(g.saving.done)) &&
		(g.engaging == nil || channelDone(g.engaging.done)) && g.library.joined() && g.live.joined() && (g.feed == nil || channelDone(g.feed.Done())) &&
		(g.browser == nil || channelDone(g.browser.Done())) &&
		(g.covers == nil || channelDone(g.covers.Done())) && videoDone(g.video)
}
