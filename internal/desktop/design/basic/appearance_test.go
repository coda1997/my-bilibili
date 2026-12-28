package basic_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func TestControlBordersFollowPreferences(t *testing.T) {
	defer basic.SetShowBorders(false)
	ui := gui.NewTester(func() {
		basic.FollowAppearance(gui.Current(), nil)
		basic.Button("操作", basic.SecondaryAction).Style(style.Width(100))
	}, 120, 60)
	defer ui.Close()
	ui.SetDark(false)
	if err := ui.Focus("操作"); err != nil {
		t.Fatal(err)
	}
	bounds, _ := ui.Find("操作")
	edge := func() uint8 {
		ui.Advance(250 * time.Millisecond)
		if r, ok := ui.Find("操作"); !ok || r != bounds || !ui.Focused("操作") {
			t.Fatalf("changing borders moved the button or focus: %v -> %v", bounds, r)
		}
		return ui.Image().RGBAAt(int(bounds.Center().X), int(bounds.Y)).R
	}
	initial := edge()
	basic.SetShowBorders(true)
	if shown := edge(); int(initial)-int(shown) < 60 {
		t.Fatalf("Show Borders did not outline the control: %d -> %d", initial, shown)
	}
	basic.SetShowBorders(false)
	if edge() != initial {
		t.Fatal("control kept its outline after disabling Show Borders")
	}
	ui.SetPreferences(gui.Preferences{HighContrast: true})
	if edge() >= initial {
		t.Fatal("increased contrast did not strengthen the outline")
	}
}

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
