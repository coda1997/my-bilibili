//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	_ "github.com/egoist/mygo/plugins/automation"
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

const automationBuild = true

// The test seam creates its own loopback listener. No caller-supplied media or
// origin can enter the normal app or this controlled delayed-loading scenario.
type delayedSource struct {
	app.Source
	origin           string
	requests, active atomic.Int64
}

func (s *delayedSource) Resolve(ctx context.Context, request app.ResolveRequest) (app.Resolution, error) {
	resolution, err := s.Source.Resolve(ctx, request)
	if err != nil {
		return app.Resolution{}, err
	}
	resolution.Input = playback.Input{URL: s.origin + "/delayed"}
	return resolution, nil
}
func automationSource(source app.Source) (app.Source, func(), error) {
	mode := os.Getenv("MY_BILIBILI_E2E_SCENARIO")
	if mode == "" {
		return source, func() {}, nil
	}
	switch mode {
	case "source-detail", "source-detail-failure", "source-resolve", "source-resolve-failure", "source-timeout":
		controlled := &controlledSource{Source: source, mode: mode, gate: make(chan struct{})}
		return controlled, controlled.release, nil
	}
	if mode != "delayed" {
		return nil, nil, playback.Invalid
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, playback.Media
	}
	delayed := &delayedSource{Source: source, origin: "http://" + listener.Addr().String()}
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/delayed" {
			http.NotFound(w, r)
			return
		}
		delayed.requests.Add(1)
		delayed.active.Add(1)
		defer delayed.active.Add(-1)
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
			http.Error(w, "synthetic delayed fixture", http.StatusServiceUnavailable)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	return delayed, func() { _ = server.Close() }, nil
}

var automationPosition = style.Of(style.Position(style.Absolute), style.Left(-20000), style.Top(-20000))

func observationLabel(key string, read func() string) func() {
	text := gui.NewSignal(read())
	gui.Show(func() bool { return text.Get() != "" }, func() {
		// Automation reads the accessibility label. Laying out a JSON snapshot
		// as one-pixel-wide text delays the very frames the driver measures.
		basic.AccessibleText(text).Key(key).Style(automationPosition, style.Size(1))
	})
	return func() { text.Set(read()) }
}

func automationText(key string, read func() string) {
	update := observationLabel(key, read)
	// A covered macOS window can stop receiving frames while a worker
	// changes state. Keep the RPC observation fresh on the UI thread.
	window := gui.Current()
	var cancel, poll func()
	poll = func() {
		update()
		cancel = window.After(playback.PollInterval, poll)
	}
	cancel = window.After(playback.PollInterval, poll)
	gui.OnCleanup(func() { cancel() })
	gui.OnFrame(func(gui.Frame) bool {
		update()
		return true
	})
}

func (a *application) automationRender() {
	// Absolute placement leaves the product layout intact. These controls and
	// sanitized observations are linked only into explicitly requested e2e builds.
	gui.Column().Key("e2e-controls").Style(automationPosition).Children(func() {
		gui.Button("Cancel parent").Key("e2e-cancel").OnClick(a.cancel)
		gui.Button("Dispose playback").Key("e2e-dispose").OnClick(func() {
			a.closeError = a.dispose()
			a.view.Refresh()
		})
		gui.Button("Close window").Key("e2e-close-window").OnClick(func() { a.window.Close() })
		gui.Button("Narrow window").Key("e2e-narrow").OnClick(func() { a.window.SetContentSize(800, 600) })
		gui.Button("Wide window").Key("e2e-wide").OnClick(func() { a.window.SetContentSize(1120, 760) })
		if controlled, ok := a.source.(*controlledSource); ok {
			gui.Button("Release source").Key("e2e-release-source").OnClick(controlled.release)
			gui.Button("Close after native minimize").Key("e2e-minimized-close").OnClick(func() {
				controlled.closeOnMinimize = true
				a.window.Minimize()
			})
		}
	})
	automationText("e2e-observation", func() string {
		observation := a.automationObservation(a.window.IsFullScreen(), a.window.IsMinimized())
		data, _ := json.Marshal(observation)
		return string(data)
	})
	a.renderFullscreen()
}

func (a *application) automationObservation(fullscreen, minimized bool) previewbundle.Observation {
	observation := previewbundle.Observation{State: a.session.State(), Fullscreen: fullscreen, Minimized: minimized, Resources: mpv.Owned(), Tracks: mpv.Inspect(a.session.Engine())}
	observation.Danmaku = observeDanmaku(a.danmaku.State())
	if delayed, ok := a.source.(*delayedSource); ok {
		active := delayed.active.Load()
		observation.Delay = previewbundle.DelayObservation{Requests: delayed.requests.Load(), Active: active}
	}
	if controlled, ok := a.source.(*controlledSource); ok {
		observation.Source = controlled.snapshot()
	}
	if a.closeError != nil {
		observation.DisposalError = playback.Media
	}
	return observation
}
