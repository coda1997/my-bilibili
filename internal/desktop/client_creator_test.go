package desktop

import (
	"strings"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

func TestCreatorFromFeedAndSearchRestoresSource(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.client.OpenCreator = func(mid int64) error {
		h.client.ShowCreator(mid, nil)
		h.client.SetCreator(h.client.ActiveCreator(), browse.CreatorState{
			Profile: catalog.CreatorProfile{MID: mid, Name: strings.Repeat("很长的名字", 12), Sign: strings.Repeat("简介", 150)},
			Page:    &catalog.Page{Number: 1}, Covers: shellCovers{},
		})
		return nil
	}
	cards := liveGridCards(1)
	for i := range cards {
		cards[i].CreatorID = 99
	}
	cards[2].Creator = "第三位作者"
	h.client.SetRecommendations(cards, shellCovers{}, h.client.Catalog.Open)
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 260)
	h.ui.Frame()
	before := h.client.feed.Offset()
	h.ui.ClickAt(rect(t, h.harness, "第三位作者").Center())
	h.ui.Frame()
	if before == 0 || h.client.ActiveCreator() == nil || !h.ui.HasText("这位 UP 主还没有投稿") {
		t.Fatal("missing creator from scrolled feed", before, h.client.tab, h.ui.Texts())
	}
	if !controlFitsVideo(rect(t, h.harness, "登录后关注"), rect(t, h.harness, "UP 主资料")) {
		t.Fatal("long profile displaced the follow action")
	}
	h.ui.Key(0, gui.KeyBack)
	h.ui.Frame()
	if !h.client.RecommendationsVisible() || h.client.feed.Offset() != before {
		t.Fatal("lost feed viewport", before, h.client.feed.Offset())
	}
	h.search.state.Results[0].CreatorID = 42
	h.search.state.Query = "测试"
	click(t, h.harness, "视频搜索")
	click(t, h.harness, "查看测试作者的投稿")
	if v := h.client.ActiveCreator(); v == nil || v.MID != 42 {
		t.Fatal("search creator missing")
	}
	click(t, h.harness, "返回")
	if !h.ui.HasText("搜索结果") || !h.ui.HasText("「测试」") || len(h.opened) > 0 {
		t.Fatal("creator click lost search or opened playback", h.ui.Texts())
	}
}

func TestCreatorLimitAndAccountReset(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	h.client.ShowCreator(9, nil)
	visit := h.client.ActiveCreator()
	s := browse.CreatorState{
		Profile:  catalog.CreatorProfile{MID: 9, Name: "作者", Followed: true},
		Page:     &catalog.Page{Number: catalog.CreatorMaxPages, TotalPages: 100, Videos: liveGridCards(1)[:1]},
		SignedIn: true, Covers: shellCovers{},
	}
	h.client.SetCreator(visit, s)
	h.ui.Frame()
	if !h.ui.HasText("已达到列表上限") || h.ui.HasText("加载更多") {
		t.Fatal(h.ui.Texts())
	}
	h.client.SetScope(2)
	h.client.SetCreator(visit, s)
	h.ui.Frame()
	if h.client.ActiveCreator() != nil || h.ui.HasText("UP 主空间") || h.ui.HasText("已关注") {
		t.Fatal("retired creator survived account switch")
	}
}
