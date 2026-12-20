//go:build e2e

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
	"my-bilibili/internal/account"
	accountview "my-bilibili/internal/desktop/pages/account"
)

func TestSyntheticLoginExcludesLiveAdapters(t *testing.T) {
	if !syntheticBuild {
		t.Fatal("e2e mode missing")
	}
	cmd := exec.Command("go", "list", "-tags=e2e", "-deps", ".")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("inspect e2e dependencies failed")
	}
	for _, p := range []string{"my-bilibili/internal/adapters/credentials", "my-bilibili/internal/adapters/bilibili/account"} {
		if bytes.Contains(out, []byte(p)) {
			t.Fatal("e2e includes real credential/service adapter")
		}
	}
	for _, o := range []options{{begin: true}, {restoreCheck: true}, {synthetic: true, begin: true}} {
		if _, err := compose(o); err == nil {
			t.Fatal("e2e live mode accepted")
		}
	}
}

func TestSyntheticObserverUpdatesMountedLogin(test *testing.T) {
	fixture, err := compose(options{synthetic: true})
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(fixture.close)
	app := &application{backend: fixture, manager: account.New(fixture.gateway, fixture.store), out: io.Discard}
	test.Cleanup(func() {
		app.manager.RequestClose(true)
		select {
		case <-app.manager.Done():
		case <-time.After(time.Second):
			test.Error("synthetic manager did not finish close")
		}
	})
	app.view = accountview.New(app.manager, app.requestClose)
	screen := gui.NewTester(app.render, 440, 640)
	test.Cleanup(screen.Close)
	if !screen.HasText("正在恢复登录") || !screen.HasExactText("light") {
		test.Fatal("test login did not mount")
	}
	waitFor := func(phase account.Phase) {
		test.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			state := app.manager.Snapshot()
			if state.Phase == phase && (!state.Busy || phase == account.Waiting) {
				app.observe()
				screen.Frame()
				encoded, err := json.Marshal(safeReceipt("synthetic-state", state))
				if _, ok := screen.AccessNamed(string(encoded)); err != nil || !ok {
					test.Fatal("synthetic receipt was not published to automation")
				}
				if !screen.HasText(`"phase":"`+string(phase)+`"`) || screen.HasText(syntheticPayload) {
					test.Fatal("synthetic receipt was stale or exposed private state")
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
		test.Fatal("synthetic login did not reach expected state")
	}
	if err := app.manager.Restore(); err != nil {
		test.Fatal(err)
	}
	waitFor(account.SignedOut)
	if err := screen.Click("开始扫码登录"); err != nil {
		test.Fatal(err)
	}
	waitFor(account.Waiting)
	if !screen.HasText("等待扫码") {
		test.Fatal("observer did not display the synthetic QR")
	}
	checkSyntheticQR(test, screen)
	if err := screen.Focus("test-dark"); err != nil {
		test.Fatal(err)
	}
	screen.Key(0, gui.KeySpace)
	if _, ok := screen.AccessNamed("dark"); !ok {
		test.Fatal("test theme did not update the accessibility tree")
	}
	checkSyntheticQR(test, screen)
	screen.Resize(400, 560)
	checkSyntheticQR(test, screen)
	if err := screen.Click("取消本次登录"); err != nil {
		test.Fatal(err)
	}
	waitFor(account.SignedOut)
	if _, ok := screen.AccessNamed("扫码登录二维码"); ok || !screen.HasText("开始扫码登录") {
		test.Fatal("canceled QR remained in the mounted view")
	}
	if len(screen.Untracked()) != 0 || len(screen.OwnedWrites()) != 0 {
		test.Fatalf("login binding diagnostics: untracked=%v writes=%v", screen.Untracked(), screen.OwnedWrites())
	}
}

func checkSyntheticQR(test *testing.T, screen *gui.Tester) {
	test.Helper()
	image, ok := screen.AccessNamed("扫码登录二维码")
	if !ok || image.Offscreen || image.Bounds.W != image.Bounds.H || image.Bounds.W < 1 {
		test.Fatal("synthetic QR missing or clipped")
	}
	code, err := qrcode.New(syntheticPayload, qrcode.Medium)
	if err != nil {
		test.Fatal("invalid synthetic reference")
	}
	matrix := code.Bitmap()
	unit := image.Bounds.W / float32(len(matrix))
	if unit < 1 || unit != float32(int(unit)) {
		test.Fatal("fractional QR module")
	}
	pixels := screen.Image()
	for row, values := range matrix {
		for column, dark := range values {
			pixel := pixels.RGBAAt(int(image.Bounds.X+(float32(column)+0.5)*unit), int(image.Bounds.Y+(float32(row)+0.5)*unit))
			if pixel.A != 255 || dark && max(pixel.R, pixel.G, pixel.B) > 25 || !dark && min(pixel.R, pixel.G, pixel.B) < 230 {
				test.Fatal("mounted QR pixels or quiet zone changed")
			}
		}
	}
}
