package basic_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func TestSearchFocusAnimatesOnlyTheOutline(t *testing.T) {
	value := gui.NewSignal("")
	ui := gui.NewTester(func() {
		basic.SearchField(value, basic.SearchOptions{
			Key: "query", Label: "查找", Width: func() float32 { return 184 },
			Disabled: func() bool { return false }, Suggestions: func(string) []string { return nil },
			Submit: func() {},
		})
		basic.Button("返回", basic.SecondaryAction)
	}, 320, 160)
	defer ui.Close()
	ui.SetScale(2)
	field, ok := ui.Find("查找")
	if !ok {
		t.Fatal("missing field")
	}
	border := func() uint8 { return ui.Image().RGBAAt(int(2*field.Center().X), int(2*field.Y)).R }
	initial := border()
	if err := ui.Focus("查找"); err != nil {
		t.Fatal(err)
	}
	first := border()
	ui.Type("视频")
	second := border()
	if r, _ := ui.Find("查找"); r != field || value.Peek() != "视频" || initial == first || first == second {
		t.Fatalf("focus changed %v to %v, input %q, border %d -> %d -> %d", field, r, value.Peek(), initial, first, second)
	}
	if err := ui.Focus("返回"); err != nil {
		t.Fatal(err)
	}
	ui.Advance(150 * time.Millisecond)
	if border() != initial || !ui.Focused("返回") {
		t.Fatal("stale search highlight or focus")
	}
}

func TestButtonMotionRetargetsWithoutDelayingAction(t *testing.T) {
	var calls int
	ui := gui.NewTester(func() {
		gui.Box().Style(style.Size(style.Fill), style.Background(style.Hex("#000000"))).Children(func() {
			basic.Action(basic.MediaIcon).Label("播放").OnClick(func() { calls++ })
		})
	}, 100, 60)
	defer ui.Close()
	button, ok := ui.Find("播放")
	if !ok {
		t.Fatal("missing button")
	}
	point := button.Center()
	level := func() uint8 { return ui.Image().RGBAAt(int(point.X), int(point.Y)).R }
	ui.MoveTo(point)
	mid := level()
	ui.Advance(120 * time.Millisecond)
	hover := level()
	ui.Press(point, 0)
	down := level()
	ui.Advance(64 * time.Millisecond)
	pressed := level()
	if mid == 0 || mid >= hover || hover >= down || down >= pressed || ui.Animating() {
		t.Fatalf("hover %d -> %d, press %d -> %d", mid, hover, down, pressed)
	}
	ui.Release(point)
	if v := level(); calls != 1 || v <= hover || v >= pressed {
		t.Fatalf("release at %d with %d calls", v, calls)
	}
	for range 100 {
		ui.Press(point, 0)
		ui.Release(point)
	}
	ui.MoveTo(gui.Point{X: 80, Y: 40})
	ui.Advance(200 * time.Millisecond)
	if calls != 101 || level() != 0 || ui.Animating() || ui.FrameRequested() {
		t.Fatalf("after repeated presses: %d calls, level %d, animating %t", calls, level(), ui.Animating())
	}
}

func TestToastReversesAndUsesLatestAction(t *testing.T) {
	var c *gui.Context
	ui := gui.NewTester(func() {
		c = gui.Current()
		gui.Box().Style(style.Size(style.Fill), style.Background(style.Hex("#000000")))
		basic.ToastViewport(func() float32 { return 16 }, nil)
	}, 320, 160)
	defer ui.Close()
	ui.SetDark(false)
	ui.SetPreferences(gui.Preferences{ReduceTransparency: true, ReduceMotion: true})
	var calls int
	show := func(action int) {
		c.AddToast(gui.Toast{ID: "error", Title: "读取失败", Action: "重试", OnAction: func() { calls += action }})
		ui.Frame()
	}
	show(1)
	ui.Advance(200 * time.Millisecond)
	button, ok := ui.Find("重试")
	if !ok {
		t.Fatal("missing action")
	}
	// Sample the opaque surface between the title and the action.
	level := func() uint8 { return ui.Image().RGBAAt(int(button.X)-5, int(button.Center().Y)).R }
	full := level()
	for _, frames := range []int{1, 3, 5} {
		c.CloseToast("error")
		for range frames {
			ui.Frame()
		}
		if _, ok := ui.AccessNamed("重试"); ok {
			t.Fatal("departing toast still accessible")
		}
		before := level()
		show(10)
		if after := level(); before >= full || before == 0 || after < before || after == full && frames > 1 {
			t.Errorf("reopen after %d frames: %d -> %d (full %d)", frames, before, after, full)
		}
		ui.Advance(200 * time.Millisecond)
	}
	show(100)
	ui.ClickAt(button.Center())
	ui.ClickAt(button.Center())
	if calls != 100 {
		t.Fatalf("got actions %d, want latest once", calls)
	}
}

func TestToastMotionPreferenceAndDismissal(t *testing.T) {
	var c *gui.Context
	ui := gui.NewTester(func() {
		c = gui.Current()
		basic.ToastViewport(func() float32 { return 16 }, nil)
	}, 320, 160)
	defer ui.Close()
	show := func() {
		c.AddToast(gui.Toast{ID: "error", Title: "读取失败", Action: "重试", Timeout: time.Second})
		ui.Frame()
	}
	position := func() gui.Rect {
		r, ok := ui.Find("重试")
		if !ok || !ui.HasText("读取失败") {
			t.Fatal("missing feedback")
		}
		return r
	}
	ui.SetReduceMotion(true)
	show()
	start := position()
	ui.Advance(200 * time.Millisecond)
	if position() != start {
		t.Fatal("toast moved under reduced motion")
	}
	ui.MoveTo(start.Center())
	ui.Advance(2 * time.Second)
	position()
	ui.MoveTo(gui.Point{X: 140, Y: 12})
	ui.Advance(2 * time.Second)
	if ui.HasText("读取失败") {
		t.Fatal("timer failed to resume outside the toast")
	}
	ui.SetReduceMotion(false)
	show()
	if position().Y <= start.Y {
		t.Fatal("toast lift did not resume")
	}
	ui.SetReduceMotion(true)
	ui.Frame()
	if position() != start {
		t.Fatal("lift continued after reducing motion")
	}
	if err := ui.Focus("重试"); err != nil {
		t.Fatal(err)
	}
	ui.Key(0, gui.KeyEscape)
	ui.Key(0, gui.KeyEscape)
	ui.Advance(200 * time.Millisecond)
	if ui.HasText("读取失败") || ui.Focused("重试") || ui.Animating() || ui.FrameRequested() {
		t.Fatal("dismissal left a visible or active toast")
	}
}

func TestToastStackKeepsOrderAndRevealsWaitingEntry(t *testing.T) {
	var c *gui.Context
	ui := gui.NewTester(func() {
		c = gui.Current()
		basic.ToastViewport(func() float32 { return 16 }, nil)
	}, 420, 320)
	defer ui.Close()
	show := func(id, title string) {
		c.AddToast(gui.Toast{ID: id, Title: title})
		ui.Frame()
	}
	check := func(titles ...string) {
		t.Helper()
		var bottom float32
		for _, title := range titles {
			r, ok := ui.Find(title)
			if !ok || r.Y < bottom {
				t.Fatalf("expected %v from top to bottom, got %v", titles, ui.Texts())
			}
			bottom = r.Y + r.H
		}
	}
	show("a", "A")
	show("b", "B")
	show("a", "updated")
	check("updated", "B")
	show("c", "C")
	show("d", "D")
	check("B", "C", "D")
	c.CloseToast("d")
	ui.Frame()
	check("updated", "B", "C")
	if ui.HasText("D") || ui.Animating() {
		t.Fatal("departing row can obscure the next action")
	}
}

func TestToastFocusSurvivesStackChanges(t *testing.T) {
	var c *gui.Context
	ui := gui.NewTester(func() {
		c = gui.Current()
		basic.Button("返回", basic.SecondaryAction)
		basic.ToastViewport(func() float32 { return 16 }, nil)
	}, 420, 320)
	defer ui.Close()
	c.AddToast(gui.Toast{ID: "a", Title: "读取失败", Action: "重试", Timeout: time.Second})
	ui.Frame()
	if err := ui.Focus("重试"); err != nil {
		t.Fatal(err)
	}
	c.AddToast(gui.Toast{ID: "b", Title: "已复制"})
	ui.Advance(2 * time.Second)
	if !ui.Focused("重试") {
		t.Fatal("new message took focus from an existing action")
	}
	c.CloseToast("b")
	ui.Frame()
	if !ui.Focused("重试") {
		t.Fatal("removing a neighbor lost focus")
	}
	if err := ui.Focus("返回"); err != nil {
		t.Fatal(err)
	}
	ui.Advance(2 * time.Second)
	if ui.HasText("读取失败") || !ui.Focused("返回") {
		t.Fatal("toast timer or focus did not recover after blur")
	}
}
