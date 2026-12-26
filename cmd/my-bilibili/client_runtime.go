package main

import (
	"context"
	"os"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/cmd/my-bilibili/internal/liveverify"
	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/desktop/pages/browse"
	historyview "my-bilibili/internal/desktop/pages/history"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

type clientBackend struct {
	config  clientConfig
	verify  *liveverify.Run
	setup   func(*clientApplication)
	render  func(*clientApplication)
	tick    func(*clientApplication, time.Time)
	closed  func(*clientApplication)
	pending func() int
	cleanup func() error
}

type clientApplication struct {
	commands                       map[desktop.Command]*mygo.MenuItem
	core                           *clientCore
	backend                        clientBackend
	shell                          *desktop.Client
	window                         *mygo.Window
	pump                           *clientPump
	interval                       time.Duration
	mounted                        *clientVideo
	scope                          *clientScope
	suspension                     *clientSuspension
	finalJoin                      <-chan struct{}
	closeQueued, closed, minimized bool
	closeError                     error
	verifier                       *liveverify.Controller
	report                         liveverify.Report
	reported                       bool
}

func (a *clientApplication) windowOptions() mygo.WindowOptions {
	window := mygo.WindowOptions{Title: "My Bilibili", Width: 1120, Height: 760, MinWidth: 800, MinHeight: 600, Content: gui.View(a.render)}
	if runtime.GOOS == "darwin" {
		window.TitleBarStyle = mygo.TitleBarHiddenInset
		// MyGo positions the top-left corner of the 14 pt close button.
		window.TrafficLightPosition = &mygo.Point{X: 19, Y: (desktop.ToolbarHeight - 14) / 2}
		window.Vibrancy = mygo.VibrancySidebar
	}
	return window
}

func runClient(resources string, options clientOptions) error {
	backend, err := composeClient(resources, options)
	if err != nil {
		return err
	}
	if backend.verify != nil {
		defer backend.verify.Close()
	}
	core, err := newClientCore(backend.config)
	if err != nil {
		return err
	}
	a := &clientApplication{core: core, backend: backend}
	if options.singleInstance() {
		defer mygo.App.OnSecondInstance(func([]string, string) { a.reopen() })()
		defer mygo.App.OnActivate(func(bool) { a.reopen() })()
	}
	mygo.App.WhenReady(func() {
		a.interval, err = doubleClickInterval()
		if err != nil {
			a.closeError = err
			core.RequestClose(false)
			mygo.App.Quit()
			return
		}
		a.wireShell()
		a.shell.UseBrandAccent = useBrandAccent
		if backend.verify == nil {
			a.shell.VideoLink = func(id catalog.VideoID, open bool) error {
				entry, err := catalog.ParseEntry(string(id))
				if core.closing || err != nil || entry.Kind != catalog.BVEntry || entry.ID != string(id) {
					return catalog.Invalid
				}
				link := "https://www.bilibili.com/video/" + entry.ID
				if open {
					return mygo.Shell.OpenExternal(link)
				}
				return mygo.Clipboard.Write(transfer.TextData(link))
			}
			a.shell.OpenCreator = func(id int64) error {
				if id <= 0 || core.closing {
					return catalog.Invalid
				}
				return mygo.Shell.OpenExternal("https://space.bilibili.com/" + strconv.FormatInt(id, 10) + "/upload/video")
			}
		}
		var accountController accountview.PaneController = clientAccountController{core}
		if backend.verify != nil {
			accountController = backend.verify.AccountController(accountController)
		}
		a.shell.Account = accountview.NewPane(accountController, a.shell.DismissAccount)
		a.shell.History, err = historyview.New(core.history, historyview.Actions{
			Continue: core.Continue, Replay: core.Replay, RequestClose: a.requestClose,
		})
		if err != nil {
			a.closeError = err
			core.RequestClose(false)
			mygo.App.Quit()
			return
		}
		a.window = mygo.NewWindow(a.windowOptions())
		a.window.OnResize(a.wake)
		a.window.OnFocus(a.wake)
		if runtime.GOOS == "darwin" && backend.verify == nil {
			a.installMenu()
		}
		a.window.OnEnterFullScreen(a.refresh)
		a.window.OnLeaveFullScreen(a.refresh)
		a.window.OnClose(func(e *mygo.CloseEvent) {
			if !a.closeQueued {
				e.PreventDefault()
				a.requestClose(false)
			}
		})
		a.window.OnClosed(func() {
			a.closed = true
			if a.verifier != nil {
				a.report = a.verifier.Report(a.verificationSnapshot())
				a.reported = true
			}
			if backend.closed != nil {
				backend.closed(a)
			}
			mygo.App.Quit()
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if !a.closeQueued {
				e.PreventDefault()
				a.requestClose(false)
			}
		})
		if backend.verify != nil {
			a.verifier, err = liveverify.NewController(backend.verify, a.verificationActions())
			if err != nil {
				a.closeError = err
				a.requestClose(false)
			}
		}
		if backend.setup != nil {
			backend.setup(a)
		}
		a.pump = startClientPump(a.window.Update, a.tick, 40*time.Millisecond)
		if !core.closing {
			if err := core.Start(context.Background()); err != nil {
				a.closeError = err
				a.requestClose(false)
			}
		}
		a.syncViews()
		showStartupWindow(a.window)
	})
	runErr := mygo.App.Run()
	// Normal close reaches here only after the actual domain and dispatcher joins.
	// If native setup/loop failed, keep driving accepted cleanup without drawing.
	if !core.closed {
		if a.pump != nil {
			a.pump.Stop()
			<-a.pump.Done()
		}
		core.RequestClose(false)
		for !core.closed || backend.pending != nil && backend.pending() != 0 {
			if backend.tick != nil {
				backend.tick(a, time.Now())
			}
			core.Tick()
			if s := core.history.Status(); s.Phase == history.Failed {
				return history.Storage
			}
			if s := core.account.Snapshot(); !s.Busy && (s.Unsaved || s.Phase == account.DeleteFailed) {
				return account.Storage
			}
			if !core.closed || backend.pending != nil && backend.pending() != 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}
	if a.finalJoin != nil {
		<-a.finalJoin
	}
	if backend.cleanup != nil {
		if err := backend.cleanup(); err != nil && a.closeError == nil {
			a.closeError = err
		}
	}
	if backend.verify != nil {
		if !a.reported {
			return catalog.Unavailable
		}
		if err := backend.verify.Finish(a.report, os.Stdout); err != nil {
			return err
		}
	}
	if runErr != nil || mpv.Owned() != (mpv.Resources{}) {
		return playback.Media
	}
	if core.closeError != nil {
		return core.closeError
	}
	return a.closeError
}

// Dock reopens and launches from another bundle both target this window.
// Keep shutdown decisions reachable until the actual close is queued.
func (a *clientApplication) reopen() {
	if a.window == nil || a.closed || a.closeQueued {
		return
	}
	if mygo.App.IsHidden() {
		mygo.App.Show()
	}
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	showStartupWindow(a.window)
}

func (a *clientApplication) requestClose(discard bool) {
	if a.closed {
		return
	}
	a.core.RequestClose(discard)
	a.wake()
	a.syncViews()
	a.refresh()
}

func (a *clientApplication) wake() { a.pump.Wake() }

func (a *clientApplication) idle() bool {
	c, g := a.core, a.core.group
	if a.verifier != nil || c.closing || g == nil || g.retiring || g.video != nil || c.pending != nil || c.retiring.Busy() {
		return false
	}
	if c.account.Snapshot().Busy || c.history.Status().Busy || g.saving != nil || g.engaging != nil || g.library.pending != nil {
		return false
	}
	return !g.browser.Busy() && (g.feed == nil || !g.feed.Busy()) && g.covers != nil && !g.covers.Busy()
}

func (a *clientApplication) tick() {
	if a.closed {
		return
	}
	now := time.Now()
	if a.backend.tick != nil {
		a.backend.tick(a, now)
	}
	a.coverDemand()
	a.core.Tick()
	a.syncViews()
	a.advanceSuspension(now)
	if a.verifier != nil {
		a.verifier.Tick(now)
	}
	if a.core.closing && !a.core.closed {
		accountState, historyState := a.core.account.Snapshot(), a.core.history.Status()
		if !accountState.Busy && (accountState.Unsaved || accountState.Phase == account.DeleteFailed) {
			a.shell.ShowAccount()
			a.window.Show()
		} else if historyState.Phase == history.Failed {
			a.shell.ShowHistory()
			a.window.Show()
		}
	}
	a.shell.Refresh()
	a.syncMenu()
	if a.pump != nil {
		a.pump.idle = a.idle()
	}
	if a.core.closed && a.finalJoin == nil && (a.backend.pending == nil || a.backend.pending() == 0) {
		a.shell.History.Close()
		_ = a.shell.Account.Hide()
		a.pump.Stop()
		done := make(chan struct{})
		a.finalJoin = done
		go func() {
			defer close(done)
			<-a.pump.Done()
			a.window.Update(a.finishClose)
		}()
	}
}

func (a *clientApplication) finishClose() {
	if a.closeQueued {
		return
	}
	if !channelDone(a.finalJoin) {
		a.window.Update(a.finishClose)
		return
	}
	a.closeQueued = true
	a.window.Close()
}

func (a *clientApplication) syncViews() {
	g := a.core.group
	if a.core.closing || g == nil || g.retiring || g.scope.State().Closed {
		a.shell.SetLibrary(browse.State{})
		if a.scope != nil || a.core.closing {
			if a.core.config.newFeed != nil {
				a.publishFeed()
			} else {
				a.shell.SetRecommendations(nil, nil, nil)
			}
			a.shell.SetScope(0)
		}
		a.shell.Catalog, a.scope, a.suspension = nil, nil, nil
		a.mounted = nil
		return
	}
	if a.scope != g {
		a.scope, a.suspension = g, nil
		a.shell.Catalog = g.view
		if g.feed == nil {
			a.shell.SetRecommendations(a.core.config.feed, scopeCoverView{g}, a.core.OpenEntry)
		}
		a.shell.SetScope(g.scope.State().Revision)
	}
	if g.feed != nil {
		a.syncFeed()
	}
	if a.backend.verify == nil {
		name, face := g.scope.DisplayProfile()
		if name != g.profile.Name || face != g.profileFace {
			g.profileFace = face
			g.profile = desktop.AccountProfile{Name: name, AvatarID: g.catalog.SetAccountAvatar(face), Covers: scopeCoverView{g}}
		}
	}
	if !g.historyRestored && a.shell.History != nil && a.backend.verify == nil && a.core.history.Status().Phase == history.Ready {
		g.historyRestored = true
		for _, record := range slices.Backward(a.core.history.State().Records) {
			if record.Creator != "" || record.Artwork != "" {
				a.shell.History.RememberVideo(catalog.Video{ID: record.Ref.Video, Creator: record.Creator, CoverID: g.catalog.RestoreArtwork(record.Artwork)}, scopeCoverView{g})
			}
		}
	}
	a.syncSaved(g)
	a.finishEngagement(g)
	a.syncLibrary(g)
	if request := a.core.lastRequest; request != nil && a.core.openError != catalog.None {
		a.shell.OpenFailed(request.id, a.core.openError, true)
		a.mounted = nil
		return
	}
	v := g.video
	if v == nil || v.retiring || !a.core.accepts(v.navigation) {
		a.mounted = nil
		return
	}
	state := v.session.State()
	if state.DetailPhase == app.DetailFailed {
		a.core.openError = state.DetailError
		a.shell.OpenFailed(v.navigation, state.DetailError, true)
		a.mounted = nil
		return
	}
	if a.shell.History != nil && !v.historyMedia && state.PlaybackPart != "" {
		a.shell.History.RememberVideo(state.Video, scopeCoverView{g})
		v.historyMedia = true
	}
	if a.mounted != v {
		a.mounted = v
		v.player.Player = navigationPlayer{Player: v.session, before: func() {
			if a.suspension != nil && a.suspension.id == v.navigation {
				a.suspension = nil
			}
		}}
		v.player.RealContent, v.player.DoubleClickInterval = true, a.interval
		v.player.Surface = func(c *gui.Context, w, h float32) { mpv.DrawTargetSized(c, v.session.Engine(), w, h) }
		if _, native := a.core.config.opener.(mpv.Opener); native {
			v.player.PicturePresented = func() bool { return mpv.PicturePresented(v.session.Engine()) }
		}
		v.player.Cover = func(c *gui.Context, id string) {
			scopeCoverView{g}.Render(c, id, 80, 45)
		}
		v.player.Fullscreen = func() bool { return a.window != nil && a.window.IsFullScreen() }
		v.player.SetFullscreen = func(enabled bool) {
			a.suspension = nil
			if a.window != nil {
				a.window.SetFullScreen(enabled)
			}
		}
		v.player.RetryDanmaku = a.core.RetryDanmaku
		v.player.OpenCreator = a.shell.OpenCreator
		v.player.Panel = a.watchPanel(g, v)
	}
	v.player.DanmakuError = v.loaderError
	v.player.DanmakuPrefetchError = catalog.None
	if v.loader != nil {
		v.player.DanmakuPrefetchError = v.loader.State().PrefetchError
	}
	if a.shell.Mount(v.navigation, v.player) {
		a.syncWatch(g, v, state)
	}
}

func (a *clientApplication) render() {
	if _, native := a.core.config.opener.(mpv.Opener); native {
		hidden := gui.Current().WindowHidden()
		a.core.firstPicture = func(engine playback.Engine) bool {
			return mpv.PreparePicture(engine, !hidden.Peek())
		}
	}
	a.shell.Render(a.status)
	a.coverDemand()
	if a.backend.render != nil {
		a.backend.render(a)
	}
}

func (a *clientApplication) status() desktop.ClientStatus {
	accountState, historyState := a.core.account.Snapshot(), a.core.history.Status()
	var profile desktop.AccountProfile
	if g := a.core.group; g != nil && !g.retiring && accountState.Phase == account.SignedIn && g.scope.State().Authenticated {
		profile = g.profile
	}
	return desktop.ClientStatus{Profile: profile, AccountPhase: accountState.Phase, AccountError: accountState.Error, AccountBusy: accountState.Busy, Stored: accountState.Stored,
		HistoryPhase: historyState.Phase, HistoryError: historyState.Error, HistoryDirty: historyState.Dirty, HistoryBusy: historyState.Busy,
		Switching: a.core.pending != nil, Closing: a.core.closing,
		Error: a.core.shellError()}
}

func (a *clientApplication) refresh() {
	a.wake()
	a.shell.Refresh()
	a.coverDemand()
}

func (a *clientApplication) pendingOwners() int {
	if !a.core.closing {
		return 0
	}
	n := a.core.PendingOwners()
	if a.backend.pending != nil {
		n += a.backend.pending()
	}
	if a.pump != nil && !channelDone(a.pump.Done()) {
		n++
	}
	if a.finalJoin != nil && !channelDone(a.finalJoin) {
		n++
	}
	return n
}
