package main

import (
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
)

type pictureWindow interface {
	ShowInactive()
	Destroy()
	IsVisible() bool
	Update(func())
	fit(float64)
}

// One token per window, not just per navigation: an old close or queued
// refresh must not affect a second panel for the same playback session.
type pictureVisit struct {
	video    *clientVideo
	window   pictureWindow
	view     *playerview.View
	closed   bool
	deadline time.Time
	aspect   float64
}

func (a *clientApplication) fullscreenChanged(full bool) {
	a.nativeFullscreen = full
	a.refresh()
}

func (a *clientApplication) beginPicture(v *clientVideo, now time.Time) {
	if a.picture != nil || a.mounted != v || !a.core.accepts(v.navigation) || !a.shell.PlayerVisible() ||
		a.suspension != nil || !playerview.CanFloat(v.session.State()) {
		return
	}
	a.picture = &pictureVisit{video: v, deadline: now.Add(3 * time.Second)}
	if v.player.Fullscreen() {
		a.nativeFullscreen = true
		v.player.SetFullscreen(false)
	}
	a.wake()
}

func (a *clientApplication) advancePicture(now time.Time) {
	p := a.picture
	if p == nil || p.closed {
		return
	}
	v := p.video
	if a.mounted != v || !a.core.accepts(v.navigation) {
		a.dropPicture()
		return
	}
	state := v.session.State()
	if p.window == nil {
		if !playerview.CanFloat(state) || a.suspension != nil {
			a.dropPicture()
			return
		}
		// AppKit can clear the style mask before the Space transition ends.
		if a.nativeFullscreen || v.player.Fullscreen() {
			if !now.Before(p.deadline) {
				a.dropPicture()
				a.core.navigationError = catalog.Timeout
			}
			return
		}
		restore := func() { a.finishPicture(p, true) }
		if !a.shell.FloatPlayer(v.navigation, restore) {
			a.dropPicture()
			return
		}
		p.view = v.player.FloatingView(restore, func() { a.finishPicture(p, false) })
		p.window = a.newPictureWindow(p)
		if p.window == nil {
			a.finishPicture(p, true)
			a.core.navigationError = catalog.Unavailable
			return
		}
		p.aspect = playerview.DisplayAspect(state)
		p.window.fit(p.aspect)
		p.window.ShowInactive()
		return
	}
	if ratio := playerview.DisplayAspect(state); ratio != p.aspect {
		p.aspect = ratio
		p.window.fit(ratio)
	}
	p.window.Update(func() {
		if a.picture == p && !p.closed && a.core.accepts(v.navigation) {
			p.view.Refresh()
		}
	})
}

func (a *clientApplication) dropPicture() {
	p := a.picture
	a.picture = nil
	if p != nil && p.window != nil && !p.closed {
		p.window.Destroy()
	}
}

func (a *clientApplication) finishPicture(p *pictureVisit, restore bool) {
	if a.picture != p || restore && p.closed || !a.core.accepts(p.video.navigation) {
		return
	}
	a.dropPicture()
	if restore {
		if a.shell.RestorePlayer(p.video.navigation, p.video.player) {
			a.reopen()
		}
	} else {
		a.leave(p.video.navigation)
	}
	a.refresh()
}

type picturePanel struct{ *mygo.Window }

func (a *clientApplication) openPictureWindow(p *pictureVisit) pictureWindow {
	// Leave the panel's input dispatch before destroying it or touching the
	// main window's tree. Native close and button events can both be queued.
	restore, closePicture := p.view.PictureInPicture, p.view.ClosePicture
	p.view.PictureInPicture = func() { a.window.Update(restore) }
	p.view.ClosePicture = func() { a.window.Update(closePicture) }
	w := createPicturePanel(mygo.WindowOptions{
		Title: "画中画", StateKey: "picture-in-picture", Width: 416, Height: 234,
		MinWidth: 288, MinHeight: 112, Hidden: true, Frameless: true, CornerRadius: 12,
		AlwaysOnTop: true, Panel: runtime.GOOS == "darwin", DisableFullScreen: true,
		DisableMinimize: true, DisableMaximize: true, BackgroundColor: "#000000",
		Content: gui.View(p.view.RenderFloating),
	})
	if w == nil || w.IsDestroyed() {
		return nil
	}
	w.OnClosed(func() {
		if a.picture == p {
			p.closed = true
			a.window.Update(closePicture)
		}
	})
	return picturePanel{w}
}

// MyGo reports native window allocation failures by panic. Only translate
// that failure; an invalid option or a panic in the view is a programming bug.
func createPicturePanel(options mygo.WindowOptions) *mygo.Window {
	defer func() {
		if cause := recover(); cause != nil {
			if message, ok := cause.(string); !ok || !strings.HasPrefix(message, "mygo: cannot create window: ") {
				panic(cause)
			}
		}
	}()
	return mygo.NewWindow(options)
}

func (w picturePanel) fit(aspect float64) {
	bounds := w.Bounds()
	work := mygo.Screen.DisplayMatching(bounds).WorkArea
	w.SetAspectRatio(aspect)
	if next := pictureBounds(bounds, work, aspect); next != bounds {
		w.SetBounds(next)
	}
}

// StateKey restores the previous video's rectangle. Preserve its width
// unless the new aspect would put controls beyond the available display.
func pictureBounds(bounds, work mygo.Rectangle, aspect float64) mygo.Rectangle {
	width := max(float64(bounds.Width), 288, 112*aspect)
	if work.Width > 0 && work.Height > 0 {
		width = min(width, float64(work.Width), float64(work.Height)*aspect)
	}
	bounds.Width = max(288, int(math.Round(width)))
	bounds.Height = max(112, int(math.Round(width/aspect)))
	if work.Width > 0 && work.Height > 0 {
		bounds.X = max(work.X, min(bounds.X, work.X+work.Width-bounds.Width))
		bounds.Y = max(work.Y, min(bounds.Y, work.Y+work.Height-bounds.Height))
	}
	return bounds
}
