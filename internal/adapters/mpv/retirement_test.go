package mpv

import (
	"context"
	"testing"
	"time"

	"my-bilibili/internal/playback"
)

func TestRetireWithoutBlockingAndJoinBeforeNextNativeLoad(t *testing.T) {
	var retiring Retirements
	release := make(chan struct{})
	entered, next := make(chan struct{}), make(chan struct{})
	o := Opener{Retiring: &retiring, loader: func(string) (*nativeAPI, error) {
		close(entered)
		<-release
		return fake().a, nil
	}}
	in := playback.Input{FilePath: "synthetic.mp4"}
	first, err := o.Open(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	retiring.Retire(first)
	retiring.Tick()
	for range 8 {
		queued, err := o.Open(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		retiring.Retire(queued)
		select {
		case <-queued.(*engine).done:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("superseded worker stuck behind a blocked native owner")
		}
	}
	retiring.Tick()
	if len(retiring.Owners()) != 1 {
		t.Fatal("only the native owner should still be retiring")
	}
	o.loader = func(string) (*nativeAPI, error) {
		close(next)
		return fake().a, nil
	}
	second, err := o.Open(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	select {
	case <-next:
		close(release)
		t.Fatal("opened another core before joining old worker")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-next:
	case <-time.After(time.Second):
		t.Fatal("replacement never opened")
	}
	<-first.(*engine).done
	retiring.Tick()
	if retiring.Busy() || first.Snapshot().State != playback.Closed {
		t.Fatal("UI buffers still owned after shutdown")
	}
}
