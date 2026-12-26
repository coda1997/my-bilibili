package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

func recommendationsSample(calls int) clientObserved {
	o := completeClientObservation()
	o.FeedPhase, o.FeedCalls, o.FeedPeak, o.FeedCount = "ready", calls, 1, 12
	return o
}

func signedInRecommendationsSample(calls int) clientObserved {
	o := recommendationsSample(calls)
	o.AccountPhase, o.AccountEpoch, o.ScopeRevision = account.SignedIn, 1, 2
	o.Authenticated, o.Stored, o.Restored = true, true, true
	return o
}

func recommendationsTestTree(t *testing.T, first int, scroll float64, focus string, o clientObserved) treeResult {
	t.Helper()
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	tree := treeResult{Window: 1, Focus: focus, Nodes: []node{{ID: "grid", Key: browseGridKey,
		Bounds: rectangle{X: 168, Y: 180, Width: 952, Height: 580, complete: true}}}}
	for i := 0; i < o.FeedCount; i++ {
		tree.Nodes = append(tree.Nodes, node{ID: fmt.Sprintf("card-%d", first+i), Key: browseCardKey(first + i),
			Label: fmt.Sprintf("原创推荐视频 %02d · 测试 UP 主 · 00:30", first+i),
			Bounds: rectangle{X: 186 + float64(i%3)*310, Y: 188 + float64(i/3)*232 - scroll,
				Width: 296, Height: 214, complete: true}})
	}
	tree.Nodes = append(tree.Nodes,
		node{ID: "refresh", Key: "client-feed-refresh-1-2", Label: "换一换", Bounds: rectangle{X: 300, Y: 100, Width: 80, Height: 32, complete: true}},
		node{ID: "observation", Key: "e2e-client-observation", Label: string(data)})
	return tree
}

func TestRecommendationsSceneWaitsForWideContentBoundsBeforeLayout(t *testing.T) {
	var placeholder bytes.Buffer
	if err := png.Encode(&placeholder, image.NewRGBA(image.Rect(0, 0, 1120, 760))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stage   string
		heights []float64
	}{
		{"recommendations", []float64{760}},
		{"recommendations", []float64{728, 732, 760}},
		{"recommendations-signed-in", []float64{760}},
	} {
		t.Run(fmt.Sprint(tc.stage, tc.heights), func(t *testing.T) {
			heights := tc.heights
			o := recommendationsSample(1)
			if tc.stage == "recommendations-signed-in" {
				o = signedInRecommendationsSample(1)
			}
			o.HistoryPhase, o.HistoryBusy, o.HistoryCount = "ready", false, 0
			o.CoverRequests, o.CoverRetained = 1, 1
			tree := recommendationsTestTree(t, 1, 0, "grid", o)
			tree.Nodes = append(tree.Nodes,
				node{ID: "toolbar", Key: "client-toolbar", Bounds: rectangle{Width: 1120, Height: 52, complete: true}})
			resizing, settled := false, false
			windows, layouts, captures := 0, 0, 0
			c, trace := popupClient(t, func(request popupRequest) map[string]any {
				switch request.Method {
				case "act":
					if request.Params.Key == "e2e-wide" {
						resizing = true
					}
				case "tree":
					if resizing {
						if !settled {
							t.Error("wide layout read before native content bounds settled")
						}
						layouts++
						// The rendered tree may trail the native resize by a frame.
						tree.Nodes[0].Bounds.Height = 760 - tree.Nodes[0].Bounds.Y
						if layouts == 1 {
							tree.Nodes[0].Bounds.Height -= 32
						}
					}
					return map[string]any{"result": tree}
				case "windows":
					if !resizing {
						t.Error("native resize observed before e2e-wide action")
					}
					height := heights[min(windows, len(heights)-1)]
					windows++
					settled = height == 760
					return map[string]any{"result": windowResult{Windows: []window{{ID: 1, Title: "My Bilibili", Kind: "content", Visible: true,
						ContentBounds: rectangle{Width: 1120, Height: height, complete: true}}}}}
				case "capture":
					captures++
					if captures == 1 {
						return map[string]any{"result": map[string]any{"png": placeholder.Bytes()}}
					}
					return map[string]any{"error": map[string]any{"code": "failed"}}
				case "input":
					t.Error("driver scrolled before the first batch's covers were painted")
					return map[string]any{"error": map[string]any{"code": "failed"}}
				}
				return popupOK()
			})
			c.window, c.clientMode = 1, true
			err := c.clientRecommendationsScene(context.Background(), t.TempDir(), &report{Stage: tc.stage})
			if err == nil || err.Error() != "automation capture rejected (failed)" || trace.count("capture", "") != 2 {
				t.Fatalf("settled native content bounds did not reach wide capture: %v", err)
			}
			if trace.count("act", "e2e-wide") != 1 || trace.count("windows", "") != len(heights) || trace.count("tree", "") != 3 {
				t.Fatal("resize action replayed or native/rendered resize was not awaited")
			}
		})
	}
}

func TestRecommendationCaptureNeedsEveryVisibleCover(t *testing.T) {
	tree := recommendationsTestTree(t, 1, 0, "grid", recommendationsSample(1))
	grid, err := renderedRecommendations(tree, 1)
	if err != nil {
		t.Fatal(err)
	}
	content := rectangle{Width: 1120, Height: 760, complete: true}
	im := image.NewRGBA(image.Rect(0, 0, 1120, 760))
	for i := 1; i <= 9; i++ {
		card := tree.Nodes[i].Bounds
		for y := 0; y < 166; y++ {
			for x := 0; x < 296; x++ {
				im.SetRGBA(int(card.X)+x, int(card.Y)+y, color.RGBA{R: uint8(40 + 124*x/296), G: 110, B: 160, A: 255})
			}
		}
		if i >= 8 && grid.coversPainted(im, content) != (i == 9) {
			t.Fatalf("got incorrect cover readiness for %d of 9 visible covers", i)
		}
	}
}

func TestRecommendationsWindowUntilWaitsForTargetBoundsAndIdentity(t *testing.T) {
	for _, target := range []struct {
		name          string
		width, height float64
		stale         rectangle
	}{
		{"wide", 1120, 760, rectangle{Width: 1120, Height: 728}},
		{"compact", 800, 600, rectangle{Width: 800, Height: 568}},
	} {
		for _, tolerance := range []float64{-1, 0, 1} {
			t.Run(fmt.Sprintf("%s/%g", target.name, tolerance), func(t *testing.T) {
				samples := []window{
					{ID: 1, ContentBounds: target.stale},
					{ID: 1, ContentBounds: rectangle{Width: target.width + 2, Height: target.height}},
					{ID: 2, ContentBounds: rectangle{Width: target.width, Height: target.height}},
					{ID: 1, ContentBounds: rectangle{Width: target.width + tolerance, Height: target.height + tolerance}},
				}
				reads := 0
				c, trace := popupClient(t, func(request popupRequest) map[string]any {
					if request.Method != "windows" {
						t.Errorf("unexpected resize poll method %q", request.Method)
						return popupOK()
					}
					w := samples[min(reads, len(samples)-1)]
					reads++
					w.Title, w.Kind, w.Visible = "My Bilibili", "content", true
					return map[string]any{"result": windowResult{Windows: []window{w}}}
				})
				c.window, c.clientMode = 1, true
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				w, err := c.clientWindowUntil(ctx, 1, target.width, target.height)
				want := samples[len(samples)-1].ContentBounds
				if err != nil || w.ID != 1 || w.ContentBounds.Width != want.Width || w.ContentBounds.Height != want.Height {
					t.Fatal("resize did not return the settled original window", w, err)
				}
				if trace.count("windows", "") != len(samples) {
					t.Fatal("resize accepted stale bounds or another window")
				}
			})
		}
	}
}

func TestRecommendationsWindowUntilHonorsParentDeadline(t *testing.T) {
	for _, target := range [][2]float64{{1120, 760}, {800, 600}} {
		t.Run(fmt.Sprint(target), func(t *testing.T) {
			c, trace := popupClient(t, func(request popupRequest) map[string]any {
				return map[string]any{"result": windowResult{Windows: []window{{ID: 1, Title: "My Bilibili", Kind: "content", Visible: true,
					ContentBounds: rectangle{Width: target[0], Height: target[1] - 32}}}}}
			})
			c.window, c.clientMode = 1, true
			ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
			defer cancel()
			if _, err := c.clientWindowUntil(ctx, 1, target[0], target[1]); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("unsettled resize escaped parent deadline", err)
			}
			if trace.count("windows", "") == 0 {
				t.Fatal("native window was never observed")
			}
		})
	}
}

func TestRecommendationsWindowUntilUsesOneFiveSecondBudget(t *testing.T) {
	reads := 0
	c, _ := popupClient(t, func(request popupRequest) map[string]any {
		reads++
		if reads > 1 {
			return map[string]any{"error": map[string]any{"code": "failed"}}
		}
		return map[string]any{"result": windowResult{Windows: []window{{ID: 1, Title: "My Bilibili", Kind: "content", Visible: true,
			ContentBounds: rectangle{Width: 1120, Height: 728}}}}}
	})
	conn := &noticeDeadlineConn{Conn: c.conn}
	c.conn, c.callLimit, c.clientMode = conn, 10*time.Second, true
	start := time.Now()
	if _, err := c.clientWindowUntil(context.Background(), 1, 1120, 760); err == nil || err.Error() != "automation windows rejected (failed)" {
		t.Fatal("controlled identify failure was hidden", err)
	}
	if len(conn.deadlines) != 2 {
		t.Fatal("did not observe both native resize polls")
	}
	budget := conn.deadlines[0].Sub(start)
	if budget < 4900*time.Millisecond || budget > 5100*time.Millisecond {
		t.Fatalf("resize does not own its five-second budget: %v", budget)
	}
	if !conn.deadlines[1].Equal(conn.deadlines[0]) {
		t.Fatal("native resize poll renewed the five-second budget")
	}
}

func TestRecommendationsWindowUntilPropagatesIdentifyError(t *testing.T) {
	c, trace := popupClient(t, func(request popupRequest) map[string]any {
		return map[string]any{"error": map[string]any{"code": "failed"}}
	})
	if _, err := c.clientWindowUntil(context.Background(), 1, 1120, 760); err == nil || err.Error() != "automation windows rejected (failed)" {
		t.Fatal("identify error was hidden", err)
	}
	if trace.count("windows", "") != 1 {
		t.Fatal("identify failure was retried")
	}
}

func TestRecommendationsWideLayoutMatchesNativeContentAndRenderedViewport(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		width, height, toolbar, viewportEnd float64
		want                                bool
	}{
		{"full content height", 1120, 760, 1120, 760, true},
		{"lower tolerance", 1119, 759, 1119, 758, true},
		{"upper tolerance", 1121, 761, 1121, 762, true},
		{"too narrow", 1118.9, 760, 1120, 760, false},
		{"too wide", 1121.1, 760, 1120, 760, false},
		{"too short", 1120, 758.9, 1120, 758.9, false},
		{"too tall", 1120, 761.1, 1120, 761.1, false},
		{"stale startup height", 1120, 728, 1120, 728, false},
		{"stale alternate height", 1120, 732, 1120, 732, false},
		{"stale toolbar", 1120, 760, 800, 760, false},
		{"stale viewport", 1120, 760, 1120, 728, false},
		{"short viewport", 1120, 760, 1120, 758, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := treeResult{Window: 1, Nodes: []node{
				{Key: "client-toolbar", Bounds: rectangle{Width: tc.toolbar}},
				{Key: browseGridKey, Bounds: rectangle{Y: 138, Height: tc.viewportEnd - 138}},
			}}
			w := window{ID: 1, ContentBounds: rectangle{Width: tc.width, Height: tc.height}}
			if got := recommendationsWideLayout(tree, w); got != tc.want {
				t.Fatalf("wide layout accepted = %t, want %t", got, tc.want)
			}
			if tc.want {
				tree.Window++
				if recommendationsWideLayout(tree, w) {
					t.Fatal("rendered viewport from another window passed")
				}
			}
		})
	}
}

func TestRecommendationsCompactLayoutRequiresSameSmallerNativeWindow(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		id                                  int
		width, height, toolbar, priorHeight float64
		want                                bool
	}{
		{"full content height", 1, 800, 600, 800, 760, true},
		{"lower tolerance", 1, 799, 599, 799, 760, true},
		{"upper tolerance", 1, 801, 601, 801, 760, true},
		{"different window", 2, 800, 600, 800, 760, false},
		{"too narrow", 1, 798.9, 600, 800, 760, false},
		{"too wide", 1, 801.1, 600, 800, 760, false},
		{"too short", 1, 800, 598.9, 800, 760, false},
		{"too tall", 1, 800, 601.1, 800, 760, false},
		{"stale startup height", 1, 800, 568, 800, 760, false},
		{"stale alternate height", 1, 800, 572, 800, 760, false},
		{"unchanged height", 1, 800, 600, 800, 600, false},
		{"increased height", 1, 800, 600, 800, 540, false},
		{"stale toolbar", 1, 800, 600, 1120, 760, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := treeResult{Window: tc.id, Nodes: []node{{Key: "client-toolbar", Bounds: rectangle{Width: tc.toolbar}}}}
			compact := window{ID: tc.id, ContentBounds: rectangle{Width: tc.width, Height: tc.height}}
			wide := window{ID: 1, ContentBounds: rectangle{Width: 1120, Height: tc.priorHeight}}
			if got := recommendationsCompactLayout(tree, compact, wide); got != tc.want {
				t.Fatalf("compact layout accepted = %t, want %t", got, tc.want)
			}
			if tc.want {
				tree.Window++
				if recommendationsCompactLayout(tree, compact, wide) {
					t.Fatal("rendered toolbar from another window passed")
				}
			}
		})
	}
}

func TestRecommendationsStageIsStandaloneAndKeepsPinnedIdentity(t *testing.T) {
	for _, stage := range []string{"recommendations", "recommendations-signed-in", "client", "full", "fullscreen", "source", "danmaku"} {
		err := command([]string{"-stage", stage, "-app", "/absent-synthetic-preview-app", "-output", "/absent-synthetic-preview-output",
			"-app-sha256", strings.Repeat("0", 64), "-driver-sha256", strings.Repeat("0", 64)}, io.Discard, io.Discard)
		if err == nil || strings.Contains(err.Error(), "stage must") {
			t.Fatalf("stage %s missing or unpinned invocation accepted: %v", stage, err)
		}
	}
	err := command([]string{"-stage", "unassigned", "-app", "/absent-synthetic-preview-app", "-output", "/absent-synthetic-preview-output",
		"-app-sha256", strings.Repeat("0", 64), "-driver-sha256", strings.Repeat("0", 64)}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "stage must") {
		t.Fatal("arbitrary stage accepted", err)
	}
}

func TestRecommendationsSceneRequiresIsolatedMemoryHistory(t *testing.T) {
	const sentinel = "foreign-history-sentinel"
	for _, scene := range []string{"recommendations", "recommendations-signed-in"} {
		env, err := scenarioEnvironment([]string{"MY_BILIBILI_E2E_HISTORY_DIR=/" + sentinel, "MY_BILIBILI_E2E_CLIENT_SCENARIO=" + sentinel}, "/tmp/socket", "", scene, "", false)
		if err != nil || !slices.Contains(env, "MY_BILIBILI_E2E_CLIENT_SCENARIO="+scene) ||
			strings.Contains(strings.Join(env, "\n"), "MY_BILIBILI_E2E_HISTORY_DIR") || strings.Contains(strings.Join(env, "\n"), sentinel) {
			t.Fatal("recording scene did not launch in isolation", scene, env, err)
		}
		for _, args := range [][2]string{{"", "/tmp/history"}, {"delayed", ""}} {
			if _, err := scenarioEnvironment(nil, "/tmp/socket", args[0], scene, args[1], false); err == nil {
				t.Fatal("recording scene accepted disk history or mixed fixture selection", scene)
			}
		}
	}
}

func TestRecommendationsFeedRequiresExactAdmissionsAndGuestState(t *testing.T) {
	for _, calls := range []int{1, 2} {
		good := recommendationsSample(calls)
		if !recommendationsFeedReady(good, calls, recommendationsCards, account.SignedOut) {
			t.Fatal("settled recording feed rejected")
		}
		for name, mutate := range map[string]func(*clientObserved){
			"no call":       func(o *clientObserved) { o.FeedCalls = 0 },
			"extra call":    func(o *clientObserved) { o.FeedCalls++ },
			"active":        func(o *clientObserved) { o.FeedActive = 1 },
			"loading":       func(o *clientObserved) { o.FeedPhase = "loading" },
			"wrong count":   func(o *clientObserved) { o.FeedCount++ },
			"empty":         func(o *clientObserved) { o.FeedCount = 0; o.FeedPhase = "empty" },
			"overlap":       func(o *clientObserved) { o.FeedPeak = 2 },
			"signed in":     func(o *clientObserved) { o.AccountPhase = account.SignedIn },
			"stored":        func(o *clientObserved) { o.Stored = true },
			"authenticated": func(o *clientObserved) { o.Authenticated = true; o.AccountEpoch = 1 },
			"scope":         func(o *clientObserved) { o.ScopeRevision = 0 },
			"closed":        func(o *clientObserved) { o.Closed = true },
			"search":        func(o *clientObserved) { o.SearchCalls = 1 },
		} {
			t.Run(fmt.Sprintf("call%d/%s", calls, name), func(t *testing.T) {
				bad := good
				mutate(&bad)
				if recommendationsFeedReady(bad, calls, recommendationsCards, account.SignedOut) {
					t.Fatal("invalid feed state passed")
				}
			})
		}
	}
}

func TestRecommendationsRequireRestoredAccountAndStableScope(t *testing.T) {
	guest, initial, replaced := recommendationsSample(1), signedInRecommendationsSample(1), signedInRecommendationsSample(3)
	if !recommendationsFeedReady(initial, 1, recommendationsCards, account.SignedIn) || !recommendationsSameScope(replaced, initial, 3, recommendationsCards) ||
		recommendationsFeedReady(guest, 1, recommendationsCards, account.SignedIn) || recommendationsFeedReady(initial, 1, recommendationsCards, account.SignedOut) {
		t.Fatal("cold start accepted the wrong account or rejected the restored account")
	}
	if !recommendationsRefreshSettled(recommendationsTestTree(t, 13, 0, "refresh", replaced), initial) {
		t.Fatal("signed-in refresh rejected")
	}
	for name, mutate := range map[string]func(*clientObserved){
		"expired":      func(o *clientObserved) { o.AccountPhase = account.Expired },
		"error":        func(o *clientObserved) { o.AccountError = account.Storage },
		"anonymous":    func(o *clientObserved) { o.Authenticated = false },
		"not stored":   func(o *clientObserved) { o.Stored = false },
		"not restored": func(o *clientObserved) { o.Restored = false },
		"no epoch":     func(o *clientObserved) { o.AccountEpoch = 0 },
		"new account":  func(o *clientObserved) { o.AccountEpoch++ },
		"new scope":    func(o *clientObserved) { o.ScopeRevision++ },
		"extra call":   func(o *clientObserved) { o.FeedCalls++ },
		"guest":        func(o *clientObserved) { *o = recommendationsSample(3) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := replaced
			mutate(&bad)
			if recommendationsSameScope(bad, initial, 3, recommendationsCards) || recommendationsRefreshSettled(recommendationsTestTree(t, 13, 0, "refresh", bad), initial) {
				t.Fatal("signed-in stage accepted a changed account or feed")
			}
		})
	}
}

func TestRecommendationsRenderedBatchRejectsAppendReorderMissingAndWrongLabels(t *testing.T) {
	for _, first := range []int{1, 13} {
		tree := recommendationsTestTree(t, first, 0, "grid", recommendationsSample(2))
		v, err := renderedRecommendations(tree, first)
		if err != nil || v.scroll != 0 || v.anchor != browseCardKey(first) {
			t.Fatal("ordered recording batch rejected", v, err)
		}
	}
	for name, mutate := range map[string]func(*treeResult){
		"append old batch": func(tree *treeResult) {
			old := recommendationsTestTree(t, 1, 0, "grid", recommendationsSample(2))
			tree.Nodes = append(tree.Nodes, old.Nodes[1:13]...)
		},
		"duplicate":      func(tree *treeResult) { tree.Nodes = append(tree.Nodes, tree.Nodes[1]) },
		"missing":        func(tree *treeResult) { tree.Nodes = slices.Delete(tree.Nodes, 12, 13) },
		"wrong identity": func(tree *treeResult) { tree.Nodes[1].Key = browseCardKey(1) },
		"wrong label":    func(tree *treeResult) { tree.Nodes[12].Label = "another card" },
		"reordered tree": func(tree *treeResult) { tree.Nodes[1], tree.Nodes[2] = tree.Nodes[2], tree.Nodes[1] },
		"reordered layout": func(tree *treeResult) {
			tree.Nodes[1].Bounds, tree.Nodes[2].Bounds = tree.Nodes[2].Bounds, tree.Nodes[1].Bounds
		},
		"duplicate id": func(tree *treeResult) { tree.Nodes[2].ID = tree.Nodes[1].ID },
		"no geometry":  func(tree *treeResult) { tree.Nodes[1].Bounds.complete = false },
		"no visible row": func(tree *treeResult) {
			for i := 1; i <= 12; i++ {
				tree.Nodes[i].States = []string{"offscreen"}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			tree := recommendationsTestTree(t, 13, 0, "grid", recommendationsSample(2))
			mutate(&tree)
			if _, err := renderedRecommendations(tree, 13); err == nil {
				t.Fatal("invalid replacement passed")
			}
		})
	}
}

func TestRecommendationsMountedWindowAcrossBatches(t *testing.T) {
	o := recommendationsSample(2)
	o.FeedCount, o.CoverRetained = 24, 12
	tree := recommendationsTestTree(t, 1, 620, "card-13", o)
	tree.Nodes = slices.Delete(tree.Nodes, 19, 25)
	tree.Nodes = slices.Delete(tree.Nodes, 1, 4)
	v, err := renderedRecommendations(tree, 1)
	if err != nil || v.anchor != browseCardKey(7) || v.focus != browseCardKey(13) || !recommendationsAppendSettled(tree, recommendationsSample(1)) {
		t.Fatal("mounted window of appended feed rejected", v, err)
	}
	replaced := recommendationsTestTree(t, 13, 0, "grid", recommendationsSample(2))
	replaced.Nodes[len(replaced.Nodes)-1] = tree.Nodes[len(tree.Nodes)-1]
	if recommendationsAppendSettled(replaced, recommendationsSample(1)) {
		t.Fatal("replacement with an inflated count passed as an append")
	}
	tree.Nodes = slices.Delete(tree.Nodes, 7, 10)
	if _, err := renderedRecommendations(tree, 1); err == nil {
		t.Fatal("gap across batches accepted")
	}
}

func TestRecommendationsRefreshRequiresTopResetCoherentFocusAndThirdCall(t *testing.T) {
	initial := recommendationsSample(1)
	for _, focus := range []string{"refresh", "grid"} {
		if !recommendationsRefreshSettled(recommendationsTestTree(t, 13, 0, focus, recommendationsSample(3)), initial) {
			t.Fatal("settled keyboard refresh rejected")
		}
	}
	for name, tree := range map[string]treeResult{
		"old batch":     recommendationsTestTree(t, 1, 0, "refresh", recommendationsSample(3)),
		"old scroll":    recommendationsTestTree(t, 13, 470, "refresh", recommendationsSample(3)),
		"small scroll":  recommendationsTestTree(t, 13, 2, "refresh", recommendationsSample(3)),
		"card focus":    recommendationsTestTree(t, 13, 0, "card-13", recommendationsSample(3)),
		"stale focus":   recommendationsTestTree(t, 13, 0, "retired-refresh", recommendationsSample(3)),
		"no focus":      recommendationsTestTree(t, 13, 0, "", recommendationsSample(3)),
		"no admission":  recommendationsTestTree(t, 13, 0, "refresh", recommendationsSample(2)),
		"extra request": recommendationsTestTree(t, 13, 0, "refresh", recommendationsSample(4)),
	} {
		t.Run(name, func(t *testing.T) {
			if recommendationsRefreshSettled(tree, initial) {
				t.Fatal("incorrect refresh passed")
			}
		})
	}
	for _, state := range []string{"disabled", "offscreen"} {
		tree := recommendationsTestTree(t, 13, 0, "refresh", recommendationsSample(3))
		tree.Nodes[13].States = []string{state}
		if recommendationsRefreshSettled(tree, initial) {
			t.Fatal("unavailable refresh control passed")
		}
	}
}

func recommendationsBackSample() clientObserved {
	o := recommendationsSample(4)
	o.CoverRequests, o.CoverRetained = 2, 1
	o.PlaybackPart, o.PlaybackQuality, o.Qualities = 0, 0, 0
	o.SelectedQuality = 0
	o.Playback.State = playback.Closed
	o.Resources = mpv.Resources{}
	o.VideoTrack, o.AudioTrack, o.PicturePresented = false, false, false
	return o
}

func TestRecommendationsBackRequiresSameBatchFocusAnchorAndNoReload(t *testing.T) {
	player := recommendationsSample(4)
	player.CoverRequests = 1
	o := recommendationsBackSample()
	tree := recommendationsTestTree(t, 13, 470, "card-19", o)
	mark, err := renderedRecommendations(tree, 13)
	if err != nil || mark.anchor != browseCardKey(19) || !recommendationsReturned(tree, mark, browseCardKey(19), player, false) {
		t.Fatal("correct restored batch rejected", mark, err)
	}
	for name, mutate := range map[string]func(*treeResult){
		"focus": func(tree *treeResult) { tree.Focus = "grid" },
		"anchor": func(tree *treeResult) {
			*tree = recommendationsTestTree(t, 13, 240, "card-19", o)
		},
		"offset": func(tree *treeResult) {
			*tree = recommendationsTestTree(t, 13, 472, "card-19", o)
		},
		"batch": func(tree *treeResult) { tree.Nodes[1].Key = browseCardKey(1) },
		"reload": func(tree *treeResult) {
			extra := o
			extra.FeedCalls++
			*tree = recommendationsTestTree(t, 13, 470, "card-19", extra)
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := recommendationsTestTree(t, 13, 470, "card-19", o)
			mutate(&bad)
			if recommendationsReturned(bad, mark, browseCardKey(19), player, false) {
				t.Fatal("incorrect Back restoration passed")
			}
		})
	}
	for name, mutate := range map[string]func(*clientObserved){
		"feed call":             func(o *clientObserved) { o.FeedCalls++ },
		"feed active":           func(o *clientObserved) { o.FeedActive = 1 },
		"no covers":             func(o *clientObserved) { o.CoverRetained = 0 },
		"request counter reset": func(o *clientObserved) { o.CoverRequests = 0 },
		"scope":                 func(o *clientObserved) { o.ScopeRevision++ },
		"native owner":          func(o *clientObserved) { o.Resources.Workers = 1 },
		"source":                func(o *clientObserved) { o.SourceActive = 1 },
		"part":                  func(o *clientObserved) { o.PlaybackPart = 1 },
		"pending":               func(o *clientObserved) { o.PendingOwners = 1 },
		"navigation":            func(o *clientObserved) { o.Navigation++ },
	} {
		t.Run(name, func(t *testing.T) {
			bad := o
			mutate(&bad)
			if recommendationsBackDrained(bad, player) {
				t.Fatal("reload or retained player owner passed Back drain")
			}
		})
	}
	compact := tree
	compact.Nodes = slices.Clone(tree.Nodes)
	compact.Nodes[0].Bounds.Width = 632
	if !recommendationsReturned(compact, mark, browseCardKey(19), player, true) {
		t.Fatal("visible stable-ID return rejected after width change")
	}
	compact.Focus = "card-20"
	if recommendationsReturned(compact, mark, browseCardKey(19), player, true) {
		t.Fatal("reflow to another stable ID passed")
	}
}

func TestRecommendationsClosedReceiptRequiresJoinedFeedAndExactAdmissions(t *testing.T) {
	good := closedClientSample()
	good.FeedCalls, good.FeedPeak, good.FeedPhase = 4, 1, "closed"
	r := newClientReceipts()
	r.Write(clientReceiptBytes(t, previewbundle.ClientWindowClosed, good))
	closed, err := clientClosed(&ownedProcess{clientReceipts: r})
	if err != nil || !recommendationsClosed(closed) {
		t.Fatal("joined recording-feed close rejected", err)
	}
	for name, mutate := range map[string]func(*clientObserved){
		"feed owner":  func(o *clientObserved) { o.FeedActive = 1 },
		"pending":     func(o *clientObserved) { o.PendingOwners = 1 },
		"phase":       func(o *clientObserved) { o.FeedPhase = "ready" },
		"absent feed": func(o *clientObserved) { o.FeedPhase = "" },
		"extra call":  func(o *clientObserved) { o.FeedCalls = 5 },
		"no append":   func(o *clientObserved) { o.FeedCalls = 3 },
		"native":      func(o *clientObserved) { o.Resources.Cores = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			bad := good
			mutate(&bad)
			r := newClientReceipts()
			r.Write(clientReceiptBytes(t, previewbundle.ClientWindowClosed, bad))
			closed, err := clientClosed(&ownedProcess{clientReceipts: r})
			if err == nil && recommendationsClosed(closed) {
				t.Fatal("leaking or incorrect feed close became acceptance evidence")
			}
		})
	}
}

func TestRecommendationsRefreshWaitsForFocusThenSendsEnter(t *testing.T) {
	tree := recommendationsTestTree(t, 1, 470, "grid", recommendationsSample(1))
	frames, focused := 0, false
	c, trace := popupClient(t, func(request popupRequest) map[string]any {
		if request.Method == "tree" {
			frames++
			if frames >= 3 {
				tree.Focus = "refresh"
				focused = true
			}
			return map[string]any{"result": tree}
		}
		if request.Method == "input" && !focused {
			t.Error("keyboard activation preceded observed focus")
		}
		if request.Method == "act" && (request.Params.Action != "focus" || request.Params.ID != "refresh" || request.Params.Key != "") {
			t.Error("refresh was pressed through automation instead of focusing its current ID")
		}
		if request.Method == "input" && (len(request.Params.Events) != 1 || request.Params.Events[0].Type != "key" || request.Params.Events[0].Key != "Enter") {
			t.Error("refresh did not send a real Enter key")
		}
		return popupOK()
	})
	c.window = 1
	if err := c.recommendationsRefresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if trace.count("act", "") != 1 || trace.count("input", "") != 1 || trace.count("tree", "") != 3 {
		t.Fatal("refresh replayed an action or did not wait for focus")
	}
}

func TestRecommendationsRefreshCannotActivateWithoutFocusBeforeParentDeadline(t *testing.T) {
	tree := recommendationsTestTree(t, 1, 470, "grid", recommendationsSample(1))
	c, trace := popupClient(t, func(request popupRequest) map[string]any {
		if request.Method == "tree" {
			return map[string]any{"result": tree}
		}
		return popupOK()
	})
	c.window = 1
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if err := c.recommendationsRefresh(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("missing observed focus escaped parent budget", err)
	}
	if trace.count("act", "") != 1 || trace.count("input", "") != 0 {
		t.Fatal("unfocused refresh was activated or focus action retried")
	}
}
