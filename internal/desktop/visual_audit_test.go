package desktop

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/design/gallery"
	"my-bilibili/internal/desktop/format"
	"my-bilibili/internal/desktop/pages/browse"
	playerview "my-bilibili/internal/desktop/pages/player"
)

func visualCards() []catalog.Summary {
	cards := liveGridCards(1)[:4]
	for i := range cards {
		// Keep ink at both ends even when the host has no CJK glyphs.
		cards[i].Title = "Video " + cards[i].Title
		cards[i].Creator = fmt.Sprintf("UP 作者 %02d", i+1)
	}
	return cards
}

func visualCardLabel(card catalog.Summary) string {
	return fmt.Sprintf("%s · %s · %s", card.Title, card.Creator, format.Clock(card.Duration))
}

func visualFixture(t *testing.T, page string, size image.Point) *gui.Tester {
	t.Helper()
	if page == "gallery" {
		ui := gui.NewTester(gallery.Render, float32(size.X), float32(size.Y))
		t.Cleanup(ui.Close)
		return ui
	}
	c := newClientHarness(t, size.X, size.Y)
	if page == "player" || page == "comments" {
		c.ui.Close()
		c.client.SaveAction = func(*SaveTarget, *SaveStatus, int64) error { t.Fatal("paint submitted a save"); return nil }
		c.player.Current.Video.ID = "BV0123456789"
		c.player.Current.Video.Stats = catalog.EngagementStats{
			Likes: catalog.Count{Value: 12700, Known: true}, Coins: catalog.Count{Value: 302, Known: true}, Favorites: catalog.Count{Value: 89, Known: true},
		}
		c.view.Engage = func(catalog.EngagementChange) error { t.Fatal("paint submitted a change"); return nil }
		c.view.Engagement = playerview.EngagementState{Verified: true, Relation: catalog.Relation{Liked: true, Coins: 1}}
		c.ui = gui.NewTester(func() { c.client.Render(func() ClientStatus { return c.status }) }, float32(size.X), float32(size.Y))
	}
	t.Cleanup(c.ui.Close)
	c.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	c.search.state.Query = "旅行"
	c.search.state.Results = visualCards()[:1]
	c.search.state.Results[0].AvatarID = "synthetic-avatar"
	c.client.SetRecommendationFeed(1, catalog.RecommendationState{
		Phase: catalog.RecommendationReady, Videos: visualCards(),
	}, true, "", shellCovers{}, func(catalog.Entry) error { return nil }, func(uint64, uint64) error { return nil }, nil, nil)
	c.ui.Frame()
	switch page {
	case "browse":
		// The recommendation feed is the landing page.
	case "creator":
		c.status.AccountPhase = account.SignedIn
		c.status.Profile.Name = "Test UP 02"
		c.client.ShowCreator(9, nil)
		c.client.SetCreator(c.client.ActiveCreator(), browse.CreatorState{
			Profile:  catalog.CreatorProfile{MID: 9, Name: "UP 作者 01", Sign: "记录旅途中的风景与美食", Followers: 12345, Following: 32},
			Page:     &catalog.Page{Videos: visualCards()[:2], Number: 1, TotalPages: 1, TotalResults: 2},
			SignedIn: true, Covers: shellCovers{},
		})
		c.ui.Frame()
	case "catalog", "filtered", "creators":
		if page == "filtered" {
			c.search.state.Options = catalog.SearchOptions{Order: catalog.ByFavorites, Duration: 3, Category: 217}
			c.search.state.Results[0].Duration = 45 * time.Minute
		}
		if page == "creators" {
			c.search.state.Options = catalog.SearchOptions{Creators: true, Order: catalog.ByFans}
			c.search.state.Results = nil
			c.search.state.Creators = []catalog.Creator{{ID: 9000000000000001, Name: "旅行 Studio", AvatarID: "synthetic-avatar",
				Bio: "城市旅行与影像记录", Certification: "官方认证", Fans: 12000, Videos: 456}}
			c.client.OpenCreator = func(int64) error { t.Fatal("paint opened a creator"); return nil }
		}
		click(t, c.harness, "视频搜索")
		c.ui.Key(0, gui.KeyEscape)
	case "empty":
		c.search.state.Results = nil
		click(t, c.harness, "视频搜索")
		c.ui.Key(0, gui.KeyEscape)
	case "history":
		c.status.AccountPhase = account.SignedIn
		click(t, c.harness, "历史")
		page := &catalog.LibraryPage{}
		for _, card := range visualCards()[:3] {
			page.Videos = append(page.Videos, catalog.LibraryVideo{Summary: card, Position: 17 * time.Second})
		}
		c.client.SetLibrary(browse.State{Section: catalog.CloudHistory, Page: page, Covers: shellCovers{}})
	case "history-guest":
		click(t, c.harness, "历史")
	case "account":
		click(t, c.harness, "账号")
	case "signed-in":
		c.status.AccountPhase = account.SignedIn
		c.account.state = account.State{Phase: account.SignedIn, Stored: true}
		c.status.Profile.Name = "Test UP 01"
		click(t, c.harness, "账号")
	case "player":
		c.view.PictureInPicture = func() { t.Fatal("paint opened a floating window") }
		c.view.Panel = &playerview.WatchPanel{Result: &playerview.WatchResult{}}
		c.openPlayer(c.view)
	case "comments":
		c.view.Engagement.Relation.Favorite = true
		c.client.MarkSaved(c.client.scope, catalog.Favorites, c.player.Current.Video.ID, true)
		root := catalog.Comment{ID: 1, Author: "UP 作者 01", Message: "Hello 评论 01", Likes: 7, Liked: true}
		if size.X > 800 {
			root.ReplyCount = 3
			root.Replies = []catalog.Comment{{ID: 2, RootID: 1, ParentID: 1, Author: "Reader 02", Message: "Reply 回复 02"}}
		}
		c.view.Panel = commentPanel(true, root)
		c.openPlayer(c.view)
		if size.X == 800 {
			c.ui.Scroll(rect(t, c.harness, "测试视频").Center(), 0, 480)
			c.ui.Frame()
		}
	default:
		t.Fatalf("unknown visual fixture %q", page)
	}
	c.ui.MoveTo(gui.Point{}) // Keep hover effects and delayed tooltips out of the snapshots.
	return c.ui
}

// Set BILI_UI_SNAPSHOT_DIR to an absolute directory to inspect every audited frame.
func TestVisualLayout(t *testing.T) {
	dir := os.Getenv("BILI_UI_SNAPSHOT_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []image.Point{{800, 600}, {1120, 760}, {1440, 900}} {
		for _, page := range []string{"browse", "creator", "catalog", "filtered", "creators", "empty", "history", "history-guest", "account", "signed-in", "player", "comments", "gallery"} {
			name := fmt.Sprintf("%s-%dx%d", page, size.X, size.Y)
			t.Run(name, func(t *testing.T) {
				ui := visualFixture(t, page, size)
				means := map[string]float64{}
				for _, mode := range []struct {
					name  string
					dark  bool
					prefs gui.Preferences
				}{
					{"light", false, gui.Preferences{}},
					{"dark", true, gui.Preferences{}},
					{"opaque", false, gui.Preferences{ReduceTransparency: true}},
					{"high-contrast", true, gui.Preferences{HighContrast: true}},
				} {
					t.Run(mode.name, func(t *testing.T) {
						ui.SetDark(mode.dark)
						ui.SetPreferences(mode.prefs)
						ui.Advance(300 * time.Millisecond)
						img := ui.Image()
						if dir != "" {
							writeSnapshot(t, filepath.Join(dir, name+"-"+mode.name+".png"), img)
						}
						checkVisualLayout(t, ui, page, size, img)
						means[mode.name] = frameLuma(t, img, size)
						if page == "gallery" {
							checkGalleryMaterial(t, ui, img, mode.prefs)
						}
					})
				}
				if len(means) == 4 && min(means["light"], means["opaque"])-max(means["dark"], means["high-contrast"]) < 40 {
					t.Errorf("insufficient light/dark separation (0–255): %v", means)
				}
			})
		}
	}
}

func TestBrowseFooterClearance(t *testing.T) {
	ui := visualFixture(t, "browse", image.Pt(800, 600))
	footer, ok := ui.Find("已显示全部视频")
	// Leave room for a 20pt line even on hosts with shorter font metrics.
	if !ok || footer.Y+max(footer.H, 20) > 600-4 {
		t.Fatalf("insufficient clearance below the browse footer: %v", footer)
	}
}

func checkVisualLayout(t *testing.T, ui *gui.Tester, page string, size image.Point, img *image.RGBA) {
	if page == "comments" {
		checkReaction(t, ui, img, "已赞 7", "7", true)
		checkReaction(t, ui, img, "回复", "", false)
	}
	if page == "comments" && size.X == 800 {
		// The outer scroll intentionally moves the video description offscreen.
		checkVisualLandmarks(t, ui, page, size)
		return
	}
	if err := auditLeaves(ui, size); err != nil {
		t.Error(err)
	}
	checkVisualLandmarks(t, ui, page, size)
	switch page {
	case "comments":
		checkReaction(t, ui, img, "收藏 · 89 · 测试视频", "89", true)
	case "player":
		checkReaction(t, ui, img, "已点赞 · 1.3万", "1.3万", true)
		checkReaction(t, ui, img, "已投 1 枚 · 302", "302", true)
		checkReaction(t, ui, img, "一键三连", "", false)
		checkReaction(t, ui, img, "复制视频链接", "", false)
		checkReaction(t, ui, img, "收藏 · 89 · 测试视频", "89", false)
		if ui.HasExactText("收藏 · 89") || ui.HasExactText("收藏 · 测试视频") {
			t.Error("player shows a separate favorite count or duplicate action")
		}
	case "browse":
		for _, card := range visualCards() {
			if err := auditCardText(ui, img, visualCardLabel(card), card); err != nil {
				t.Error(err)
			}
		}
	case "catalog":
		if err := auditCardText(ui, img, "播放视频", visualCards()[0]); err != nil {
			t.Error(err)
		}
	}
}

func checkReaction(t *testing.T, ui *gui.Tester, img *image.RGBA, label, count string, selected bool) {
	t.Helper()
	button, ok := ui.AccessByRole(gui.RoleButton, label)
	if !ok || button.Offscreen || button.Selected != selected {
		t.Errorf("missing or incorrect reaction %q: %+v", label, button)
		return
	}
	r := button.Bounds
	if count != "" {
		number, found := ui.Find(count)
		visible := number.Intersect(r)
		if !found || number.W-visible.W > .01 || number.H-visible.H > .01 || textInk(img, number).Empty() {
			t.Errorf("%q missing or clipped count %q: %v in %v", label, count, number, r)
			return
		}
		r.W = number.X - r.X
	} else if r.W > r.H+8 {
		t.Errorf("%q should be icon-only: %v", label, r)
	}
	// Exclude the pill's rounded corners and the adjacent count.
	icon := gui.Rect{X: r.X + 6, Y: r.Y + 6, W: r.W - 12, H: r.H - 12}
	if ink := textInk(img, icon); ink.Dx() < 10 || ink.Dy() < 8 {
		t.Errorf("%q missing or clipped icon: %v in %v", label, ink, icon)
	}
}

func auditLeaves(ui *gui.Tester, size image.Point) error {
	// Fixtures fit without scrolling. Only compare leaves: containers such as
	// the result list and the video surface intentionally enclose controls.
	var leaves []gui.AccessInfo
	var problems []error
	nodes := ui.AccessAll()
	// Access and AccessAll walk the same frame in tree order. The former
	// gives the full box and the latter the part left after ancestor clips.
	full := ui.Access().Nodes
	if len(nodes) != len(full) {
		return fmt.Errorf("access tree changed during audit: %d vs %d nodes", len(nodes), len(full))
	}
	for i, a := range nodes {
		if full[i].Role != a.Role || full[i].Label != a.Name {
			return fmt.Errorf("access node %d changed during audit: %q vs %q", i, full[i].Label, a.Name)
		}
		switch a.Role {
		case gui.RoleText:
			if a.Name == "" {
				continue
			}
		case gui.RoleButton, gui.RoleTab, gui.RoleMenuButton, gui.RoleSlider, gui.RoleComboBox, gui.RoleTextField, gui.RoleSwitch, gui.RoleCheckBox:
			if a.Bounds.W < 28 || a.Bounds.H < 28 {
				problems = append(problems, fmt.Errorf("%q hit target below 28×28: %v", a.Name, a.Bounds))
			}
		default:
			continue
		}
		r := a.Bounds
		if a.Offscreen || !(r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= float32(size.X) && r.Y+r.H <= float32(size.Y)) {
			problems = append(problems, fmt.Errorf("%q missing or outside %v: %v", a.Name, size, r))
		}
		// Allow fractional DIP rounding in grids.
		box := full[i].Bounds
		if float32(box.W)-r.W > .01 || float32(box.H)-r.H > .01 {
			problems = append(problems, fmt.Errorf("%q clipped: %v visible %v", a.Name, box, r))
		}
		for _, other := range leaves {
			if overlap := a.Bounds.Intersect(other.Bounds); overlap.W > .01 && overlap.H > .01 {
				problems = append(problems, fmt.Errorf("%q %v overlaps %q %v", a.Name, r, other.Name, other.Bounds))
			}
		}
		leaves = append(leaves, a)
	}
	return errors.Join(problems...)
}

func checkVisualLandmarks(t *testing.T, ui *gui.Tester, page string, size image.Point) {
	require := func(names ...string) {
		t.Helper()
		for _, name := range names {
			if a, ok := ui.AccessNamed(name); !ok || a.Offscreen || a.Bounds.Empty() {
				t.Errorf("missing visible %q", name)
			}
		}
	}
	if page != "gallery" {
		require("切换侧栏", toolbarLabel, "搜索", "历史", "账号")
		if page != "player" && page != "comments" {
			require("推荐", "视频搜索", "关注动态", "稍后再看", "我的收藏")
		}
	}
	switch page {
	case "creator":
		require("返回", "UP 主空间", "UP 主资料", "UP 作者 01", "记录旅途中的风景与美食", "粉丝 1.2万   关注 32   投稿 2", "关注", "UP 主投稿列表", visualCardLabel(visualCards()[0]))
	case "browse":
		require("为你推荐", "网格视图", "列表视图", "换一换")
		if size.X == 800 {
			require("全部时长")
		} else {
			require("全部", "10 分钟内", "10–30 分钟", "30 分钟以上")
		}
	case "catalog":
		require("搜索视频、UP 主与直播", "「旅行」", "视频", "UP 主", "直播间", "全部时长", "全部分区", "综合排序", "播放视频", "加载下一页")
		if size.X > 800 {
			require("最多播放", "最新发布", "最多弹幕", "最多收藏")
		}
	case "filtered":
		require("视频", "UP 主", "最多收藏", "30–60 分钟", "动物圈", "清除筛选", "播放视频")
	case "creators":
		require("视频", "UP 主", "默认排序", "粉丝数", "等级", "从高到低", "查看旅行 Studio的投稿")
		card, _ := ui.Find("查看旅行 Studio的投稿")
		var boxes []gui.Rect
		for _, label := range []string{"Synthetic avatar", "官方认证", "城市旅行与影像记录", "1.2万 粉丝 · 456 投稿 · UID 9000000000000001"} {
			box, ok := ui.Find(label)
			if !ok || !controlFitsVideo(box, card) {
				t.Errorf("creator field %q outside card %v: %v", label, card, box)
			}
			for _, other := range boxes {
				if !box.Intersect(other).Empty() {
					t.Errorf("creator field %q overlaps %v", label, other)
				}
			}
			boxes = append(boxes, box)
		}
	case "empty":
		require("「旅行」", "没有找到相关视频。", "修改关键词")
	case "history":
		require("历史记录", "记录中 · 暂停", "清空历史", "B 站历史列表", "刷新")
		if row, ok := ui.AccessNamed(visualCardLabel(visualCards()[0])); !ok || row.Description != "继续播放 · 00:17 / 00:30" {
			t.Errorf("missing cloud progress in accessible description: %q", row.Description)
		}
	case "history-guest":
		require("历史记录", "登录后查看B 站历史", "前往登录")
	case "account":
		require("我的账号", "登录哔哩哔哩", "开始扫码登录", "关闭面板")
	case "signed-in":
		require("Test UP 01", "登录已保存", "完成", "退出登录…")
	case "comments":
		names := []string{"相关推荐", "评论", "热门", "最新", "写评论", "发送", "UP 作者 01", "Hello 评论 01", "已赞 7", "回复"}
		if size.X > 800 {
			names = append(names, "展开 3 条回复", "Reader 02", "Reply 回复 02")
		}
		require(names...)
		var boxes []gui.Rect
		for _, name := range names {
			a, ok := ui.AccessNamed(name)
			box, found := ui.Find(name)
			if !ok || !found || box.W-a.Bounds.W > .01 || box.H-a.Bounds.H > .01 ||
				a.Role != gui.RoleText && (a.Bounds.W < 28 || a.Bounds.H < 28) {
				t.Errorf("missing, small or clipped %q: %v visible %v", name, box, a.Bounds)
			}
			for _, other := range boxes {
				if overlap := other.Intersect(a.Bounds); overlap.W > .01 && overlap.H > .01 {
					t.Errorf("%q overlaps another comment element: %v", name, overlap)
				}
			}
			boxes = append(boxes, a.Bounds)
		}
	case "player":
		require("返回", "视频画面", "测试视频", "00:01 / 00:10", "分集", "相关推荐", "评论")
		require("稍后再看 · 测试视频")
		picture, _ := ui.Find("视频画面")
		for _, label := range []string{"播放进度", "播放", "下一集", "播放速度", "播放模式", "切换弹幕", "弹幕设置", "画质", "静音", "音量", "剧场模式", "全屏"} {
			control, ok := ui.AccessNamed(label)
			r := control.Bounds
			if !ok || !controlFitsVideo(r, picture) {
				t.Errorf("%q %v missing or outside picture %v", label, r, picture)
			}
		}
	case "gallery":
		require("组件预览", "按钮与选择", "确认", "取消", "删除", "刷新", "网格", "列表", "启用操作", "自动播放", "标题", "搜索视频", "音量", "画质", "控制栏", "更多", "对话框", "显示提示")
	}
}

func frameLuma(t *testing.T, img *image.RGBA, size image.Point) float64 {
	if img.Bounds().Size() != size {
		t.Fatalf("frame size %v, want %v", img.Bounds(), size)
	}
	var sum, squares, count float64
	for y := 0; y < size.Y; y += 4 {
		for x := 0; x < size.X; x += 4 {
			c := img.RGBAAt(x, y)
			luma := float64(299*int(c.R)+587*int(c.G)+114*int(c.B)) / 1000
			sum += luma
			squares += luma * luma
			count++
		}
	}
	mean := sum / count
	variance := squares/count - mean*mean
	// Require a standard deviation of at least 5 levels on a 0–255 scale.
	if variance < 25 {
		t.Errorf("nearly blank frame: luminance variance %.1f", variance)
	}
	return mean
}

func checkGalleryMaterial(t *testing.T, ui *gui.Tester, img *image.RGBA, prefs gui.Preferences) {
	// The gallery shows the volume slider over a horizontal gradient. Sample
	// the backing above the track and the unfilled track beyond the 65% thumb.
	r, ok := ui.Find("音量")
	if !ok {
		t.Fatal("missing gallery volume slider")
	}
	green := func(x, y float32) int {
		return int(img.RGBAAt(int(r.X+x*r.W), int(r.Y+y*r.H)).G)
	}
	right := green(.85, .2)
	gradient := right - green(.15, .2)
	if prefs.ReduceTransparency || prefs.HighContrast {
		if gradient < -5 || gradient > 5 {
			t.Errorf("opaque control bar still shows the gradient: delta %d", gradient)
		}
	} else if gradient < 15 {
		t.Errorf("translucent control bar lost the gradient: delta %d", gradient)
	}
	if contrast := green(.85, .5) - right; prefs.HighContrast && contrast < 110 {
		t.Errorf("high-contrast slider track too close to its backing: delta %d", contrast)
	}
}

func writeSnapshot(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
