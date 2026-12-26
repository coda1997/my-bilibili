//go:build e2e

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

func TestRecommendationSceneRealCompositionColdDemandRefreshAndEveryCardPlayBack(t *testing.T) {
	for _, scene := range []string{"recommendations", "recommendations-signed-in"} {
		t.Run(scene, func(t *testing.T) { checkRecommendationBatches(t, scene) })
	}
}

func TestRecommendationScrollAppendBackAndRefresh(t *testing.T) {
	c, backend, _ := syntheticCore(t, "recommendations", "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	wait := func(ready func() bool) {
		t.Helper()
		waitCore(t, c, func() bool { a.syncViews(); ui.Frame(); return ready() })
	}
	wait(func() bool { return ui.HasText("原创推荐视频 01") })
	grid, ok := ui.Find("推荐视频列表")
	if !ok {
		t.Fatal("missing feed")
	}
	ui.Scroll(grid.Center(), 0, 3000)
	wait(func() bool { return len(c.group.feed.State().Videos) == 24 })
	if !ui.HasText("原创推荐视频 12") || ui.HasText("原创推荐视频 01") || c.group.feed.Metrics().Calls != 2 {
		t.Fatal("append reset the scrolled viewport or fetched again")
	}
	data, err := json.Marshal(a.clientObservation())
	if o, parseErr := previewbundle.ParseClientObservation(data); err != nil || parseErr != nil || o.FeedCount != 24 {
		t.Fatal("appended observation", err, parseErr, o.FeedCount)
	}
	ui.Scroll(grid.Center(), 0, 3000)
	wait(func() bool { return ui.HasText("已显示全部视频") })
	const last = "原创推荐视频 24 · 测试 UP 主 · 00:30"
	before, ok := ui.Find(last)
	if !ok || len(c.group.feed.State().Videos) != 24 || c.group.feed.Metrics().Calls != 3 {
		t.Fatal("duplicate-only batch did not end the list")
	}
	if err := ui.Click(last); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Playing })
	if err := ui.Click("返回"); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return ui.Focused(last) })
	if after, found := ui.Find(last); !found || before != after || c.group.feed.Metrics().Calls != 3 {
		t.Fatal("return lost the appended card or loaded more", before, after)
	}
	if err := ui.Click("换一换"); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return ui.HasText("原创推荐视频 13") && len(c.group.feed.State().Videos) == 12 })
	if c.group.feed.Metrics().Calls != 4 || !ui.Focused("换一换") {
		t.Fatal("refresh did not replace and focus")
	}
}

func TestRecommendationCreatorPicturesInBothLayouts(t *testing.T) {
	c, backend, _ := syntheticCore(t, signedInRecommendations, "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 1120, 760)
	defer ui.Close()
	for _, layout := range []string{"网格视图", "列表视图"} {
		waitCore(t, c, func() bool {
			a.syncViews()
			ui.Frame()
			return ui.HasText("原创推荐视频 01")
		})
		if err := ui.Click(layout); err != nil {
			t.Fatal(err)
		}
		waitCore(t, c, func() bool {
			a.syncViews()
			ui.Frame()
			state := c.group.covers.State()
			return state.Cached > 0 && state.Pending == 0 && state.Active == 0
		})
		avatar, found := ui.Find("测试 UP 主的头像")
		if !found || avatar.W != 28 || avatar.H != 28 || !ui.HasText("视频封面") {
			t.Fatalf("%s missing creator picture or thumbnail: %v", layout, avatar)
		}
		pixel := ui.Image().RGBAAt(int(avatar.X+14), int(avatar.Y+14))
		if pixel.R != 255 || pixel.G != 187 || pixel.B != 72 {
			t.Fatalf("%s showed a different image in the first avatar: %v", layout, pixel)
		}
	}
	for _, step := range []struct {
		action, image string
	}{
		{"原创推荐视频 01 · 测试 UP 主 · 00:30", "测试作者的头像"},
		{"评论", "风铃的头像"},
	} {
		if err := ui.Click(step.action); err != nil {
			t.Fatal(err)
		}
		waitCore(t, c, func() bool {
			a.syncViews()
			ui.Frame()
			return ui.HasText(step.image)
		})
	}
}

func checkRecommendationBatches(t *testing.T, scene string) {
	c, backend, opener := syntheticCore(t, scene, "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	t.Cleanup(ui.Close)
	ui.Frame()
	waitCore(t, c, func() bool { return c.group.feed.State().Phase == catalog.RecommendationReady })
	a.syncViews()
	ui.Frame()
	scope, state := c.group.scope.State(), c.account.Snapshot()
	if scope != c.config.service.State() || scope.AccountEpoch != state.SessionEpoch || state.Unsaved || state.Busy || state.Error != account.None || c.config.metrics.search.snapshot().calls != 0 {
		t.Fatal("feed did not use the confirmed account's current scope in isolation")
	}
	if scene == "recommendations" {
		if state.Phase != account.SignedOut || state.Stored || state.Restored || scope.Authenticated || state.SessionEpoch != 0 {
			t.Fatal("scene is not isolated guest")
		}
	} else if state.Phase != account.SignedIn || !state.Stored || !state.Restored || !scope.Authenticated || state.SessionEpoch == 0 {
		t.Fatal("scene did not restore a verified synthetic account")
	}
	if _, ok := c.config.historyStore.(*browseHistory); !ok {
		t.Fatal("disk history used")
	}
	ids := slices.Clone(c.coverDemand)
	if len(ids) == 0 || len(ids) >= 12 {
		t.Fatal("cold load did not demand visible-only covers", ids)
	}
	waitCore(t, c, func() bool { return c.group.covers.State().Cached > 0 })
	if c.config.metrics.cover.snapshot().calls == 0 {
		t.Fatal("real public cover adapter not exercised")
	}
	for batch := 0; batch < 2; batch++ {
		state := c.group.feed.State()
		if len(state.Videos) != 12 {
			t.Fatal("batch size", len(state.Videos))
		}
		for i, card := range state.Videos {
			n := batch*12 + i + 1
			if card.ID != catalog.VideoID(syntheticBV(n)) || card.Title != fmt.Sprintf("原创推荐视频 %02d", n) || card.CoverID == "" {
				t.Fatal("batch order/mapping", card)
			}
			if err := c.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: string(card.ID)}); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool {
				return c.group.video != nil && !c.group.video.retiring && c.group.video.session.State().DetailPhase == app.DetailReady && c.group.video.session.State().Playback.State == playback.Playing
			})
			v := c.group.video
			if v.session.State().Video.ID != card.ID || v.session.State().PlaybackPart != catalog.PartID(fmt.Sprint(n*100+1)) || len(opener.inputs) == 0 {
				t.Fatal("wrong detail/local media")
			}
			a.syncViews()
			a.leave(v.navigation)
			a.syncViews()
			if !a.shell.RecommendationsVisible() || c.group.scope.State() != scope || c.group.feed.Metrics().Calls != uint64(batch+1) || !slices.Equal(c.group.feed.State().Videos, state.Videos) {
				t.Fatal("Play/Back reloaded or changed committed batch")
			}
		}
		if batch == 0 {
			ui.Frame()
			button, ok := ui.Find("换一换")
			if !ok {
				t.Fatal("missing refresh")
			}
			ui.ClickAt(gui.Point{X: button.X + 10, Y: button.Y + 10})
			waitCore(t, c, func() bool { return !c.group.feed.State().Refreshing && c.group.feed.Metrics().Calls == 2 })
			a.syncViews()
			ui.Frame()
		}
	}
	recording := c.config.newFeed(c.group.scope, c.group.catalog).(recordedRecommendationSource).recording
	if got := recording.snapshot(); !slices.Equal(got, []uint64{1, 2}) {
		t.Fatal("scene did not record actual ordered source admissions", got)
	}
	data, _ := json.Marshal(a.clientObservation())
	o, err := previewbundle.ParseClientObservation(data)
	if err != nil || o.FeedCalls != 2 || o.FeedPeak != 1 || o.FeedActive != 0 || o.FeedCount != 12 || o.FeedPhase != "ready" {
		t.Fatal("actual feed observation", o, err)
	}
	c.RequestClose(false)
	waitCore(t, c, func() bool { return c.closed })
	a.closed = true
	data, _ = json.Marshal(a.clientObservation())
	o, err = previewbundle.ParseClientObservation(data)
	if err != nil || o.FeedCalls != 2 || o.FeedPhase != "closed" || o.FeedActive != 0 {
		t.Fatal("closed feed observation", o, err)
	}
}

func TestRecommendationsSceneRejectsDiskHistoryAndDoesNotMutateSentinel(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("MY_BILIBILI_E2E_HISTORY_DIR", directory)
	for _, scene := range []string{"recommendations", "recommendations-signed-in"} {
		if _, err := composeClient("../../internal/fixture/assets", clientOptions{scenario: scene}); err != catalog.Invalid {
			t.Fatal(scene, "disk path accepted", err)
		}
	}
	files, err := os.ReadDir(directory)
	if err != nil || len(files) != 0 {
		t.Fatal("startup mutated rejected history directory")
	}
}

func TestRecommendationScenesRejectWrongAccountRequests(t *testing.T) {
	const (
		nav         = "https://api.bilibili.com/x/web-interface/nav"
		feed        = "https://api.bilibili.com/x/web-interface/wbi/index/top/feed/rcmd?ps=12&fresh_idx=1&fresh_idx_1h=1"
		detail      = "https://api.bilibili.com/x/web-interface/view?bvid=BV0000000013"
		playURL     = "https://api.bilibili.com/x/player/wbi/playurl?bvid=BV0000000013&cid=1301&qn=80&fnval=16&fnver=0"
		guestCookie = "buvid3=SYNTHETIC_GUEST_RECOMMENDATIONS"
	)
	for _, tc := range []struct{ scene, target, cookie string }{
		{"recommendations", nav, syntheticClientCookie},
		{"recommendations", feed, syntheticClientCookie},
		{"recommendations", detail, syntheticClientCookie},
		{"recommendations", playURL, syntheticClientCookie},
		{"recommendations", detail, guestCookie},
		{"recommendations", playURL, guestCookie},
		{"recommendations-signed-in", nav, ""},
		{"recommendations-signed-in", feed, ""},
		{"recommendations-signed-in", feed, guestCookie},
		{"recommendations-signed-in", detail, ""},
		{"recommendations-signed-in", playURL, ""},
		{"recommendations-signed-in", detail, guestCookie},
		{"recommendations-signed-in", playURL, guestCookie},
		{"recommendations-signed-in", "https://api.bilibili.com/x/frontend/finger/spi", ""},
		{"recommendations-signed-in", "https://www.bilibili.com/", ""},
	} {
		routes, err := newSyntheticClientRoutes(tc.scene, nil)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodGet, tc.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.cookie != "" {
			req.Header.Set("Cookie", tc.cookie)
		}
		if response, err := routes.RoundTrip(req); err != catalog.Invalid || response != nil {
			t.Errorf("%s accepted a mismatched request for %s", tc.scene, req.URL.Path)
		}
	}
}

func TestRecommendationSceneScrolledKeyboardRefreshOpenPlayAndReturn(t *testing.T) {
	for _, scene := range []string{"recommendations", "recommendations-signed-in"} {
		t.Run(scene, func(t *testing.T) { checkRecommendationNavigation(t, scene) })
	}
}

func waitRecommendationCover(t *testing.T, c *clientCore, ui *gui.Tester) {
	t.Helper()
	waitCore(t, c, func() bool {
		if c.group.covers == nil || c.group.covers.State().Cached == 0 {
			return false
		}
		ui.Frame()
		_, visible := ui.Find("推荐视频列表")
		covers := 0
		for _, label := range ui.Texts() {
			if label == "视频封面" {
				covers++
			}
		}
		return visible && len(c.coverDemand) > 0 && covers >= len(c.coverDemand) && !c.group.covers.Busy()
	})
}

func checkRecommendationNavigation(t *testing.T, scene string) {
	for _, width := range []int{800, 1120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			c, backend, _ := syntheticCore(t, scene, "")
			a := &clientApplication{core: c, backend: backend, interval: 500 * time.Millisecond}
			a.wireShell()
			a.syncViews()
			ui := gui.NewTester(a.testView, float32(width), 600)
			t.Cleanup(ui.Close)
			ui.Frame()
			waitCore(t, c, func() bool { return c.group.feed.State().Phase == catalog.RecommendationReady })
			a.syncViews()
			ui.Frame()
			waitRecommendationCover(t, c, ui)
			scope := c.group.scope.State()
			grid, ok := ui.Find("推荐视频列表")
			if !ok {
				t.Fatal("grid missing")
			}
			// Exercise replacement from a scrolled viewport before the last row.
			ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 180)
			ui.Frame()
			initialDemand := slices.Clone(c.coverDemand)
			// Replace the scrolled first batch, then activate the retained focus by keyboard.
			if err := ui.Click("换一换"); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool { return !c.group.feed.State().Refreshing && c.group.feed.Metrics().Calls == 2 })
			a.syncViews()
			ui.Frame()
			if !ui.Focused("换一换") || slices.Equal(initialDemand, c.coverDemand) || c.group.feed.State().Videos[0].ID != "BV0000000013" {
				t.Fatal("replacement order/viewport/focus")
			}
			waitRecommendationCover(t, c, ui)
			// A focused native button admits precisely one keyboard replacement.
			ui.Key(0, gui.KeyEnter)
			waitCore(t, c, func() bool { return !c.group.feed.State().Refreshing && c.group.feed.Metrics().Calls == 3 })
			a.syncViews()
			ui.Frame()
			grid, _ = ui.Find("推荐视频列表")
			ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 180)
			ui.Frame()
			demand := slices.Clone(c.coverDemand)
			waitCore(t, c, func() bool { ui.Frame(); return !c.group.covers.Busy() })
			var label string
			var before gui.Rect
			var selected int
			for n := 13; n <= 24; n++ {
				candidate := fmt.Sprintf("原创推荐视频 %02d · 测试 UP 主 · 00:30", n)
				if r, found := ui.Find(candidate); found && r.W > 0 && r.H > 0 && r.Y >= grid.Y && r.Y+r.H <= grid.Y+grid.H {
					label, before, selected = candidate, r, n
					break
				}
			}
			if label == "" {
				t.Fatal("no fully visible scrolled card")
			}
			if err := ui.Click(label); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool {
				a.syncViews()
				return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Playing
			})
			ui.Frame()
			state := c.group.video.session.State()
			if !state.DesiredPlaying || state.Video.ID != catalog.VideoID(syntheticBV(selected)) || state.PlaybackPart != catalog.PartID(fmt.Sprint(selected*100+1)) {
				t.Fatal("card activation did not autoplay the selected video and part")
			}
			waitCore(t, c, func() bool { ui.Frame(); return !c.group.covers.Busy() })
			coverRequests := c.config.metrics.cover.snapshot().calls
			if err := ui.Click("返回"); err != nil {
				t.Fatal(err)
			}
			a.syncViews()
			ui.Frame()
			ui.Frame()
			waitRecommendationCover(t, c, ui)
			waitCore(t, c, func() bool { ui.Frame(); return !c.group.covers.Busy() })
			if c.config.metrics.cover.snapshot().calls != coverRequests || c.group.scope.State() != scope {
				t.Fatal("Back re-fetched a warm image or changed scope")
			}
			after, found := ui.Find(label)
			if !found || !ui.Focused(label) || before.Y-after.Y > 1 || after.Y-before.Y > 1 || !slices.Equal(demand, c.coverDemand) || c.group.feed.Metrics().Calls != 3 {
				t.Fatal("Back lost stable focus/anchor or reloaded", before, after, c.group.feed.Metrics())
			}
		})
	}
}
