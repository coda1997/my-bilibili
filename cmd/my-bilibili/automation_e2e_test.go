//go:build e2e

package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/fixture"
)

func TestObservationUpdatesWithoutTextLayout(t *testing.T) {
	var value string
	var update func()
	ui := gui.NewTester(func() {
		update = observationLabel("e2e-observation", func() string { return value })
	}, 1120, 760)
	defer ui.Close()
	for _, value = range []string{`{"ready":false}`, `{"ready":true}`, ""} {
		update()
		ui.Frame()
		nodes := ui.Access().Nodes
		if value == "" {
			if len(nodes) != 0 {
				t.Fatal("empty observation retained a node", nodes)
			}
		} else if len(nodes) != 1 || nodes[0].Role != gui.RoleText || nodes[0].Label != value {
			t.Fatal("automation did not receive the current observation", nodes)
		}
		if shaped := ui.Stats().Shaped; shaped != 0 {
			t.Fatalf("shaped offscreen observation text %d times", shaped)
		}
	}
}

func TestControlledDelayedRequestIsObservedAndCanceled(t *testing.T) {
	t.Setenv("MY_BILIBILI_E2E_SCENARIO", "delayed")
	source, err := fixture.New("../../internal/fixture/assets")
	if err != nil {
		t.Fatal(err)
	}
	got, cleanup, err := automationSource(source)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	delayed := got.(*delayedSource)
	r, err := got.Resolve(context.Background(), app.ResolveRequest{Part: "part-1"})
	in := r.Input
	if err != nil || in.Validate() != nil {
		t.Fatal(err)
	}
	if _, err := got.Resolve(context.Background(), app.ResolveRequest{Part: "unknown"}); err == nil {
		t.Fatal("unknown ID accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if res != nil {
			res.Body.Close()
		}
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for delayed.active.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if delayed.requests.Load() != 1 || delayed.active.Load() != 1 {
		t.Fatal("real request not observed")
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("delayed response unexpectedly completed")
	}
	for delayed.active.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if delayed.active.Load() != 0 {
		t.Fatal("delayed handler survived request cancellation")
	}
}
