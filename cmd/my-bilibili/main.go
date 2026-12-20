package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/design/basic"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/fixture"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

type application struct {
	session           *app.Session
	cancel            context.CancelFunc
	window            *mygo.Window
	view              *playerview.View
	danmaku           *danmakuview.View
	danmakuGeneration uint64
	closeError        error
	source            app.Source
	fullscreen        fullscreenTelemetry
	closing           sourceCloseObserver
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	mode, scenario, err := clientBuildMode()
	if err != nil {
		return err
	}
	options, err := parseClientOptions(os.Args[1:], mode, scenario)
	if err != nil {
		return err
	}
	if options.singleInstance() && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	if err := previewbundle.VerifyRuntime(); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return playback.Media
	}
	resources, err := previewbundle.Resources(executable)
	if err != nil {
		return err
	}
	if !options.fixture {
		return runClient(resources, options)
	}
	return runFixture(resources)
}

func showStartupWindow(window *mygo.Window) {
	// MyGo handles MYGO_DEV_BACKGROUND before main. Explicit focus would
	// override its inactive Show in automated builds.
	window.Show()
	if !automationBuild {
		mygo.App.Focus()
		window.Focus()
	}
}

func runFixture(resources string) error {
	source, err := fixture.New(resources)
	if err != nil {
		return err
	}
	source, cleanup, err := automationSource(source)
	if err != nil {
		return err
	}
	defer cleanup()
	session, err := app.New(source, playback.New(mpv.Opener{Library: previewbundle.Library}, nil))
	if err != nil {
		return err
	}
	coverData, err := os.ReadFile(filepath.Join(resources, "cover.png"))
	if err != nil {
		return playback.Media
	}
	cover, err := gui.DecodeBitmap(coverData)
	if err != nil {
		return playback.Media
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &application{session: session, cancel: cancel, source: source, danmaku: danmakuview.New()}
	mygo.App.WhenReady(func() {
		interval, err := doubleClickInterval()
		if err != nil {
			a.closeError = err
			mygo.App.Quit()
			return
		}
		a.view = &playerview.View{Player: session, Danmaku: a.danmaku, DoubleClickInterval: interval,
			AfterTick: func() { a.bindDanmaku(a.session.State()) },
			Surface:   func(c *gui.Context, w, h float32) { mpv.DrawSized(c, session.Engine(), w, h) },
			Cover: func(c *gui.Context, id string) {
				if id == "preview-cover" {
					basic.Image(cover).Style(style.Size(80, 45))
				}
			},
			Fullscreen: func() bool { return a.window != nil && a.window.IsFullScreen() },
			SetFullscreen: func(enabled bool) {
				a.recordFullscreen("request", &enabled)
				a.window.SetFullScreen(enabled)
			},
		}
		a.window = mygo.NewWindow(mygo.WindowOptions{Title: "My Bilibili Preview", Width: 1120, Height: 760, MinWidth: 800, MinHeight: 600, Content: gui.View(func() {
			a.view.Render()
			a.automationRender()
		})})
		a.automationSetup()
		a.window.OnEnterFullScreen(func() {
			a.recordFullscreen("did-enter", nil)
			a.view.Refresh()
		})
		a.window.OnLeaveFullScreen(func() {
			a.recordFullscreen("did-exit", nil)
			a.view.Refresh()
		})
		a.window.OnClose(func(e *mygo.CloseEvent) {
			if !a.onClose() {
				e.PreventDefault()
			}
		})
		a.window.OnClosed(func() { a.automationClosed(); mygo.App.Quit() })
		if err := session.Start(ctx); err != nil {
			a.closeError = err
			a.window.Close()
			return
		}
		showStartupWindow(a.window)
	})
	runErr := mygo.App.Run()
	disposeErr := a.dispose()
	// Normal window close already joined source ownership before disposal. The
	// event loop has ended here; also finish cleanup after a native run failure.
	<-a.session.Done()
	a.closing.wait()
	if runErr != nil {
		return playback.Media
	}
	if disposeErr != nil {
		return disposeErr
	}
	return a.closeError
}

func (a *application) dispose() error {
	if a.danmaku != nil {
		a.danmaku.Close()
	}
	if err := a.session.Close(); err != nil {
		return err
	}
	if mpv.Owned() != (mpv.Resources{}) {
		return playback.Media
	}
	return nil
}

func (a *application) onClose() bool {
	err := a.dispose()
	if a.closeError == nil {
		a.closeError = err
	}
	return a.closing.ready(a.session.Done(), func() {
		a.window.Update(func() { a.window.Close() })
	})
}
