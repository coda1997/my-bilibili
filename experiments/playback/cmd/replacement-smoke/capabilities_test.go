package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// Verify the driver's key oracle against the pinned public widget, independently
// of mpv and automation transport.
func TestSeekSliderPlanMatchesPinnedWidget(t *testing.T) {
	value := gui.NewSignal(3.0)
	tt := gui.NewTester(func() {
		gui.StepSlider(value, 0, 8, .25).Label("probe seek").Style(style.Width(640))
	}, 760, 200)
	if err := tt.Click("probe seek"); err != nil {
		t.Fatal(err)
	}
	value.Set(3)
	tt.Frame()
	keys, targets := seekSliderPlan()
	if len(keys) != len(targets) {
		t.Fatal("incomplete oracle")
	}
	for i, key := range keys {
		k, ok := map[string]gui.Key{"Home": gui.KeyHome, "PageUp": gui.KeyPageUp, "Right": gui.KeyRight}[key]
		if !ok {
			t.Fatal("unknown key")
		}
		tt.Key(0, k)
		if math.Abs(value.Peek()-targets[i].Seconds()) > 1e-6 {
			t.Fatalf("key %d %s produced %.2fs; oracle expects %s", i, key, value.Peek(), targets[i])
		}
	}
	if value.Peek() != 4 || targets[len(targets)-1] != 4*time.Second {
		t.Fatal("slider plan does not reach original native target")
	}
}
