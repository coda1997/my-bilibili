package mpv

import (
	"context"
	"maps"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"my-bilibili/internal/playback"
)

func decodeNodeMap(t *testing.T, format int32, p unsafe.Pointer) map[string]string {
	t.Helper()
	if format != 6 {
		t.Fatalf("optionNode format = %d, want 6 (MPV_FORMAT_NODE)", format)
	}
	n := (*nodeValue)(p)
	if n.Format != 8 || n.pointer() == nil {
		t.Fatalf("node format = %d ptr=%v, want 8 (MPV_FORMAT_NODE_MAP)", n.Format, n.pointer())
	}
	list := (*nodeList)(n.pointer())
	if list.Count < 0 || list.Count > 16 || list.Count > 0 && (list.Values == nil || list.Keys == nil) {
		t.Fatalf("invalid nodeList: %+v", *list)
	}
	out := make(map[string]string, int(list.Count))
	keys := unsafe.Slice(list.Keys, int(list.Count))
	vals := unsafe.Slice(list.Values, int(list.Count))
	for i := range int(list.Count) {
		k, ok := nodeString(keys[i])
		if !ok {
			t.Fatalf("invalid key at %d", i)
		}
		if vals[i].Format != 1 {
			t.Fatalf("value[%q] format = %d, want 1 (MPV_FORMAT_STRING)", k, vals[i].Format)
		}
		v, ok := nodeString((*byte)(vals[i].pointer()))
		if !ok {
			t.Fatalf("invalid string value for %q", k)
		}
		out[k] = v
	}
	return out
}

func TestLiveStreamOptionsAndZeroDurationReady(t *testing.T) {
	for _, tc := range []struct {
		name      string
		url       string
		policy    playback.InputPolicy
		format    playback.StreamFormat
		wantLavf  string
		wantRefs  string
		wantWhite string
		wantTLS   string
	}{
		{"hls-https", "https://cdn.example.test/live/stream.m3u8", playback.HTTPSPolicy{}, playback.FormatHLS, "hls", "yes", "https,tls,tcp", "yes"},
		{"hls-loopback", "http://127.0.0.1:8080/live/stream.m3u8", nil, playback.FormatHLS, "hls", "yes", "http,https,tls,tcp", ""},
		{"flv-https", "https://cdn.example.test/live/stream.flv", playback.HTTPSPolicy{}, playback.FormatFLV, "flv", "no", "", "yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake()
			tracks := trackNode(true, true, false)
			var mu sync.Mutex
			options := map[string]string{}
			var lavfOpts map[string]string
			f.a.option = func(_ uintptr, name, value string) int32 {
				// Simulate mpv's CLI keyvalue list parser rejecting unescaped commas in string options.
				if name == "demuxer-lavf-o" && strings.Contains(value, ",") {
					t.Errorf("demuxer-lavf-o passed via string option with unescaped commas: %q", value)
					return -4 // MPV_ERROR_OPTION_FORMAT
				}
				mu.Lock()
				options[name] = value
				mu.Unlock()
				return 0
			}
			f.a.optionNode = func(_ uintptr, name string, format int32, p unsafe.Pointer) int32 {
				if name == "demuxer-lavf-o" {
					decoded := decodeNodeMap(t, format, p)
					mu.Lock()
					lavfOpts = decoded
					mu.Unlock()
				}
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
				URL:     tc.url,
				Live:    true,
				Format:  tc.format,
				Headers: map[string]string{"Referer": playback.PublicLiveReferer, "User-Agent": playback.PublicUserAgent},
			}
			plain, err := (Opener{Policy: tc.policy, loader: func(string) (*nativeAPI, error) { return f.a, nil }}).Open(context.Background(), in)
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
			gotLavf, gotRefs, gotStringLavfO, gotTLS := options["demuxer-lavf-format"], options["access-references"], options["demuxer-lavf-o"], options["tls-verify"]
			gotLavfOpts := maps.Clone(lavfOpts)
			mu.Unlock()
			if gotStringLavfO != "" {
				t.Fatalf("demuxer-lavf-o unexpectedly set via string option: %q", gotStringLavfO)
			}
			if gotLavf != tc.wantLavf || gotRefs != tc.wantRefs || gotTLS != tc.wantTLS {
				t.Fatalf("options = (lavf=%q refs=%q tls=%q), want (%q %q %q)",
					gotLavf, gotRefs, gotTLS, tc.wantLavf, tc.wantRefs, tc.wantTLS)
			}
			if tc.wantWhite == "" {
				if len(gotLavfOpts) != 0 {
					t.Fatalf("unexpected demuxer-lavf-o for %s: %v", tc.name, gotLavfOpts)
				}
			} else if got := gotLavfOpts["protocol_whitelist"]; got != tc.wantWhite || len(gotLavfOpts) != 1 {
				t.Fatalf("demuxer-lavf-o node map = %v, want protocol_whitelist=%q", gotLavfOpts, tc.wantWhite)
			}
			if Owned() != (Resources{}) {
				t.Fatalf("ownership leaked: %+v", Owned())
			}
			runtime.KeepAlive(tracks)
		})
	}
}

func TestLiveHLSNodeMapFailureClosesCleanly(t *testing.T) {
	f := fake()
	f.a.optionNode = func(_ uintptr, name string, _ int32, _ unsafe.Pointer) int32 {
		if name == "demuxer-lavf-o" {
			return -4 // MPV_ERROR_OPTION_FORMAT
		}
		return 0
	}
	in := playback.Input{
		URL:     "https://cdn.example.test/live/stream.m3u8",
		Live:    true,
		Format:  playback.FormatHLS,
		Headers: map[string]string{"Referer": playback.PublicLiveReferer, "User-Agent": playback.PublicUserAgent},
	}
	plain, err := (Opener{Policy: playback.HTTPSPolicy{}, loader: func(string) (*nativeAPI, error) { return f.a, nil }}).Open(context.Background(), in)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	e := plain.(*engine)
	defer e.Close()
	await(t, func() bool { return e.Snapshot().State == playback.Failed })
	if s := e.Snapshot(); s.Error != playback.Media {
		t.Fatalf("error = %v, want Media", s.Error)
	}
	_ = e.Close()
	if Owned() != (Resources{}) {
		t.Fatalf("ownership leaked after demuxer-lavf-o failure: %+v", Owned())
	}
}
