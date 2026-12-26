package main

import (
	"context"
	"net/http"

	"my-bilibili/internal/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	danmakuapi "my-bilibili/internal/adapters/bilibili/danmaku"
	mediaapi "my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

// clientConfig selects the composition root's actual external capabilities.
// Construction transfers their ownership without starting network or file work.
type clientConfig struct {
	fixedReads      bool
	reportHistory   bool
	gateway         account.Gateway
	store           account.Store
	closeGateway    func()
	service         *transport.Client
	coverTransport  http.RoundTripper
	imageCache      *catalogapi.ImageCache
	historyStore    history.Store
	preferenceStore app.PreferenceStore
	opener          playback.Opener
	policy          playback.InputPolicy
	fixtureAudio    bool
	newSource       func(*transport.Scope, *catalogapi.Client, catalog.Entry) (app.Source, error)
	newSegments     func(*transport.Scope, catalog.Video) (danmaku.SegmentSource, error)
	feed            []catalog.Summary
	newFeed         func(*transport.Scope, *catalogapi.Client) catalog.RecommendationSource
	newCoverSource  func(*transport.Scope, catalog.CoverSource) catalog.CoverSource
	pauseSettled    func(playback.Engine) bool
	metrics         *clientMetrics
}

// Mutable composition state and its methods belong to the UI thread. Tick
// accepts completed retirement without waiting on channels, HTTP or files.
type clientCore struct {
	config   clientConfig
	account  *account.Manager
	history  *history.Manager
	group    *clientScope
	retiring mpv.Retirements

	feedRoute          bool
	retiredFeedMetrics catalog.RecommendationMetrics
	coverDemand        []string
	showAvatars        bool

	pending         *clientVideo
	lastRequest     *navigationRequest
	onOpen          func(desktop.NavigationID)
	firstPicture    func(playback.Engine) bool
	navigation      uint64
	navigationError catalog.Code
	openError       catalog.Code
	preferences     clientPreferences
	lastPlayback    playback.Snapshot

	visit             uint64
	watchedNavigation uint64
	watchedSequence   uint64

	ctx                      context.Context
	cancel                   context.CancelFunc
	started, closing, closed bool
	closeError               error
	joined                   <-chan struct{}
	done                     chan struct{}
}

func newClientCore(config clientConfig) (*clientCore, error) {
	if config.gateway == nil || config.store == nil || config.service == nil || config.historyStore == nil || config.opener == nil {
		return nil, catalog.Invalid
	}
	h, err := history.New(config.historyStore)
	if err != nil {
		return nil, err
	}
	if config.metrics == nil {
		config.metrics = &clientMetrics{}
	}
	if config.newSource == nil {
		config.newSource = func(scope *transport.Scope, details *catalogapi.Client, entry catalog.Entry) (app.Source, error) {
			return mediaapi.NewSource(scope, details, entry)
		}
	}
	if config.newSegments == nil {
		config.newSegments = func(scope *transport.Scope, video catalog.Video) (danmaku.SegmentSource, error) {
			return danmakuapi.New(scope, video)
		}
	}
	newAccount := account.NewWithPublisher
	if config.fixedReads {
		newAccount = account.NewSingleAttempt
	}
	core := &clientCore{
		config:       config,
		account:      newAccount(config.gateway, config.store, config.service),
		history:      h,
		preferences:  clientPreferences{current: app.DefaultPreferences()},
		done:         make(chan struct{}),
		lastPlayback: playback.Snapshot{State: playback.Idle, Rate: 1, Volume: 1},
	}
	if opener, ok := config.opener.(mpv.Opener); ok {
		opener.Retiring = &core.retiring
		core.config.opener = opener
	}
	return core, nil
}

func (c *clientCore) Start(parent context.Context) error {
	if c.closing {
		return catalog.Closed
	}
	if parent == nil || parent.Err() != nil {
		return catalog.Canceled
	}
	if c.started {
		return nil
	}
	c.started = true
	c.ctx, c.cancel = context.WithCancel(parent)
	c.preferences.start(c.config.preferenceStore)
	if err := c.history.Start(); err != nil {
		c.RequestClose(false)
		return err
	}
	if err := c.account.Restore(); err != nil {
		c.RequestClose(false)
		return err
	}
	c.bindScope()
	return nil
}

func channelDone(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func (c *clientCore) Tick() {
	if c.closed {
		return
	}
	c.retiring.Tick()
	c.history.Tick()
	if c.closing {
		if c.joined != nil && channelDone(c.joined) && !c.retiring.Busy() {
			c.collectFeedMetrics()
			c.group, c.pending, c.coverDemand, c.lastRequest = nil, nil, nil, nil
			c.closed = true
			close(c.done)
		}
		return
	}
	if !c.started {
		return
	}
	if c.ctx.Err() != nil {
		c.RequestClose(false)
		return
	}
	c.syncPreferences()
	c.syncScope()
	c.tickFeed()
	g := c.group
	if g == nil || g.retiring {
		return
	}
	g.browser.Tick()

	// Only the previous playback session can hold the next video open.
	if g.video != nil && g.video.retiring {
		if !channelDone(g.video.session.Done()) {
			return
		}
		g.drainVideoReads(g.video)
		g.video = nil
	}
	if g.coverRetiring && channelDone(g.covers.Done()) {
		g.covers = nil
		g.coverRetiring = false
	}
	if c.pending != nil && g.video == nil {
		c.startPendingVideo()
	}
	if !g.coverRetiring {
		c.tickCovers()
	}
	if g.video != nil {
		g.video.session.Tick()
		c.bindSegments(g.video)
		c.observeHistory(g.video)
		if err := g.video.session.AdvancePart(); err != nil {
			c.navigationError = catalog.FailureCode(err)
		}
	}
}

func (c *clientCore) ownerChannels() []<-chan struct{} {
	owners := []<-chan struct{}{c.account.Done(), c.history.Done(), c.config.service.Done()}
	if c.preferences.done != nil {
		owners = append(owners, c.preferences.done)
	}
	owners = append(owners, c.retiring.Owners()...)
	if g := c.group; g != nil {
		owners = append(owners, g.retiredReads...)
		if g.saving != nil {
			owners = append(owners, g.saving.done)
		}
		if g.engaging != nil {
			owners = append(owners, g.engaging.done)
		}
		if r := g.library.pending; r != nil {
			owners = append(owners, r.done)
		}
		if g.browser != nil {
			owners = append(owners, g.browser.Done())
		}
		if g.feed != nil {
			owners = append(owners, g.feed.Done())
		}
		if g.covers != nil {
			owners = append(owners, g.covers.Done())
		}
		if g.video != nil {
			owners = append(owners, g.video.session.Done())
			for _, done := range []chan struct{}{g.video.related.done, g.video.comments.done} {
				if done != nil {
					owners = append(owners, done)
				}
			}
			if g.video.loader != nil {
				owners = append(owners, g.video.loader.Done())
			}
		}
	}
	return owners
}

func (c *clientCore) PendingOwners() int {
	if !c.closing {
		return 0
	}
	count := 0
	for _, done := range c.ownerChannels() {
		if !channelDone(done) {
			count++
		}
	}
	if c.joined != nil && !channelDone(c.joined) {
		count++
	}
	return count
}

func (c *clientCore) Done() <-chan struct{} { return c.done }

func (c *clientCore) RequestClose(discardHistory bool) {
	if c.closed {
		return
	}
	if c.closing {
		if discardHistory {
			c.history.RequestClose(true)
		}
		return
	}
	c.closing = true
	c.lastRequest, c.openError = nil, catalog.None
	c.cancelPendingVideo()
	c.retireScope()
	if c.preferences.updates != nil {
		close(c.preferences.updates)
	}
	c.history.RequestClose(discardHistory)
	g := c.group
	drain := g != nil && g.cloud != nil
	if !drain {
		c.account.RequestClose(false)
		c.config.service.Close()
	}
	if c.cancel != nil {
		c.cancel()
	}
	owners := c.ownerChannels()
	joined := make(chan struct{})
	c.joined = joined
	go func() {
		if drain {
			// Both account close and service close revoke the scope needed by
			// the last write. Give it one shared deadline, off the UI thread.
			g.cloud.drain()
			g.catalog.Close()
			c.account.RequestClose(false)
			c.config.service.Close()
		}
		for _, done := range owners {
			<-done
		}
		if c.config.closeGateway != nil {
			c.config.closeGateway()
		}
		close(joined)
	}()
}

func (c *clientCore) KeepAccountAndClose() {
	s := c.account.Snapshot()
	if c.closing && s.Phase == account.DeleteFailed && !s.Busy {
		c.account.RequestClose(true)
	}
}
