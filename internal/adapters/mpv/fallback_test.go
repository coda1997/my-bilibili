package mpv

import (
	"image"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/egoist/mygo/native"
	"my-bilibili/internal/playback"
)

func TestGPUFallbackRestoresSelectedTracks(t *testing.T) {
	for _, tc := range []struct {
		name     string
		restored *trackFixture
		vid      int64
		noFrame  bool
		want     playback.State
	}{
		{"external-audio", trackNode(true, true, true), 7, false, playback.Ready},
		{"missing-audio", trackNode(true, false, false), 7, false, playback.Failed},
		{"embedded-audio", trackNode(true, true, false), 7, false, playback.Failed},
		{"wrong-video", trackNode(true, true, true), 1, false, playback.Failed},
		{"software-frame-timeout", trackNode(true, true, true), 7, true, playback.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, sent, frame := fallbackNative(tc.restored, tc.vid)
				in := playback.Input{URL: "http://127.0.0.1/video", AudioURL: "http://127.0.0.1/audio"}
				opener := Opener{loader: func(string) (*nativeAPI, error) { return f.a, nil }}
				player, err := opener.Open(t.Context(), in)
				if err != nil {
					t.Fatal(err)
				}
				e := player.(*engine)
				defer e.Close()
				load := receiveQueuedCommand(t, sent, []string{"loadfile", in.URL, "replace"})
				duration := float64(60)
				p := property{Format: 5, Data: unsafe.Pointer(&duration)}
				f.events <- &event{ID: 5, Reply: load.id}
				f.events <- &event{ID: 8}
				f.events <- &event{ID: 22, Reply: 2, Data: unsafe.Pointer(&p)}
				frame.Store(true) // The GPU draw fails and starts recovery.
				off := receiveQueuedCommand(t, sent, []string{"set", "vid", "no"})
				deadline := time.Now().Add(3 * time.Second)
				f.events <- &event{ID: 5, Reply: off.id}
				on := receiveQueuedCommand(t, sent, []string{"set", "vid", "7"})
				f.events <- &event{ID: 5, Reply: on.id}
				if err := e.Command(playback.Command{Kind: playback.Play}); err != nil {
					t.Fatal(err)
				}
				if tc.noFrame {
					time.Sleep(time.Until(deadline) - time.Millisecond)
					if e.Snapshot().State == playback.Failed || len(sent) > 0 {
						t.Fatal("recovery ended before the first software frame or its deadline")
					}
				} else {
					frame.Store(true)
					select {
					case <-f.rendered:
					case <-time.After(time.Second):
						t.Fatal("software renderer missed the first frame")
					}
				}
				if tc.want == playback.Ready {
					receiveQueuedCommand(t, sent, []string{"set", "pause", "no"})
					if e.Snapshot().State != tc.want || Inspect(e) != (Tracks{Video: true, Audio: true, ExternalAudio: true}) {
						t.Fatal("recovery lost the selected tracks", e.Snapshot(), Inspect(e))
					}
					return
				}
				select {
				case <-e.done:
				case <-time.After(3 * playback.PollInterval):
					t.Fatal("invalid recovery did not finish disposal", e.Snapshot(), Owned())
				}
				if s := e.Snapshot(); s.State != tc.want || s.Error != playback.Media || Owned() != (Resources{}) || len(sent) != 0 {
					t.Fatal("failed recovery leaked resources or resumed playback", s, Owned())
				}
			})
		})
	}
}

// Deliver one frame on demand to each renderer. A successful command reply
// may still leave mpv on a different track, so model the selection separately.
func fallbackNative(restored *trackFixture, restoredID int64) (*fakeNative, <-chan queuedNativeCommand, *atomic.Bool) {
	f := fake()
	sent := make(chan queuedNativeCommand, 8)
	var frame atomic.Bool
	f.a.renderUpdate = func(uintptr) uint64 {
		if frame.Swap(false) {
			return 1
		}
		return 0
	}
	f.a.openGPU = func(uintptr) *renderContext {
		return &renderContext{
			handle: 3, texture: native.NewTexture(), free: func() {},
			draw: func(image.Point) frameResult { return frameFailed },
		}
	}
	tracks, vid := trackNode(true, true, true), int64(7)
	command := f.a.command
	f.a.command = func(core uintptr, id uint64, p unsafe.Pointer) int32 {
		if id == 0 {
			return command(core, id, p) // Use the normal shutdown acknowledgment.
		}
		args := commandArgs(p)
		if len(args) == 3 && args[1] == "vid" {
			tracks, vid = restored, restoredID
			if args[2] == "no" {
				tracks, vid = trackNode(false, true, true), 0
				selection := property{Format: 6, Data: unsafe.Pointer(&tracks.root)}
				f.events <- &event{ID: 22, Reply: 7, Data: unsafe.Pointer(&selection)}
			}
		}
		sent <- queuedNativeCommand{id, args}
		return 0
	}
	f.a.getProperty = func(_ uintptr, name string, _ int32, p unsafe.Pointer) int32 {
		switch name {
		case "track-list":
			*(*nodeValue)(p) = tracks.root
		case "vid":
			*(*int64)(p) = vid
		case "pause":
			*(*int32)(p) = 1
		case "eof-reached":
			*(*int32)(p) = 0
		default:
			return -1
		}
		runtime.KeepAlive(tracks)
		return 0
	}
	return f, sent, &frame
}
