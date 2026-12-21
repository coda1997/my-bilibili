package mpv

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"my-bilibili/internal/playback"
)

func TestReplacementWaitsOutsideNativeOwnership(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var retiring Retirements
		f := fake()
		release := make(chan struct{})
		f.release = release
		opener := Opener{Retiring: &retiring, loader: func(string) (*nativeAPI, error) { return f.a, nil }}
		open := func() playback.Engine {
			e, err := opener.Open(context.Background(), playback.Input{FilePath: "synthetic.mp4"})
			if err != nil {
				t.Fatal(err)
			}
			return e
		}
		first := open()
		<-f.sent
		retiring.Retire(first)
		synctest.Wait()
		next := fake()
		opener.loader = func(string) (*nativeAPI, error) { return next.a, nil }
		second := open()
		synctest.Wait()
		if got := Owned(); got != (Resources{Cores: 1, Renderers: 1, Workers: 2}) || second.Snapshot().State != playback.Loading {
			t.Error("replacement acquired native ownership during render teardown", got, second.Snapshot())
		}
		close(release)
		<-next.sent
		_ = second.Close()
		<-first.(*engine).done
		retiring.Tick()
		if retiring.Busy() || Owned() != (Resources{}) {
			t.Fatal("replacement left owners behind", Owned())
		}
	})
}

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
