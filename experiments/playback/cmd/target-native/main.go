// Target-native is the explicit, transient-stdin composition for one reviewed source.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/experiments/playback/targetprobe"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/playback"
)

func main() {
	fs := flag.NewFlagSet("target-native", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	library := fs.String("library", "", "verified absolute libmpv path")
	if fs.Parse(os.Args[1:]) != nil || fs.NArg() != 0 || !filepath.IsAbs(*library) {
		fmt.Fprintln(os.Stderr, "invalid target configuration")
		os.Exit(2)
	}
	// Direct launches also drop proxy inheritance; this affects only this process.
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		_ = os.Unsetenv(k)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	b, e := targetprobe.ReadDescriptor(ctx, os.Stdin)
	cancel()
	if e != nil {
		fmt.Fprintln(os.Stderr, "target input unavailable")
		os.Exit(2)
	}
	p, e := targetprobe.Parse(b, nil)
	b = nil
	if e != nil {
		fmt.Fprintln(os.Stderr, "target input rejected")
		os.Exit(2)
	}
	session := targetprobe.NewSession(mpv.Opener{Library: *library, Policy: p}, p, nil)
	mygo.App.WhenReady(func() {
		var w *mygo.Window
		quit := func() {
			session.Close()
			if w != nil {
				w.Close()
			} else {
				mygo.App.Quit()
			}
		}
		w = mygo.NewWindow(mygo.WindowOptions{Title: "Authorized Target Playback Probe", Width: 760, Height: 650, Content: gui.View(func() {
			renderSession(session, quit)
		})})
		w.OnClose(func(*mygo.CloseEvent) { session.Close() })
		w.OnClosed(func() {
			if mpv.Owned() != (mpv.Resources{}) {
				fmt.Fprintln(os.Stderr, "target cleanup failed")
				os.Exit(1)
			}
			mygo.App.Quit()
		})
		w.Show()
		mygo.App.Focus()
		w.Focus()
	})
	if mygo.App.Run() != nil {
		fmt.Fprintln(os.Stderr, "target application failed")
		os.Exit(1)
	}
}

func renderSession(session *targetprobe.Session, quit func()) {
	ctx := gui.Current()
	session.Tick()
	if session.Expired() {
		quit()
		return
	}
	current := gui.NewSignalFunc(session.Snapshot(), nil)
	var poll, cancel func()
	poll = func() {
		session.Tick()
		if session.Expired() {
			quit()
			return
		}
		current.Set(session.Snapshot())
		cancel = ctx.After(playback.PollInterval, poll)
	}
	cancel = ctx.After(playback.PollInterval, poll)
	gui.OnCleanup(func() { cancel() })
	action := func(run func()) func() {
		return func() {
			run()
			current.Set(session.Snapshot())
		}
	}
	gui.Column().Style(style.Padding(18), style.Gap(8)).Children(func() {
		gui.Text("Authorized public test video").Style(style.FontSize(23))
		gui.Text("One reviewed rendition · transient session").Style(style.FontSize(12))
		gui.Box().Style(style.Size(640, 360)).Children(func() {
			gui.DynamicOn(func() uint64 {
				status := current.Get()
				if !status.Owned {
					return 0
				}
				return status.Generation
			}, func(generation uint64) {
				if generation != 0 {
					mpv.DrawTarget(ctx, session.Engine())
				}
			})
		})
		gui.Row().Style(style.Gap(8)).Children(func() {
			gui.Button("Open").Key("open").Disabled(func() bool { return current.Get().Owned }).OnClick(action(func() {
				_ = session.Open(context.Background())
			}))
			for _, button := range []struct {
				key, label string
				cmd        playback.Command
			}{
				{"play", "Play", playback.Command{Kind: playback.Play}},
				{"pause", "Pause", playback.Command{Kind: playback.Pause}},
				{"seek", "Seek 3s", playback.Command{Kind: playback.Seek, Position: 3 * time.Second}},
				{"volume", "Volume 25%", playback.Command{Kind: playback.Volume, Value: .25}},
				{"rate", "Rate 1.5x", playback.Command{Kind: playback.Rate, Value: 1.5}},
			} {
				gui.Button(button.label).Key(button.key).OnClick(action(func() { _ = session.Command(button.cmd) }))
			}
		})
		gui.Row().Style(style.Gap(8)).Children(func() {
			gui.Button("Cancel").Key("cancel").OnClick(action(session.Cancel))
			gui.Button("Close media").Key("close").OnClick(action(session.Close))
			gui.Button("Retry same input").Key("retry").OnClick(action(func() { _ = session.Retry(context.Background()) }))
			gui.Button("Quit").Key("quit").OnClick(quit)
		})
		hidden := ctx.WindowHidden()
		gui.Text(func() string {
			data, _ := json.Marshal(struct {
				targetprobe.Status
				WindowHidden bool `json:"window_hidden"`
			}{current.Get(), hidden.Get()})
			return "snapshot " + string(data)
		}).Style(style.FontSize(9))
		gui.Text(func() string {
			current.Get()
			data, _ := json.Marshal(mpv.Owned())
			return "resources " + string(data)
		}).Style(style.FontSize(9))
		gui.Text(func() string {
			current.Get()
			data, _ := json.Marshal(mpv.Inspect(session.Engine()))
			return "tracks " + string(data)
		}).Style(style.FontSize(9))
	})
}
