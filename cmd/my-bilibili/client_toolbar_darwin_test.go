package main

import (
	"testing"

	gui "github.com/egoist/mygo/ui"
)

func TestToolbarCentersOnTrafficLights(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	a := shellForCore(h)
	position := a.windowOptions().TrafficLightPosition
	if position == nil {
		t.Fatal("default inset traffic lights sit above the toolbar center")
	}
	ui := gui.NewTester(a.testView, 800, 600)
	t.Cleanup(ui.Close)
	// The close button is 14 pt across. The next two centers are 23 pt apart.
	center := float32(position.Y + 7)
	right := float32(position.X + 2*23 + 14)
	ui.SetTitleBar(gui.TitleBar{Left: right, Height: 2 * center, Bottom: center + 7})
	ui.Frame()
	for range 2 {
		if _, found := ui.Find("打开链接或编号"); found {
			t.Fatal("toolbar still has a separate link button")
		}
		for _, label := range []string{"切换侧栏", "搜索视频或粘贴链接", "搜索"} {
			r, found := ui.Find(label)
			if !found || r.Center().Y != center || r.X < right {
				t.Fatalf("%s at %+v, want center Y %g and X >= %g", label, r, center, right)
			}
		}
		if err := ui.Click("切换侧栏"); err != nil {
			t.Fatal(err)
		}
	}
}
