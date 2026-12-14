//go:build e2e

package main

import (
	"encoding/json"
	"fmt"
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
	c, backend, opener := syntheticCore(t, "recommendations", "")
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	waitCore(t, c, func() bool { return c.group.feed.State().Phase == catalog.RecommendationReady })
	a.syncViews()
	ui.Frame()
	if c.account.Snapshot().Phase != account.SignedOut || c.account.Snapshot().Stored || c.account.Snapshot().Unsaved || c.config.metrics.search.snapshot().calls != 0 {
		t.Fatal("scene is not isolated guest")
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
				return c.group.video != nil && !c.group.video.retiring && c.group.video.session.State().DetailPhase == app.DetailReady && c.group.video.session.State().Playback.State == playback.Ready
			})
			v := c.group.video
			if v.session.State().Video.ID != card.ID || len(opener.inputs) == 0 {
				t.Fatal("wrong detail/local media")
			}
			a.syncViews()
			if err := v.session.Play(); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool { return v.session.State().Playback.State == playback.Playing })
			a.leave(v.navigation)
			a.syncViews()
			if !a.shell.RecommendationsVisible() || c.group.feed.Metrics().Calls != uint64(batch+1) || !slices.Equal(c.group.feed.State().Videos, state.Videos) {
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
	if _, err := composeClient("../../internal/fixture/assets", clientOptions{scenario: "recommendations"}); err != catalog.Invalid {
		t.Fatal("disk path accepted", err)
	}
	files, err := os.ReadDir(directory)
	if err != nil || len(files) != 0 {
		t.Fatal("startup mutated rejected history directory")
	}
}

func TestRecommendationSceneScrolledKeyboardRefreshOpenPlayAndReturn(t *testing.T) {
	for _, width := range []int{800, 1120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			c, backend, _ := syntheticCore(t, "recommendations", "")
			a := &clientApplication{core: c, backend: backend, interval: 500 * time.Millisecond}
			a.wireShell()
			a.syncViews()
			ui := gui.NewTester(a.testView, float32(width), 600)
			ui.Frame()
			waitCore(t, c, func() bool { return c.group.feed.State().Phase == catalog.RecommendationReady })
			a.syncViews()
			ui.Frame()
			grid, ok := ui.Find("推荐视频列表")
			if !ok {
				t.Fatal("grid missing")
			}
			ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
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
			// A focused native button admits precisely one keyboard replacement.
			ui.Key(0, gui.KeyEnter)
			waitCore(t, c, func() bool { return !c.group.feed.State().Refreshing && c.group.feed.Metrics().Calls == 3 })
			a.syncViews()
			ui.Frame()
			grid, _ = ui.Find("推荐视频列表")
			ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 80}, 0, 350)
			ui.Frame()
			demand := slices.Clone(c.coverDemand)
			var label string
			var before gui.Rect
			for n := 13; n <= 24; n++ {
				candidate := fmt.Sprintf("原创推荐视频 %02d · 测试 UP 主 · 00:30", n)
				if r, found := ui.Find(candidate); found && r.W > 0 && r.H > 0 && r.Y >= grid.Y && r.Y+r.H <= grid.Y+grid.H {
					label, before = candidate, r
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
				return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Ready
			})
			ui.Frame()
			if c.group.video.session.State().DesiredPlaying {
				t.Fatal("card activation autoplayed")
			}
			if err := ui.Click("播放"); err != nil {
				t.Fatal(err)
			}
			waitCore(t, c, func() bool { return c.group.video.session.State().Playback.State == playback.Playing })
			if err := ui.Click("返回"); err != nil {
				t.Fatal(err)
			}
			a.syncViews()
			ui.Frame()
			ui.Frame()
			after, found := ui.Find(label)
			if !found || !ui.Focused(label) || before.Y-after.Y > 1 || after.Y-before.Y > 1 || !slices.Equal(demand, c.coverDemand) || c.group.feed.Metrics().Calls != 3 {
				t.Fatal("Back lost stable focus/anchor or reloaded", before, after, c.group.feed.Metrics())
			}
		})
	}
}
