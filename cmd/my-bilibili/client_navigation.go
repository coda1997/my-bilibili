package main

import (
	"time"

	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/playback"
)

const suspendTimeout = 2 * time.Second

type clientSuspension struct {
	id         desktop.NavigationID
	pane       desktop.TemporaryPane
	engine     playback.Engine
	generation uint64
	deadline   time.Time
}

type navigationPlayer struct {
	app.Player
	before func()
}

func (p navigationPlayer) SelectPart(part catalog.PartID) error {
	p.before()
	return p.Player.SelectPart(part)
}

func (p navigationPlayer) SelectQuality(quality app.QualityID) error {
	p.before()
	return p.Player.SelectQuality(quality)
}

func (p navigationPlayer) SelectLine(line app.LineID) error {
	p.before()
	return p.Player.SelectLine(line)
}

func (p navigationPlayer) RefreshLive() error {
	p.before()
	return p.Player.RefreshLive()
}

func (p navigationPlayer) NextPart() error {
	p.before()
	return p.Player.NextPart()
}

func (p navigationPlayer) RetrySelection() error {
	p.before()
	return p.Player.RetrySelection()
}

func (p navigationPlayer) RetryPlayback() error {
	p.before()
	return p.Player.RetryPlayback()
}

func (p navigationPlayer) Toggle() error {
	p.before()
	return p.Player.Toggle()
}

func (p navigationPlayer) Seek(at time.Duration) error {
	p.before()
	return p.Player.Seek(at)
}

func (p navigationPlayer) SetVolume(volume float64) error {
	p.before()
	return p.Player.SetVolume(volume)
}

func (p navigationPlayer) SetRate(rate float64) error {
	p.before()
	return p.Player.SetRate(rate)
}

func (p navigationPlayer) ToggleMute() error {
	p.before()
	return p.Player.ToggleMute()
}

func (a *clientApplication) wireShell() {
	if a.shell == nil {
		a.shell = &desktop.Client{}
	}
	a.shell.Wake = a.wake
	a.shell.KeepAccountAndClose = a.core.KeepAccountAndClose
	a.shell.Leave = a.leave
	a.shell.PreviousVideo = func(id desktop.NavigationID) bool {
		c := a.core
		if !c.accepts(id) || c.lastRequest.previous == nil {
			return false
		}
		if err := c.restoreRequest(c.lastRequest.previous); err != nil {
			c.navigationError = catalog.FailureCode(err)
		} else {
			a.shell.RestoreOpening(c.lastRequest.id, c.lastRequest.card, scopeCoverView{c.group})
		}
		return true
	}
	a.shell.RetryOpen = a.core.retryOpen
	if a.backend.verify == nil {
		a.shell.OpenCreator = a.openCreator
		a.shell.CreatorAction = a.creatorAction
		a.shell.SaveAction = a.saveAction
		a.shell.LibraryAction = a.libraryAction
		a.shell.LibraryRouteChanged = func() {
			a.syncLibrary(a.core.group)
		}
		a.shell.LiveAction = a.liveAction
		a.shell.LiveRouteChanged = func() {
			a.syncLive(a.core.group)
		}
	}
	a.shell.Suspend = func(id desktop.NavigationID, pane desktop.TemporaryPane) {
		a.suspend(id, pane, time.Now())
	}
	a.shell.RecommendationRouteChanged = func(visible bool) {
		a.core.recommendationRoute(visible)
		if visible && a.core.config.newFeed != nil {
			a.publishFeed()
		}
	}
	a.core.onOpen = func(id desktop.NavigationID) {
		a.dropPicture()
		a.suspension = nil
		a.shell.SetScope(id.ScopeRevision)
		if a.shell.AcceptOpenEntry(id, a.core.lastRequest.entry) && a.pump != nil {
			// Give detail, media resolution and initial playback a frame each
			// to publish ready results before resuming the normal poll rate.
			a.pump.openingTicks = 3
		}
	}
}

func (c *clientCore) shellError() catalog.Code {
	if c.openError != catalog.None && c.openError == c.navigationError {
		return catalog.None
	}
	return c.navigationError
}

func (a *clientApplication) leave(id desktop.NavigationID) {
	if p := a.picture; p != nil && p.video.navigation == id {
		a.dropPicture()
	}
	if a.core.leave(id) {
		a.suspension = nil
		a.mounted = nil
		a.shell.Back(id)
	}
}

func (a *clientApplication) search(query string) error {
	if a.core.closing || a.core.group == nil || a.core.group.retiring {
		return catalog.Closed
	}
	if err := a.core.group.browser.Search(query); err != nil {
		return err
	}
	a.shell.ShowCatalog()
	return nil
}

func suspendEligible(s app.State) bool {
	if s.DetailPhase != app.DetailReady || s.PlaybackPart == "" || s.SelectedPart != s.PlaybackPart ||
		s.ResolvingPart != "" || s.Resuming || s.ResumeError != catalog.None || s.Closing {
		return false
	}
	switch s.Playback.State {
	case playback.Ready, playback.Paused, playback.Playing:
		return true
	default:
		return false
	}
}

func (a *clientApplication) suspend(id desktop.NavigationID, pane desktop.TemporaryPane, now time.Time) {
	if !a.core.accepts(id) || pane != desktop.HistoryPane && pane != desktop.AccountPane && pane != desktop.SaveAccountPane && pane != desktop.CreatorPane {
		return
	}
	v := a.core.group.video
	if v == nil || v.retiring || v.navigation != id || !suspendEligible(v.session.State()) || v.session.Engine() == nil {
		if pane == desktop.SaveAccountPane || pane == desktop.CreatorPane {
			a.shell.SuspendFailed(id)
			return
		}
		a.leave(id)
		if pane == desktop.HistoryPane {
			a.shell.ShowHistory()
		} else {
			a.shell.ShowAccount()
		}
		return
	}
	if a.suspension != nil && a.suspension.id == id {
		a.suspension.pane = pane
		return
	}
	s := v.session.State()
	if s.DesiredPlaying || s.Playback.State == playback.Playing {
		if err := v.session.Pause(); err != nil {
			a.shell.SuspendFailed(id)
			return
		}
	}
	a.suspension = &clientSuspension{id: id, pane: pane, engine: v.session.Engine(), generation: s.Playback.Generation, deadline: now.Add(suspendTimeout)}
	a.advanceSuspension(now)
}

func (a *clientApplication) advanceSuspension(now time.Time) {
	attempt := a.suspension
	if attempt == nil {
		return
	}
	if !a.core.accepts(attempt.id) {
		a.suspension = nil
		return
	}
	v := a.core.group.video
	if v == nil || v.retiring || v.navigation != attempt.id || v.session.Engine() != attempt.engine {
		a.suspension = nil
		a.shell.SuspendFailed(attempt.id)
		return
	}
	s := v.session.State()
	if !suspendEligible(s) || s.DesiredPlaying || s.Playback.Generation != attempt.generation || !now.Before(attempt.deadline) {
		a.suspension = nil
		a.shell.SuspendFailed(attempt.id)
		return
	}
	// Native pause confirmation can precede the controller's next position poll.
	if attempt.pane == desktop.HistoryPane && (s.Playback.State == playback.Playing || s.Seeking) {
		return
	}
	settled := a.core.config.pauseSettled
	if settled == nil {
		settled = mpv.PauseSettled
	}
	if settled(attempt.engine) && a.suspension == attempt && a.core.accepts(attempt.id) {
		a.suspension = nil
		if attempt.pane == desktop.HistoryPane {
			a.core.observeHistory(v)
		}
		a.shell.CommitSuspend(attempt.id, attempt.pane)
	}
}
