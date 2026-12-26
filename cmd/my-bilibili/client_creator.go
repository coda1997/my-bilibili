package main

import (
	"context"
	"slices"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
)

type clientCreator struct {
	active          *desktop.CreatorVisit
	profile, videos *creatorRequest
}

type creatorRequest struct {
	visit   *desktop.CreatorVisit
	cancel  context.CancelFunc
	done    chan struct{}
	writing bool
	profile catalog.CreatorProfile
	page    catalog.Page
	code    catalog.Code
}

func (c *clientCreator) busy() bool { return c.profile != nil || c.videos != nil }

func (g *clientScope) retireCreatorRequest(r *creatorRequest) {
	r.cancel()
	g.retiredReads = append(g.retiredReads, r.done)
}

func (g *clientScope) cancelCreator() {
	if r := g.creator.profile; r != nil {
		g.retireCreatorRequest(r)
	}
	if r := g.creator.videos; r != nil {
		g.retireCreatorRequest(r)
	}
	g.creator = clientCreator{}
}

func (a *clientApplication) creatorEligible(g *clientScope) bool {
	if g == nil || g.retiring || a.core.closing || a.backend.verify != nil || g.scope.ExpireIfNeeded() {
		return false
	}
	state, bound := a.core.account.Snapshot(), g.scope.State()
	// A failed guest QR attempt leaves the same public browsing scope.
	if !state.Stored && (state.Phase == account.Expired || state.Phase == account.Failed && state.Error != account.Storage) {
		state.Phase = account.SignedOut
	}
	return feedAccountMatches(state, bound)
}

func (a *clientApplication) openCreator(mid int64) error {
	if mid <= 0 {
		return catalog.Invalid
	}
	g := a.core.group
	if !a.creatorEligible(g) {
		return catalog.Canceled
	}
	var reopen func() error
	if a.shell.PlayerVisible() {
		v := g.video
		if v == nil || v.retiring || !a.core.accepts(v.navigation) {
			return catalog.Canceled
		}
		previous := a.core.currentVisit(v)
		reopen = func() error {
			if a.core.group != g || !a.creatorEligible(g) {
				return catalog.Canceled
			}
			return a.core.restoreRequest(&previous)
		}
		if !suspendEligible(v.session.State()) || v.session.Engine() == nil {
			a.leave(v.navigation)
		}
	}
	a.shell.ShowCreator(mid, reopen)
	a.syncCreator(g)
	return nil
}

func (a *clientApplication) creatorAction(visit *desktop.CreatorVisit, action desktop.CreatorAction) error {
	g := a.core.group
	if visit == nil || visit != a.shell.ActiveCreator() || !a.creatorEligible(g) || visit != g.creator.active {
		return catalog.Canceled
	}
	s := visit.State()
	switch action {
	case desktop.ToggleFollow, desktop.CheckCreator:
		if g.creator.profile != nil {
			return catalog.Canceled
		}
		write := action == desktop.ToggleFollow
		if write {
			if !g.scope.State().Authenticated {
				return catalog.LoginRequired
			}
			if s.ProfileError != catalog.None || s.Profile.MID != visit.MID || s.Profile.Self {
				return catalog.Invalid
			}
		}
		a.loadCreator(g, visit, write)
	case desktop.LoadSubmissions:
		if g.creator.videos != nil || s.Page != nil && s.Page.Number >= min(s.Page.TotalPages, catalog.CreatorMaxPages) {
			return catalog.Canceled
		}
		a.loadSubmissions(g, visit)
	default:
		return catalog.Invalid
	}
	return nil
}

func (a *clientApplication) loadCreator(g *clientScope, visit *desktop.CreatorVisit, write bool) {
	s := visit.State()
	ctx, cancel := context.WithCancel(g.scope.Context())
	r := &creatorRequest{visit: visit, cancel: cancel, done: make(chan struct{}), writing: write}
	g.creator.profile = r
	s.ProfileError, s.Changing, s.SignedIn, s.Covers = catalog.None, s.Profile.MID != 0, g.scope.State().Authenticated, scopeCoverView{g}
	a.shell.SetCreator(visit, s)
	mid, follow := visit.MID, !s.Profile.Followed
	go func() {
		defer close(r.done)
		if write {
			if err := g.scope.SetFollowed(ctx, mid, follow); err != nil {
				r.code = catalog.FailureCode(err)
				return
			}
		}
		profile, err := g.catalog.Creator(ctx, mid)
		if err != nil {
			r.code = catalog.FailureCode(err)
		} else if write && profile.Followed != follow {
			r.code = catalog.ServiceUnavailable
		} else {
			r.profile = profile
		}
	}()
}

func (a *clientApplication) loadSubmissions(g *clientScope, visit *desktop.CreatorVisit) {
	s := visit.State()
	page := 1
	if s.Page != nil {
		page = s.Page.Number + 1
	}
	ctx, cancel := context.WithCancel(g.scope.Context())
	r := &creatorRequest{visit: visit, cancel: cancel, done: make(chan struct{})}
	g.creator.videos = r
	s.Loading, s.VideoError = true, catalog.None
	a.shell.SetCreator(visit, s)
	mid := visit.MID
	go func() {
		defer close(r.done)
		result, err := g.catalog.CreatorVideos(ctx, mid, page)
		if err != nil {
			r.code = catalog.FailureCode(err)
			return
		}
		r.page = result
	}()
}

func (a *clientApplication) syncCreator(g *clientScope) {
	c := &g.creator
	visit := a.shell.ActiveCreator()
	if visit == nil && !c.busy() {
		c.active = nil
		return
	}
	if !a.creatorEligible(g) {
		visit = nil
	}
	changed := visit != c.active
	if changed {
		c.active = visit
		if r := c.videos; r != nil {
			g.retireCreatorRequest(r)
			c.videos = nil
			s := r.visit.State()
			s.Loading = false
			a.shell.SetCreator(r.visit, s)
		}
		// A submitted change belongs to the account, even after Back.
		if r := c.profile; r != nil && !r.writing {
			g.retireCreatorRequest(r)
			c.profile = nil
		} else if r != nil && visit != nil && r.visit != visit {
			// The visible bookmark may predate the in-flight change. Queue
			// its own read before exposing another follow action.
			s := visit.State()
			s.Changing, s.ProfileError = true, catalog.None
			a.shell.SetCreator(visit, s)
		}
	}
	if r := c.profile; r != nil && channelDone(r.done) {
		r.cancel()
		c.profile = nil
		if r.writing {
			g.library.invalidateSaved(catalog.Following, 0)
		}
		s := r.visit.State()
		s.Changing, s.ProfileError = false, r.code
		if r.code == catalog.None {
			s.Profile = r.profile
		}
		a.shell.SetCreator(r.visit, s)
	}
	if visit == nil {
		return
	}
	if r := c.videos; r != nil && channelDone(r.done) {
		r.cancel()
		c.videos = nil
		s := visit.State()
		s.Loading, s.VideoError = false, r.code
		if r.code == catalog.None {
			s.Page = appendSubmissions(s.Page, r.page)
		}
		a.shell.SetCreator(visit, s)
	}
	s := visit.State()
	if c.profile == nil && s.ProfileError == catalog.None && (changed || s.Profile.MID == 0 || s.Changing) {
		a.loadCreator(g, visit, false)
	}
	if c.videos == nil && s.Page == nil && s.VideoError == catalog.None {
		a.loadSubmissions(g, visit)
	}
}

func appendSubmissions(previous *catalog.Page, next catalog.Page) *catalog.Page {
	var videos []catalog.Summary
	if previous != nil {
		videos = slices.Clone(previous.Videos)
	}
	seen := make(map[catalog.VideoID]bool, len(videos)+len(next.Videos))
	for _, item := range videos {
		seen[item.ID] = true
	}
	for _, item := range next.Videos {
		if !seen[item.ID] {
			seen[item.ID] = true
			videos = append(videos, item)
		}
	}
	next.Videos = videos
	return &next
}
