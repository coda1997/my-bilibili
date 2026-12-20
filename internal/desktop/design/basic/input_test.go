package basic_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func TestLongSearchLinkStaysBetweenButtons(t *testing.T) {
	value := gui.NewSignal("")
	ui := gui.NewTester(func() {
		basic.SearchField(value, basic.SearchOptions{
			Key: "query", Label: "查找", Width: func(bool) float32 { return 184 },
			Disabled: func() bool { return false }, Suggestions: func(string) []string { return nil },
			Submit: func() {},
		})
	}, 320, 160)
	defer ui.Close()
	if err := ui.Focus("查找"); err != nil {
		t.Fatal(err)
	}
	link := "www.bilibili.com/video/BV0000000001?p=2&source=" + strings.Repeat("x", 80)
	ui.Type(link)
	left, hasLeft := ui.Find("搜索")
	field, hasField := ui.Find("查找")
	right, hasRight := ui.Find("清除输入")
	if !hasLeft || !hasField || !hasRight || value.Peek() != link {
		t.Fatal("missing search controls or truncated link")
	}
	if field.W <= 0 || field.X < left.X+left.W || field.X+field.W > right.X {
		t.Fatalf("scrolling editor %v must fit between %v and %v", field, left, right)
	}
}

func TestSearchWaitsForIMECommit(t *testing.T) {
	value := gui.NewSignal("")
	var submitted []string
	ui := gui.NewTester(func() {
		basic.SearchField(value, basic.SearchOptions{
			Key: "query", Label: "查找", Width: func(bool) float32 { return 240 },
			Disabled: func() bool { return false }, Suggestions: func(string) []string { return []string{"音乐", "动画"} },
			Submit: func() { submitted = append(submitted, value.Peek()) },
		})
	}, 360, 240)
	defer ui.Close()
	if err := ui.Focus("查找"); err != nil {
		t.Fatal(err)
	}
	ui.Compose("yin", 3)
	ui.Key(0, gui.KeyEnter)
	if value.Peek() != "" || len(submitted) != 0 {
		t.Fatalf("premature submission %v", submitted)
	}
	ui.Type("音")
	ui.Key(0, gui.KeyEnter)
	if len(submitted) != 1 || submitted[0] != "音" {
		t.Fatalf("submitted %v", submitted)
	}
	if err := ui.Click("清除输入"); err != nil {
		t.Fatal(err)
	}
	if value.Peek() != "" || !ui.Focused("查找") {
		t.Fatal("clear did not restore the editor")
	}
}

func TestPopupDismissesOnFirstEscapeAfterTextInput(t *testing.T) {
	open := gui.NewSignal(false)
	value := gui.NewSignal("视频链接")
	ui := gui.NewTester(func() {
		input := basic.TextField(value, "查找")
		input.OnTextKey(func(k gui.TextKey) bool { return k.Key == gui.KeyEscape })
		trigger := basic.MediaButton("parts", func() string { return "分集" }).Label("分集")
		basic.Popover(trigger, open, basic.PopupOptions{Media: true, Menu: true}, func() {
			basic.Text("第一集")
		})
	}, 320, 240)
	defer ui.Close()
	if err := ui.Focus("查找"); err != nil {
		t.Fatal(err)
	}
	// An accessibility press opens the panel without a pointer focus change.
	open.Set(true)
	ui.Frame()
	if !ui.HasText("第一集") {
		t.Fatal("missing parts menu")
	}
	ui.Key(0, gui.KeyEscape)
	ui.Frame()
	if open.Peek() || !ui.Focused("分集") {
		t.Fatal("Escape should dismiss the panel and leave focus on its trigger")
	}
}

func TestSliderDirectionAndSteps(t *testing.T) {
	for _, direction := range []gui.Direction{gui.LeftToRight, gui.RightToLeft} {
		value := gui.NewSignal(.5)
		ui := gui.NewTester(func() { basic.Slider(value, 0, 1, .05).Style(style.Width(200)).Label("音量") }, 250, 80)
		t.Cleanup(ui.Close)
		ui.SetDirection(direction)
		ui.Frame()
		rail, ok := ui.Find("音量")
		if !ok {
			t.Fatal("slider missing")
		}
		for _, fraction := range []float32{0, .5, 1} {
			position := fraction
			if direction == gui.RightToLeft {
				position = 1 - fraction
			}
			ui.ClickAt(gui.Point{X: rail.X + 10 + position*(rail.W-20), Y: rail.Y + rail.H/2})
			if value.Peek() != float64(fraction) {
				t.Fatalf("direction %v, click %v got %v", direction, position, value.Peek())
			}
		}
		if err := ui.Focus("音量"); err != nil {
			t.Fatal(err)
		}
		ui.Key(0, gui.KeyPageDown)
		if value.Peek() != .9 {
			t.Fatalf("page down %v", value.Peek())
		}
	}
}
