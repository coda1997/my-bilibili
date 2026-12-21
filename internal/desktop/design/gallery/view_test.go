package gallery

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
)

func TestGallery(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height float32
	}{{"regular", 1120, 760}, {"compact", 800, 600}} {
		t.Run(size.name, func(t *testing.T) {
			ui := gui.NewTester(Render, size.width, size.height)
			defer ui.Close()
			ui.SetScale(2)
			for _, appearance := range []struct {
				name  string
				dark  bool
				prefs gui.Preferences
			}{
				{"light", false, gui.Preferences{}}, {"dark", true, gui.Preferences{}},
				{"opaque", false, gui.Preferences{ReduceTransparency: true}},
				{"contrast", true, gui.Preferences{HighContrast: true, ReduceMotion: true}},
			} {
				ui.SetDark(appearance.dark)
				ui.SetPreferences(appearance.prefs)
				ui.Advance(300 * time.Millisecond)
				button, ok := ui.Find("刷新")
				if !ok || button.W != 32 || button.H != 32 {
					t.Fatalf("refresh hit area %v", button)
				}
				for _, name := range []string{"音量", "画质", "搜索视频", "显示提示"} {
					r, ok := ui.Find(name)
					if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > size.width {
						t.Fatalf("%s outside %s: %v", name, appearance.name, r)
					}
				}
				img := ui.Image()
				if dir := os.Getenv("BILI_GALLERY_DIR"); dir != "" {
					file, err := os.Create(filepath.Join(dir, size.name+"-"+appearance.name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(file, img)
					closeErr := file.Close()
					if err != nil {
						t.Fatal(err)
					}
					if closeErr != nil {
						t.Fatal(closeErr)
					}
				}
			}
			click := func(name string) {
				t.Helper()
				if err := ui.Click(name); err != nil {
					t.Fatal(err)
				}
				ui.Frame()
			}
			click("确认")
			click("启用操作")
			if button, ok := ui.AccessNamed("确认"); !ok || !button.Disabled {
				t.Fatal("switch did not disable action")
			}
			click("画质")
			if !ui.HasText("1080P") {
				t.Fatal("menu missing")
			}
			ui.Key(0, gui.KeyEscape)
			ui.Frame()
			if ui.HasText("1080P") {
				t.Fatal("menu remained open")
			}
			click("控制栏")
			if _, ok := ui.AccessNamed("画质"); ok {
				t.Fatal("hidden quality control still available")
			}
			click("控制栏")
			click("画质")
			if !ui.HasText("1080P") {
				t.Fatal("quality control unavailable during reveal")
			}
			ui.Key(0, gui.KeyEscape)
			click("对话框")
			click("关闭")
			click("显示提示")
			click("重试")
			if !ui.HasText("已重试") {
				t.Fatal("toast action missing")
			}
		})
	}
}
