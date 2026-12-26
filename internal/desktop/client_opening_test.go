package desktop

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/playback"
)

type openingCovers struct {
	shellCovers
	bitmap *gui.Bitmap
}

func (p openingCovers) CachedCover(string) *gui.Bitmap { return p.bitmap }

func (p openingCovers) Render(_ *gui.Context, id string, w, h float32) {
	gui.Image(p.bitmap).Fit(gui.Contain).Style(style.Width(w), style.Height(h)).Label("封面" + id)
}

func TestDelayedRelatedResultsRespectNewFocusAndLayout(t *testing.T) {
	for _, action := range []string{"search", "sidebar", "comments"} {
		t.Run(action, func(t *testing.T) {
			h := newClientHarness(t, 1120, 760)
			defer h.ui.Close()
			result := &playerview.WatchResult{Videos: liveGridCards(1)}
			panel := &playerview.WatchPanel{Result: result}
			var mark playerview.RelatedPosition
			panel.Open = func(catalog.Entry) error { mark = panel.Position(); return nil }
			h.view.Panel = panel
			h.openPlayer(h.view)
			h.ui.Scroll(gui.Point{X: 954, Y: 546}, 0, 460)
			h.ui.Frame()
			const target = "推荐 10 · 作者"
			click(t, h.harness, target)
			if mark.Focus != result.Videos[9].ID {
				t.Fatal("click missed scrolled recommendation")
			}
			if action == "sidebar" {
				click(t, h.harness, "切换侧栏")
			}
			previous := newRealHarness(t)
			previous.view.Panel = &playerview.WatchPanel{Restore: mark, Open: panel.Open}
			h.openPlayer(previous.view)
			switch action {
			case "search":
				h.ui.Key(gui.Super, gui.KeyF)
				h.ui.Type("视频")
			case "comments":
				click(t, h.harness, "评论")
				click(t, h.harness, "相关推荐")
			}
			previous.view.Panel.Result = result
			h.ui.Frame()
			h.ui.Frame()
			switch action {
			case "search":
				if !h.ui.Focused(toolbarLabel) {
					t.Fatal("late results stole search focus")
				}
			case "sidebar":
				card := rect(t, h.harness, target)
				if !h.ui.Focused(target) || card.Center().Y >= 760 || card.Center().Y <= rect(t, h.harness, "视频画面").H+ToolbarHeight {
					t.Fatalf("card outside new panel: %+v", card)
				}
			case "comments":
				if h.ui.Focused(target) {
					t.Fatal("tab switch retained pending automatic focus")
				}
			}
		})
	}
}

func TestRelatedBackRestoresEachRailThenScrolledFeed(t *testing.T) {
	h := newClientHarness(t, 1120, 760)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.ui.SetReduceMotion(true)
	type visit struct {
		entry catalog.Entry
		mark  playerview.RelatedPosition
	}
	var previous []visit
	// The composition root supplies a fresh player and the saved rail
	// position for each visit, including visits reached through Back.
	show := func(v visit) {
		id := NavigationID{1, h.client.sequence + 1}
		if !h.client.AcceptOpenEntry(id, v.entry) {
			t.Fatal("rejected visit", v.entry)
		}
		next := newRealHarness(t)
		next.player.Current.Video.ID = catalog.VideoID(v.entry.ID)
		panel := &playerview.WatchPanel{Restore: v.mark}
		next.view.Panel = panel
		panel.Open = func(entry catalog.Entry) error {
			previous = append(previous, visit{v.entry, panel.Position()})
			return h.onOpen(entry)
		}
		if !h.client.Mount(id, next.view) {
			t.Fatal("rejected player", id)
		}
	}
	h.onOpen = func(entry catalog.Entry) error {
		show(visit{entry: entry})
		return nil
	}
	h.client.PreviousVideo = func(id NavigationID) bool {
		if id != h.client.navigation {
			t.Fatal("Back used a retired visit", id)
		}
		if len(previous) == 0 {
			return false
		}
		i := len(previous) - 1
		v := previous[i]
		previous = previous[:i]
		show(v)
		return true
	}
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, h.onOpen)
	h.ui.Frame()
	h.ui.Scroll(rect(t, h.harness, "推荐视频列表").Center(), 0, 210)
	h.ui.Frame()
	const origin = "推荐 05 · 作者 · 00:30"
	before := rect(t, h.harness, origin)
	h.ui.Resize(800, 600)
	if !rect(t, h.harness, "推荐视频列表").Contains(rect(t, h.harness, origin).Center()) {
		t.Fatal("compact grid lost the scrolled card")
	}
	h.ui.Resize(1120, 760)
	click(t, h.harness, origin)

	rails := []playerview.WatchResult{{Videos: liveGridCards(21)}, {Videos: liveGridCards(41)}}
	var positions []float32
	for i, rail := range rails {
		h.client.player.Panel.Result = &rail
		h.ui.Frame()
		h.ui.Scroll(rect(t, h.harness, rail.Videos[0].Title+" · 作者").Center(), 0, float32(460+i*100))
		h.ui.Frame()
		label := rail.Videos[9].Title + " · 作者"
		positions = append(positions, rect(t, h.harness, label).Y)
		click(t, h.harness, label)
		if len(previous) != i+1 || previous[i].mark.Focus != rail.Videos[9].ID {
			t.Fatal("did not open scrolled recommendation", label)
		}
	}
	for i := len(rails) - 1; i >= 0; i-- {
		retired := h.client.navigation
		h.ui.Key(0, gui.KeyBack)
		if !h.client.PlayerVisible() || h.client.navigation == retired {
			t.Fatal("Back did not mount the previous visit")
		}
		panel := h.client.player.Panel
		h.client.context.Post(func() {
			if h.client.OpenFailed(retired, catalog.Timeout, true) || h.client.Mount(retired, h.view) {
				t.Error("retired player replaced Back destination")
			}
			panel.Result = &rails[i]
		})
		h.ui.Frame()
		label := rails[i].Videos[9].Title + " · 作者"
		if !h.ui.Focused(label) || rect(t, h.harness, label).Y != positions[i] {
			t.Fatalf("Back failed to restore %s at %v", label, positions[i])
		}
	}
	h.ui.Key(0, gui.KeyEscape)
	if !h.client.RecommendationsVisible() || !h.ui.Focused(origin) || rect(t, h.harness, origin) != before {
		t.Fatal("final Back lost the original feed card or scroll offset")
	}
}

func TestPostedVisitCallbacksAfterScopeChange(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	old := h.openPlayer(nil)
	delivered := false
	h.client.context.Post(func() {
		delivered = true
		if h.client.AcceptOpen(NavigationID{old.ScopeRevision, 99}) || h.client.Mount(old, h.view) ||
			h.client.OpenFailed(old, catalog.Timeout, true) || h.client.Back(old) {
			t.Error("revoked account changed navigation")
		}
	})
	h.client.SetScope(2)
	h.client.ShowHistory()
	h.ui.Frame()
	if !delivered || !h.ui.HasText("登录后查看B 站历史") || h.client.PlayerVisible() {
		t.Fatal("late completion displaced cloud history")
	}
}

func TestPosterHandoffAndReturn(t *testing.T) {
	for _, scenario := range []string{"slow", "early picture", "immediate back", "resize", "reduce motion", "retry"} {
		t.Run(scenario, func(t *testing.T) {
			h := newClientHarness(t, 1120, 760)
			defer h.ui.Close()
			h.ui.SetReduceMotion(scenario == "reduce motion")
			covers := openingCovers{bitmap: gui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 9)))}
			cards := liveGridCards(1)
			open := func(entry catalog.Entry) error {
				h.client.AcceptOpenEntry(NavigationID{1, h.client.sequence + 1}, entry)
				return nil
			}
			h.client.SetRecommendations(cards, covers, open)
			h.ui.Frame()
			h.ui.Scroll(gui.Point{X: 540, Y: 464}, 0, 62)
			h.ui.Frame()
			const label = "推荐 02 · 作者 · 00:30"
			source := rect(t, h.harness, "封面2")
			click(t, h.harness, label)
			id := h.client.navigation
			poster := func() gui.Rect { return rect(t, h.harness, "视频封面") }
			target := rect(t, h.harness, "视频画面")
			if scenario == "reduce motion" {
				if poster() != target {
					t.Fatal("poster moved with reduced motion")
				}
			} else if r := poster(); r.X != source.X || r.Y != source.Y || r.H != source.H {
				t.Fatalf("poster started at %+v instead of the selected thumbnail %+v", r, source)
			}
			switch scenario {
			case "immediate back":
				click(t, h.harness, "返回")
				if h.client.Mount(id, h.view) || h.ui.HasText("视频封面") || !h.ui.Focused(label) {
					t.Fatal("retired poster or mount took over the grid")
				}
				return
			case "resize":
				h.ui.Resize(800, 600)
				r := rect(t, h.harness, "视频画面")
				if p := poster(); p.Center() != r.Center() || p.H > r.H || p.W > r.W {
					t.Fatalf("resized poster %+v outside player %+v", p, r)
				}
				return
			case "retry":
				h.client.RetryOpen = func(NavigationID) error { return open(catalog.Entry{Kind: catalog.BVEntry, ID: string(cards[1].ID)}) }
				h.client.OpenFailed(id, catalog.Timeout, true)
				h.ui.Frame()
				click(t, h.harness, "重试打开视频")
				if h.client.Mount(id, h.view) || !h.ui.HasText("推荐 02") || poster() != target {
					t.Fatal("retry lost the source or restarted the flight")
				}
				return
			}
			ready := h.player.Current
			h.player.Current = app.State{DetailPhase: app.DetailLoading}
			h.view.Panel = &playerview.WatchPanel{Covers: covers}
			presented := false
			h.view.PicturePresented = func() bool { return presented }
			h.client.Mount(id, h.view)
			h.ui.Frame()
			h.ui.Advance(65 * time.Millisecond)
			if scenario == "slow" {
				if r := poster(); r.W <= source.W || r.W >= target.W {
					t.Fatalf("missing intermediate poster: %+v", r)
				}
				h.ui.Advance(170 * time.Millisecond)
				if poster() != target || h.ui.HasText("相关推荐") || h.ui.HasText("?") {
					t.Fatal("unresolved metadata disturbed loading layout")
				}
			}
			h.player.Current = ready
			h.player.Current.Playback.State = playback.Playing
			h.player.Current.Playback.Duration = 0
			h.ui.Frame()
			if !h.ui.HasText("视频封面") || !h.ui.HasText("Injected surface") || !h.ui.HasText("00:01 / --:--") {
				t.Fatal("playback state alone replaced the poster or duration", h.ui.Texts())
			}
			tabs := rect(t, h.harness, "相关推荐")
			presented = true
			h.ui.Frame()
			if h.ui.HasText("视频封面") || rect(t, h.harness, "相关推荐") != tabs || rect(t, h.harness, "视频画面") != target {
				t.Fatal("first picture did not take over in place")
			}
			click(t, h.harness, "返回")
			if !h.ui.Focused(label) || rect(t, h.harness, "封面2") != source {
				t.Fatal("lost scroll offset or focus")
			}
			if len(h.ui.Untracked())+len(h.ui.OwnedWrites())+len(h.ui.DisposedMemos()) != 0 {
				t.Fatal(h.ui.Untracked(), h.ui.OwnedWrites(), h.ui.DisposedMemos())
			}
		})
	}
}
