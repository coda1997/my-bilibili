package video

import (
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

func TestCompactCreatorAndViewCountHaveSeparateTargets(t *testing.T) {
	for _, width := range []float32{290, 720} {
		item := catalog.Summary{Title: "视频标题", Creator: "名字很长很长的测试作者", CreatorID: 42, Views: 120000}
		var videos, authors int
		ui := gui.NewTester(func() {
			button, _ := Compact(nil, item, width, false, func(id int64) error {
				if id != item.CreatorID {
					t.Fatalf("wrong creator %d", id)
				}
				authors++
				return nil
			})
			button.OnClick(func() { videos++ })
		}, width, 160)
		t.Cleanup(ui.Close)
		author, ok := ui.Find("查看" + item.Creator + "的投稿")
		views, found := ui.Find("· 12.0万 播放")
		if !ok || !found || author.X+author.W > views.X || views.X+views.W > width+1 {
			t.Fatalf("width %v: author %v and views %v must fit separately", width, author, views)
		}
		ui.ClickAt(author.Center())
		if authors != 1 || videos != 0 {
			t.Fatalf("author click: authors %d videos %d", authors, videos)
		}
		ui.ClickAt(views.Center())
		if authors != 1 || videos != 1 {
			t.Fatalf("views click: authors %d videos %d", authors, videos)
		}
	}
}
