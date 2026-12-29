package catalog

import (
	"context"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

type liveRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn liveRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestLiveRoomDetailSlowAnchorTimeoutPreservesRoomInfo(t *testing.T) {
	prev := liveAnchorTimeout
	liveAnchorTimeout = 40 * time.Millisecond
	t.Cleanup(func() { liveAnchorTimeout = prev })

	server := fakebili.New(os.DirFS("../../../fixture/assets"))
	defer server.Close()

	var anchorTimedOut atomic.Bool
	rt := liveRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fakebili.LiveAnchorInfo {
			<-req.Context().Done()
			if req.Context().Err() == context.DeadlineExceeded {
				anchorTimedOut.Store(true)
			}
			return nil, req.Context().Err()
		}
		return server.RoundTrip(req)
	})
	service := transport.New(rt)
	defer func() { service.Close(); <-service.Done() }()
	scope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	client := New(scope, server)
	defer client.Close()

	start := time.Now()
	video, err := client.LiveRoomDetail(context.Background(), "23058")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("LiveRoomDetail failed when anchor timed out: %v", err)
	}
	if !anchorTimedOut.Load() {
		t.Fatal("expected anchor lookup to hit its independent short timeout")
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("LiveRoomDetail took %v, expected fast fallback after short anchor timeout", elapsed)
	}
	if !video.IsLive() || video.Live.RoomID != 23058 || video.Creator != "直播间 23058" {
		t.Fatalf("unexpected fallback live video: %+v", video)
	}

	// Explicit parent cancellation during anchor lookup must still return Canceled.
	parent, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	if _, err := client.LiveRoomDetail(parent, "23058"); err != domain.Canceled {
		t.Fatalf("LiveRoomDetail with canceled parent = %v, want Canceled", err)
	}
}
