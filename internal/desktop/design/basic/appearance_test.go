package basic_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func TestLiveAppearance(t *testing.T) {
	brand := gui.NewSignal(false)
	var ctx *gui.Context
	ui := gui.NewTester(func() {
		ctx = gui.Current()
		basic.FollowAppearance(ctx, brand.Get)
		basic.Surface(gui.Column(), basic.Content).Style(style.Size(style.Fill)).Children(func() {
			basic.ToolbarGroup().Children(func() {
				basic.Segment(func() bool { return true }).Label("已选").Style(style.Width(90))
			})
			basic.Surface(gui.Row(), basic.MediaOverlay).Style(style.Size(180, 60)).Label("媒体")
		})
	}, 260, 150)
	defer ui.Close()
	ui.SetDark(false)
	ui.Frame()
	initial := ctx.Theme().Accent
	system := style.Hex("#137157")
	ui.SetPreferences(gui.Preferences{Accent: system})
	ui.Frame()
	if ctx.Theme().Accent != system {
		t.Fatalf("system accent %v", ctx.Theme().Accent)
	}
	brand.Set(true)
	ui.Frame()
	if ctx.Theme().Accent != initial {
		t.Fatal("brand accent was not restored")
	}
	sample := func() uint8 {
		ui.Advance(200 * time.Millisecond)
		r, ok := ui.Find("媒体")
		if !ok {
			t.Fatal("missing media surface")
		}
		return ui.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2)).R
	}
	translucent := sample()
	for _, prefs := range []gui.Preferences{{ReduceTransparency: true}, {HighContrast: true}} {
		ui.SetPreferences(prefs)
		if opaque := sample(); opaque >= translucent {
			t.Fatalf("fallback has red=%d, expected darker than %d", opaque, translucent)
		}
		ui.SetPreferences(gui.Preferences{})
		if sample() != translucent {
			t.Fatal("transparency did not recover")
		}
	}
	ui.SetDark(true)
	ui.Frame()
	if ctx.Theme().Accent == initial {
		t.Fatal("dark accent did not update")
	}
	if node, ok := ui.AccessNamed("已选"); !ok || !node.Selected {
		t.Fatal("lost selection on appearance change")
	}
}
