package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

type testPictureWindow struct {
	shown, destroyed int
	aspect           float64
	update           func()
}

func (w *testPictureWindow) ShowInactive()      { w.shown++ }
func (w *testPictureWindow) Destroy()           { w.destroyed++ }
func (w *testPictureWindow) IsVisible() bool    { return w.shown > 0 && w.destroyed == 0 }
func (w *testPictureWindow) Update(fn func())   { w.update = fn }
func (w *testPictureWindow) fit(aspect float64) { w.aspect = aspect }

func pictureHarness(t *testing.T) (*coreHarness, *clientApplication, *gui.Tester) {
	t.Helper()
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	a.newPictureWindow = func(*pictureVisit) pictureWindow { return &testPictureWindow{} }
	ui := gui.NewTester(a.testView, 1120, 760)
	t.Cleanup(ui.Close)
	if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000001"}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool {
		a.syncViews()
		ui.Frame()
		return a.shell.PlayerVisible() && a.mounted.session.State().Playback.State == playback.Playing
	})
	ui.Frame()
	return h, a, ui
}

func TestPictureReturnAndReplacementKeepOneEngine(t *testing.T) {
	h, a, ui := pictureHarness(t)
	v, engine := a.mounted, h.opener.engines[0]
	if err := ui.Click("画中画"); err != nil {
		t.Fatal(err)
	}
	a.advancePicture(time.Now())
	ui.Frame()
	if a.picture == nil || a.picture.window == nil || a.shell.PlayerVisible() {
		t.Fatal("the player did not release the main mount")
	}
	first := a.picture
	w := first.window.(*testPictureWindow)
	if w.shown != 1 || w.aspect != 16.0/9 || first.view.Danmaku != v.overlay {
		t.Fatal("missing or incorrectly fitted panel/overlay")
	}
	a.shell.ShowHistory()
	a.syncViews()
	ui.Frame()
	a.shell.ShowCatalog()
	a.syncViews()
	ui.Frame()
	a.advancePicture(time.Now())
	if a.mounted != v || a.picture != first || a.shell.PlayerVisible() || !ui.HasText("视频搜索") || w.update == nil {
		t.Fatal("browsing detached the wrong visit or remounted the player")
	}
	first.view.PictureInPicture()
	ui.Frame()
	if a.picture != nil || w.destroyed != 1 || !a.shell.PlayerVisible() || a.mounted != v ||
		engine.closed || engine.state.State != playback.Playing || len(h.opener.engines) != 1 ||
		h.sources["BV0000000001"].resolveCalls.Load() != 1 {
		t.Fatal("returning to the main window restarted or interrupted playback")
	}
	ui.Key(0, gui.KeyP)
	a.advancePicture(time.Now())
	ui.Frame()
	second := a.picture
	if second == nil || second == first {
		t.Fatal("P did not reopen the panel")
	}
	w.update()
	first.view.ClosePicture()
	if a.picture != second || engine.closed {
		t.Fatal("late close retired the new panel for the same video")
	}
	if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000002"}); err != nil {
		t.Fatal(err)
	}
	if !engine.closed || second.window.(*testPictureWindow).destroyed != 1 || a.picture != nil {
		t.Fatal("new navigation did not retire the panel and engine")
	}
	second.view.PictureInPicture()
	second.view.ClosePicture()
	waitCore(t, h.core, func() bool {
		a.syncViews()
		ui.Frame()
		return a.shell.PlayerVisible() && a.mounted != v && a.mounted.session.State().Playback.State == playback.Playing
	})
	if len(h.opener.engines) != 2 || h.opener.engines[1].closed {
		t.Fatal("stale panel callbacks affected the replacement video")
	}
}

func TestPictureFullscreenAndShutdown(t *testing.T) {
	for _, action := range []string{"close-panel", "close-client", "timeout", "create-failed", "scope-change", "native-close"} {
		t.Run(action, func(t *testing.T) {
			h, a, ui := pictureHarness(t)
			v := a.mounted
			full := true
			v.player.Fullscreen = func() bool { return full }
			v.player.SetFullscreen = func(enabled bool) { full = enabled }
			a.fullscreenChanged(true)
			if action == "native-close" {
				// The user pressed F first: AppKit cleared the mask but has
				// not completed the transition back to the desktop.
				full = false
			}
			ui.Frame()
			now := time.Now()
			ui.Key(0, gui.KeyP)
			a.advancePicture(now)
			if full || a.picture == nil || a.picture.window != nil {
				t.Fatal("panel must wait for the native exit event, not just the style change")
			}
			ui.Frame()
			if action == "timeout" {
				a.advancePicture(now.Add(time.Minute))
				if a.picture != nil || !a.shell.PlayerVisible() || a.core.navigationError != catalog.Timeout {
					t.Fatal("failed fullscreen exit lost the player")
				}
				return
			}
			if action == "create-failed" {
				a.newPictureWindow = func(*pictureVisit) pictureWindow { return nil }
			}
			a.fullscreenChanged(false)
			a.advancePicture(now)
			ui.Frame()
			if action == "create-failed" {
				if a.picture != nil || !a.shell.PlayerVisible() || a.core.navigationError != catalog.Unavailable {
					t.Fatal("failed creation did not restore the player")
				}
				return
			}
			p := a.picture
			if p == nil || p.window == nil {
				t.Fatal("missing window after fullscreen exit")
			}
			switch action {
			case "native-close":
				p.window.Destroy()
				p.closed = true
				p.view.PictureInPicture()
				if a.shell.PlayerVisible() || a.picture != p {
					t.Fatal("queued restore outran the native close")
				}
			case "close-panel":
				a.shell.ShowHistory()
				p.view.ClosePicture()
				ui.Frame()
				if a.core.lastRequest != nil || a.shell.PlayerVisible() || a.shell.LibrarySection() != catalog.CloudHistory {
					t.Fatal("panel close did not leave the browser on history")
				}
			case "scope-change":
				a.core.retireScope()
				a.syncViews()
			case "close-client":
				a.requestClose()
			}
			p.view.ClosePicture()
			if a.picture != nil || p.window.(*testPictureWindow).destroyed != 1 || !h.opener.engines[0].closed || !v.overlay.State().Closed {
				t.Fatal("panel or playback survived retirement")
			}
		})
	}
}

func TestPictureBoundsRestoreAndRefit(t *testing.T) {
	work := mygo.Rectangle{X: -1440, Y: 30, Width: 1440, Height: 800}
	saved := mygo.Rectangle{X: -500, Y: 540, Width: 448, Height: 252}
	if got := pictureBounds(saved, work, 16.0/9); got != saved {
		t.Fatalf("lost matching saved bounds: %+v", got)
	}
	if got := pictureBounds(saved, work, 9.0/16); got != (mygo.Rectangle{X: -500, Y: 34, Width: 448, Height: 796}) {
		t.Fatalf("portrait video escaped work area: %+v", got)
	}
}
