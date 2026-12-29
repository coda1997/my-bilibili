package mpv

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"
	"unsafe"

	"my-bilibili/internal/playback"
)

func TestLiveStreamOptionsAndZeroDurationReady(t *testing.T) {
	for _, tc := range []struct {
		name      string
		format    playback.StreamFormat
		wantLavf  string
		wantRefs  string
		wantWhite string
	}{
		{"hls", playback.FormatHLS, "hls", "yes", "protocol_whitelist=https,tls,tcp"},
		{"flv", playback.FormatFLV, "flv", "no", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake()
			tracks := trackNode(true, true, false)
			var mu sync.Mutex
			options := map[string]string{}
			f.a.option = func(_ uintptr, name, value string) int32 {
				mu.Lock()
				options[name] = value
				mu.Unlock()
				return 0
			}
			f.a.getProperty = func(_ uintptr, name string, _ int32, p unsafe.Pointer) int32 {
				if name == "pause" {
					*(*int32)(p) = 1
					return 0
				}
				*(*nodeValue)(p) = tracks.root
				return 0
			}
			in := playback.Input{
				URL:     "https://cdn.example.test/live/stream",
				Live:    true,
				Format:  tc.format,
				Headers: map[string]string{"Referer": playback.PublicLiveReferer, "User-Agent": playback.PublicUserAgent},
			}
			plain, err := (Opener{Policy: playback.HTTPSPolicy{}, loader: func(string) (*nativeAPI, error) { return f.a, nil }}).Open(context.Background(), in)
			if err != nil {
				t.Fatalf("Open(%s): %v", tc.name, err)
			}
			e := plain.(*engine)
			defer e.Close()
			select {
			case <-f.sent:
			case <-time.After(time.Second):
				t.Fatal("loadfile not sent")
			}
			// Live streams emit file-loaded (ID 8) without a positive duration property.
			f.events <- &event{ID: 5, Reply: 1}
			f.events <- &event{ID: 8}
			await(t, func() bool { return e.Snapshot().State != playback.Loading })
			if s := e.Snapshot(); s.State != playback.Ready || s.Duration != 0 {
				t.Fatalf("live stream state = %+v, want Ready with zero duration", s)
			}
			_ = e.Close()
			mu.Lock()
			gotLavf, gotRefs, gotWhite, gotTLS := options["demuxer-lavf-format"], options["access-references"], options["demuxer-lavf-o"], options["tls-verify"]
			mu.Unlock()
			if gotLavf != tc.wantLavf || gotRefs != tc.wantRefs || gotWhite != tc.wantWhite || gotTLS != "yes" {
				t.Fatalf("options = (lavf=%q refs=%q lavf-o=%q tls=%q), want (%q %q %q yes)",
					gotLavf, gotRefs, gotWhite, gotTLS, tc.wantLavf, tc.wantRefs, tc.wantWhite)
			}
			if Owned() != (Resources{}) {
				t.Fatalf("ownership leaked: %+v", Owned())
			}
			runtime.KeepAlive(tracks)
		})
	}
}
