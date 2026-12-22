package main

import (
	"context"
	"time"

	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/desktop"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

type navigationRequest struct {
	previous *navigationRequest
	card     catalog.Summary
	related  playerview.RelatedPosition
	entry    catalog.Entry
	options  app.Options
	id       desktop.NavigationID
}

type clientVideo struct {
	lateHistory       bool
	cloudWatchedAt    int64
	historyMedia      bool
	artwork           string
	related, comments watchRead
	session           *app.Session
	player            *playerview.View
	expectedAudio     bool
	navigation        desktop.NavigationID
	deadline          time.Time
	ctx               context.Context
	cancel            context.CancelFunc
	retiring          bool

	overlay                *danmakuview.View
	loader                 *danmaku.Loader
	loaderError            catalog.Code
	loaderAttempted        bool
	loaderSample           playback.Snapshot
	presentationGeneration uint64
	windowRevision         uint64
	firstComment           time.Duration
	hasComment             bool
}

func (c *clientCore) OpenEntry(entry catalog.Entry) error {
	if entry.Page != 0 {
		return c.Open(entry, app.Options{InitialPage: entry.Page, Autoplay: true})
	}
	return c.openWithProgress(entry, catalog.LibraryVideo{})
}

func (c *clientCore) openWithProgress(entry catalog.Entry, item catalog.LibraryVideo) error {
	if entry.Kind == catalog.BVEntry {
		item.ID = catalog.VideoID(entry.ID)
	}
	state := c.history.Status()
	target, local := c.history.ResumeTarget(item)
	options := app.Options{InitialPart: target.Part, StartAt: target.Position, AutoResume: local, Autoplay: true}
	if local && target.Completed && item.Part == "" {
		options.InitialPart = ""
	}
	if err := c.Open(entry, options); err != nil {
		return err
	}
	if state.Phase != history.Ready || entry.Kind == catalog.AVEntry {
		v := c.pending
		v.session.SetResumeLookup(func(id catalog.VideoID) (catalog.PartID, time.Duration) {
			item.ID = id
			state := c.history.Status()
			v.lateHistory = state.Phase != history.Ready
			v.cloudWatchedAt = item.WatchedAt
			target, local := c.history.ResumeTarget(item)
			if local && target.Completed && item.Part == "" {
				return "", 0
			}
			return target.Part, target.Position
		})
	}
	return nil
}

func (c *clientCore) Open(entry catalog.Entry, options app.Options) error {
	if c.closing {
		return catalog.Closed
	}
	g := c.group
	if !c.started || g == nil || g.retiring || g.scope.State().Closed {
		return catalog.Canceled
	}
	deadline := time.Now().Add(10 * time.Second)
	source, err := c.config.newSource(g.scope, g.catalog, entry)
	if err != nil {
		return catalog.FailureCode(err)
	}
	v := &clientVideo{deadline: deadline, overlay: danmakuview.New()}
	v.ctx, v.cancel = context.WithCancel(g.scope.Context())
	options.InputPolicy = c.config.policy
	options.Audio = c.audio
	if g.video != nil && !g.video.retiring {
		options.Audio = g.video.session.AudioSettings()
	}
	opener := observedOpener{delegate: c.config.opener, metrics: c.config.metrics, accepted: func(input playback.Input) {
		v.expectedAudio = c.config.fixtureAudio || input.AudioURL != ""
	}}
	controller := playback.NewWithPolicy(opener, nil, c.config.policy)
	controller.SetStartupCheck(c.firstPicture)
	if opener, ok := c.config.opener.(mpv.Opener); ok && opener.Retiring != nil {
		controller.SetRetirement(opener.Retiring.Retire)
	}
	wrapped := &queuedDetailSource{source: &countedSource{source: source, metrics: c.config.metrics}, deadline: deadline}
	v.session, err = app.NewWithOptions(wrapped, controller, options)
	if err != nil {
		v.cancel()
		v.overlay.Close()
		return catalog.FailureCode(err)
	}
	settings := c.settings
	if g.video != nil && !g.video.retiring {
		settings = g.video.overlay.Settings()
	}
	if err = v.overlay.Configure(settings); err != nil {
		v.cancel()
		v.overlay.Close()
		_ = v.session.Close()
		return catalog.Unavailable
	}
	v.player = &playerview.View{Player: v.session, Danmaku: v.overlay}
	c.cancelPendingVideo()
	c.navigation++
	v.navigation = desktop.NavigationID{ScopeRevision: g.scope.State().Revision, Sequence: c.navigation}
	c.pending = v
	c.lastRequest = &navigationRequest{entry: entry, options: options, id: v.navigation}
	c.navigationError, c.openError = catalog.None, catalog.None
	if c.onOpen != nil {
		c.onOpen(v.navigation)
	}
	if g.video != nil && !g.video.retiring {
		c.observeHistory(g.video)
		c.retireVideo(g.video)
	}
	c.clearCoverDemand()
	return nil
}

func (c *clientCore) cancelPendingVideo() {
	c.retireVideo(c.pending)
	c.pending = nil
}

func (c *clientCore) startPendingVideo() {
	v := c.pending
	c.pending = nil
	if !time.Now().Before(v.deadline) || v.ctx.Err() != nil {
		c.retireVideo(v)
		c.navigationError, c.openError = catalog.Timeout, catalog.Timeout
	} else if err := v.session.Start(v.ctx); err != nil {
		c.retireVideo(v)
		code := catalog.FailureCode(err)
		c.navigationError, c.openError = code, code
	} else {
		c.group.video = v
	}
}

func (c *clientCore) retryOpen(id desktop.NavigationID) error {
	if !c.accepts(id) || c.openError == catalog.None {
		return catalog.Invalid
	}
	request := *c.lastRequest
	return c.restoreRequest(&request)
}

func (c *clientCore) restoreRequest(request *navigationRequest) error {
	if err := c.Open(request.entry, request.options); err != nil {
		return err
	}
	c.lastRequest.previous = request.previous
	c.lastRequest.card, c.lastRequest.related = request.card, request.related
	return nil
}

func (c *clientCore) accepts(id desktop.NavigationID) bool {
	g := c.group
	return !c.closing && c.lastRequest != nil && c.lastRequest.id == id && g != nil && !g.retiring &&
		!g.scope.State().Closed && g.scope.State().Revision == id.ScopeRevision
}

func (c *clientCore) leave(id desktop.NavigationID) bool {
	if !c.accepts(id) {
		return false
	}
	c.lastRequest = nil
	c.openError, c.navigationError = catalog.None, catalog.None
	c.cancelPendingVideo()
	if v := c.group.video; v != nil && !v.retiring {
		c.observeHistory(v)
		c.retireVideo(v)
	}
	c.clearCoverDemand()
	return true
}

func (c *clientCore) retireVideo(v *clientVideo) {
	if v == nil || v.retiring {
		return
	}
	v.retiring = true
	c.settings = v.overlay.Settings()
	c.audio = v.session.AudioSettings()
	v.overlay.Close()
	if v.loader != nil {
		v.loader.Close()
	}
	if err := v.session.Close(); err != nil && c.closeError == nil {
		c.closeError = err
	}
	c.lastPlayback = v.session.State().Playback
	v.cancel()
}

func videoDone(v *clientVideo) bool {
	return v == nil || channelDone(v.session.Done()) && (v.loader == nil || channelDone(v.loader.Done())) && v.related.finished() && v.comments.finished()
}

// Include initial navigation queue wait without turning a request deadline into
// a video lifetime. Later explicit RetryDetail gets a fresh ordinary deadline.
type queuedDetailSource struct {
	source   app.Source
	deadline time.Time
	used     bool
}

func (s *queuedDetailSource) Detail(parent context.Context) (catalog.Video, error) {
	if s.used {
		return s.source.Detail(parent)
	}
	s.used = true
	ctx, cancel := context.WithDeadline(parent, s.deadline)
	defer cancel()
	return s.source.Detail(ctx)
}

func (s *queuedDetailSource) Resolve(ctx context.Context, request app.ResolveRequest) (app.Resolution, error) {
	return s.source.Resolve(ctx, request)
}
