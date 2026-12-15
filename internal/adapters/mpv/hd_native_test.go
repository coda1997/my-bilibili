//go:build darwin && arm64 && nativehd

package mpv_test

import (
	"fmt"
	"image"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

// Exercise the pinned runtime and the normal retained paint path offscreen.
// A 360p intermediate destroys the alternating one-pixel black/white columns.
func TestNativeHDDetail(t *testing.T) {
	if err := previewbundle.VerifyRuntime(); err != nil {
		t.Fatal(err)
	}
	for _, size := range []image.Point{{1280, 720}, {1920, 1080}, {1080, 1920}} {
		t.Run(fmt.Sprintf("%dx%d", size.X, size.Y), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "stripes.mp4")
			pattern := fmt.Sprintf("nullsrc=s=%dx%d:r=5:d=1,geq=lum='16+219*mod(X,2)':cb=128:cr=128", size.X, size.Y)
			cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", pattern,
				"-c:v", "libx264", "-preset", "ultrafast", "-qp", "0", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("generate test pattern: %v: %s", err, out)
			}
			player, err := (mpv.Opener{Library: previewbundle.Library}).Open(t.Context(), playback.Input{FilePath: path})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := player.Close(); err != nil || mpv.Owned() != (mpv.Resources{}) {
					t.Errorf("close: %v, resources=%+v", err, mpv.Owned())
				}
			}()
			w, h := float32(size.X), float32(size.Y)
			view := gui.NewTester(func() { mpv.DrawTargetSized(gui.Current(), player, w, h) }, w, h)
			defer view.Close()
			var contrast int
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
				view.Frame()
				if s := player.Snapshot(); s.State == playback.Failed {
					t.Fatal(s.Error)
				}
				if mpv.PicturePresented(player) {
					frame := view.Image()
					if frame.Bounds().Size() != size {
						t.Fatalf("paint bounds %v, want %v", frame.Bounds(), size)
					}
					contrast = 0
					for x := size.X/2 - 64; x < size.X/2+64; x += 2 {
						contrast += int(frame.RGBAAt(x+1, size.Y/2).R) - int(frame.RGBAAt(x, size.Y/2).R)
					}
					contrast /= 64
					if contrast >= 200 {
						t.Logf("mean adjacent-column contrast %d/255", contrast)
						return
					}
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatalf("mean adjacent-column contrast %d/255, want at least 200, painted=%t", contrast, mpv.PicturePresented(player))
		})
	}
}
