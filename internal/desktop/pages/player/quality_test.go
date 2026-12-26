package player

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/desktop/internal/playertest"
	"my-bilibili/internal/playback"
)

func newRealHarness(t *testing.T) *harness {
	t.Helper()
	h := newDanmakuHarness(t)
	t.Cleanup(h.view.Danmaku.Close)
	h.view.RealContent = true
	h.player.SetRealContent()
	h.player.Calls, h.player.Ticks = nil, 0
	h.ui.Close()
	h.ui = gui.NewTester(func() { h.view.RenderSized(gui.Current(), 800, 600) }, 800, 600)
	t.Cleanup(h.ui.Close)
	return h
}

func realVideoClick(t *testing.T, h *harness) {
	t.Helper()
	r := rect(t, h, "视频画面")
	h.ui.ClickAt(gui.Point{X: r.X + r.W/2, Y: r.Y + 20})
}

func TestRenderSizedIsPureAndLegacyRenderStillTicks(t *testing.T) {
	h := newHarness()
	builds, after := 0, 0
	h.ui.Close()
	h.player.Ticks = 0
	h.view.AfterTick = func() { after++ }
	h.ui = gui.NewTester(func() { builds++; h.view.Render() }, 1120, 760)
	h.ui.Advance(3 * playback.PollInterval)
	if builds != 1 || h.player.Ticks < 3 || after != h.player.Ticks || !h.ui.HasText("LOCAL PREVIEW") {
		t.Fatalf("legacy pump changed: builds=%d ticks=%d after=%d", builds, h.player.Ticks, after)
	}
	h.ui.Close()
	h.player.Ticks = 0
	h.ui = gui.NewTester(func() { h.view.RenderSized(gui.Current(), 800, 600) }, 1300, 900)
	t.Cleanup(h.ui.Close)
	for range 3 {
		h.refresh()
		h.ui.Advance(playback.PollInterval)
	}
	if h.player.Ticks != 0 || h.surfaceW != 752 || h.surfaceH != 423 || len(h.player.Calls) != 0 {
		t.Fatalf("pane presentation pumped work or used window size: ticks=%d surface=%vx%v calls=%v", h.player.Ticks, h.surfaceW, h.surfaceH, h.player.Calls)
	}
	if _, exists := h.ui.Find("画质"); exists {
		t.Fatal("default fixture gained quality controls")
	}
}

func TestQualityShowsRequestedAndAcceptedAndDispatchesExactChoice(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.SelectedQuality = "returned-high-exact"
	h.player.Current.ResolvingPart = h.player.Current.PlaybackPart
	h.refresh()
	for _, text := range []string{"实际画质：画质一", "请求画质：画质二", "正在切换画质…"} {
		rect(t, h, text)
	}
	if h.player.Ticks != 0 {
		t.Fatal("real paint pumped source")
	}
	click(t, h, "画质")
	if !access(t, h, "画质二 · 已请求").Selected || access(t, h, "画质一 · 当前播放").Selected {
		t.Fatal("pending quality was presented as accepted")
	}
	click(t, h, "画质一 · 当前播放")
	click(t, h, "画质")
	click(t, h, "画质二 · 已请求")
	wantCalls(t, h, playertest.Call{Name: "quality", Quality: "returned-low-exact"}, playertest.Call{Name: "quality", Quality: "returned-high-exact"})
	if h.view.qualityOpen.Peek() || h.player.Current.PlaybackQuality != "returned-low-exact" {
		t.Fatal("view changed accepted quality")
	}
	if h.ui.HasText("1080") || h.ui.HasText("720") || h.ui.HasText("returned-") {
		t.Fatal("view guessed labels from dimensions or exposed opaque IDs")
	}
}

func TestPictureAndDanmakuFitTheAcceptedPortraitQuality(t *testing.T) {
	h := newRealHarness(t)
	h.full = true
	s := &h.player.Current
	s.Qualities[1].Width, s.Qualities[1].Height = 1080, 1920
	s.SelectedQuality = s.Qualities[1].ID
	s.ResolvingPart = s.PlaybackPart
	h.refresh()
	landscape := rect(t, h, "Injected surface")
	if landscape.W != 800 || landscape.H != 450 || rect(t, h, "Danmaku overlay") != landscape {
		t.Fatal("pending selection changed the accepted picture or overlay", landscape)
	}
	s.PlaybackQuality, s.ResolvingPart = s.SelectedQuality, ""
	s.Playback.Generation++
	if err := h.view.Danmaku.Reset(s.Playback.Generation); err != nil {
		t.Fatal(err)
	}
	entries := []danmaku.Entry{{Mode: danmaku.FixedTop, Text: "竖屏弹幕", Color: 0xffffff}}
	if err := h.view.Danmaku.SetEntries(s.Playback.Generation, entries); err != nil {
		t.Fatal(err)
	}
	h.refresh()
	portrait := rect(t, h, "Injected surface")
	if portrait.H != 600 || portrait.W != 337.5 || portrait.X != (800-portrait.W)/2 || portrait.Y != 0 || rect(t, h, "Danmaku overlay") != portrait {
		t.Fatal("portrait video and danmaku did not fill the available height together", portrait)
	}
	if overlay := h.view.Danmaku.State(); overlay.Generation != s.Playback.Generation || overlay.Active != 1 {
		t.Fatal("portrait video lost its current comment", overlay)
	}
	h.full = false
	h.refresh()
	window := rect(t, h, "视频画面")
	picture := rect(t, h, "Injected surface")
	if picture.H != window.H || picture.W != window.H*9/16 || rect(t, h, "Danmaku overlay") != picture || h.view.Danmaku.State().Active != 1 {
		t.Fatal("leaving fullscreen lost portrait framing", window, picture)
	}
	wantCalls(t, h)
}

func TestPictureAndDanmakuFollowLateDisplayAspect(t *testing.T) {
	h := newRealHarness(t)
	h.full = true
	s := &h.player.Current
	s.Qualities[0].Width, s.Qualities[0].Height = 1440, 1080
	h.refresh()
	if picture := rect(t, h, "Injected surface"); picture.W != 800 || picture.H != 600 || rect(t, h, "Danmaku overlay") != picture {
		t.Fatal("missing quality fallback before display size was known", picture)
	}

	// Non-square pixels make this 1440 × 1080 stream a 16:9 picture.
	s.Playback.DisplayWidth, s.Playback.DisplayHeight = 1920, 1080
	h.refresh()
	picture := rect(t, h, "Injected surface")
	if picture != (gui.Rect{Y: 75, W: 800, H: 450}) || rect(t, h, "Danmaku overlay") != picture {
		t.Fatal("picture and overlay did not fit the display aspect together", picture)
	}
	if overlay := h.view.Danmaku.State(); overlay.Width != 800 || overlay.Height != 450 || overlay.Active != 1 {
		t.Fatal("active comment did not follow the resized picture", overlay)
	}
}

func TestQualityEligibilityAndSamePartPendingReplacement(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*app.State)
		enabled bool
	}{
		{"accepted paused", func(*app.State) {}, true},
		{"accepted loading", func(s *app.State) { s.Playback.State = playback.Loading }, true},
		{"accepted failure recovery", func(s *app.State) { s.Playback.State = playback.Failed }, true},
		{"same part pending", func(s *app.State) { s.ResolvingPart = s.PlaybackPart; s.SelectedQuality = "returned-high-exact" }, true},
		{"confirmed part resuming", func(s *app.State) { s.Resuming = true }, true},
		{"no detail", func(s *app.State) { s.DetailPhase = app.DetailLoading }, false},
		{"no accepted part", func(s *app.State) { s.PlaybackPart = "" }, false},
		{"no returned choices", func(s *app.State) { s.Qualities = nil }, false},
		{"other selected part", func(s *app.State) { s.SelectedPart = "part-2" }, false},
		{"other resolving part", func(s *app.State) { s.ResolvingPart = "part-2" }, false},
		{"ended", func(s *app.State) { s.Playback.State = playback.Ended }, false},
		{"closed", func(s *app.State) { s.Playback.State = playback.Closed }, false},
		{"closing", func(s *app.State) { s.Closing = true }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newRealHarness(t)
			test.change(&h.player.Current)
			h.refresh()
			if access(t, h, "画质").Disabled == test.enabled {
				t.Fatal("quality eligibility disagrees with accepted-part contract")
			}
			click(t, h, "画质")
			if h.view.qualityOpen.Peek() != test.enabled {
				t.Fatal("quality popup availability")
			}
			if !test.enabled {
				wantCalls(t, h)
				return
			}
			label := "画质二"
			if h.player.Current.SelectedQuality == "returned-high-exact" {
				label += " · 已请求"
			}
			click(t, h, label)
			wantCalls(t, h, playertest.Call{Name: "quality", Quality: "returned-high-exact"})
		})
	}
}

func TestQualityPopupRetiresOnUnavailablePartGenerationOrFixture(t *testing.T) {
	for _, change := range []func(*harness){
		func(h *harness) { h.player.Current.Playback.Generation++ },
		func(h *harness) { h.player.Current.PlaybackPart, h.player.Current.SelectedPart = "part-2", "part-2" },
		func(h *harness) { h.player.Current.Playback.State = playback.Ended },
		func(h *harness) { h.view.RealContent = false },
	} {
		h := newRealHarness(t)
		click(t, h, "画质")
		change(h)
		h.refresh()
		if h.view.qualityOpen.Peek() || h.ui.HasText("画质二") {
			t.Fatal("retired quality popup survived")
		}
		wantCalls(t, h)
	}
}

func TestQualityFailureKeepsAcceptedPlaybackAndTransportVisible(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Playback.State = playback.Playing
	h.player.Current.SelectionError = catalog.Network
	h.player.Current.SelectedQuality = "returned-high-exact"
	h.refresh()
	h.ui.Advance(4 * time.Second)
	h.refresh()
	if h.view.controlsHeld || h.view.now().Sub(h.view.lastActivity) < overlayDelay {
		t.Fatal("test did not isolate the failure visibility hold")
	}
	for _, text := range []string{"播放进度", "实际画质：画质一", "请求画质：画质二", "重试选择"} {
		rect(t, h, text)
	}
	if h.player.Current.Playback.State != playback.Playing || h.view.Danmaku.State().Active != 1 {
		t.Fatal("quality resolution failure disturbed accepted playback or comments")
	}
	wantCalls(t, h)
	click(t, h, "重试选择")
	wantCalls(t, h, playertest.Call{Name: "retry-selection"})
}

func realPopup(t *testing.T, h *harness, name string) {
	t.Helper()
	if h.view.partsOpen.Peek() != (name == "分集") || h.view.speedOpen.Peek() != (name == "播放速度") || h.view.danmakuOpen.Peek() != (name == "弹幕设置") || h.view.qualityOpen.Peek() != (name == "画质") {
		t.Fatalf("menus are not exclusive for %s: parts=%v speed=%v danmaku=%v quality=%v", name, h.view.partsOpen.Peek(), h.view.speedOpen.Peek(), h.view.danmakuOpen.Peek(), h.view.qualityOpen.Peek())
	}
}

func TestFourMenusKeyboardExclusivity(t *testing.T) {
	menus := []string{"分集", "播放速度", "弹幕设置", "画质"}
	for _, first := range menus {
		for _, second := range menus {
			if first == second {
				continue
			}
			t.Run(first+" to "+second, func(t *testing.T) {
				h := newRealHarness(t)
				click(t, h, second)
				click(t, h, second)
				h.view.setMenu(map[string]*gui.Signal[bool]{"分集": h.view.partsOpen, "播放速度": h.view.speedOpen, "弹幕设置": h.view.danmakuOpen, "画质": h.view.qualityOpen}[first])
				h.refresh()
				if !h.ui.Focused(second) {
					t.Fatal("test did not retain the target anchor's native focus")
				}
				h.ui.Key(0, gui.KeySpace)
				realPopup(t, h, second)
				h.ui.Advance(time.Second)
				wantCalls(t, h)
			})
		}
	}
}

func TestQualityMenuHoldsControlsEscapesAndSuppressesClickThrough(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Playback.State = playback.Playing
	h.refresh()
	realVideoClick(t, h)
	click(t, h, "画质")
	if !h.view.pendingClick.IsZero() {
		t.Fatal("opening quality retained a deferred video toggle")
	}
	// An anchor retains focus after opening. Clear it, then expose the same
	// popup state without an anchor focus hold, to isolate menu visibility.
	h.ui.Key(0, gui.KeyEscape)
	h.ui.ClickAt(gui.Point{})
	h.view.qualityOpen.Set(true)
	h.refresh()
	h.ui.MoveTo(gui.Point{})
	h.ui.Advance(4 * time.Second)
	h.refresh()
	if h.view.controlsHeld || !h.view.pendingClick.IsZero() || h.view.now().Sub(h.view.lastActivity) < overlayDelay {
		t.Fatal("open popup hold was not isolated from pointer, focus or delayed click")
	}
	rect(t, h, "播放进度")
	wantCalls(t, h)
	realVideoClick(t, h)
	h.ui.Advance(time.Second)
	realPopup(t, h, "")
	wantCalls(t, h)
	realVideoClick(t, h)
	h.ui.Advance(time.Second)
	wantCalls(t, h, playertest.Call{Name: "toggle"})
	h.player.Calls = nil
	h.full = true
	h.refresh()
	click(t, h, "画质")
	h.ui.Key(0, gui.KeyEscape)
	realPopup(t, h, "")
	if !h.full {
		t.Fatal("first Escape exited fullscreen")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.full {
		t.Fatal("second Escape did not exit fullscreen")
	}
	wantCalls(t, h)
}

func TestResumeDisablesSeekKeepsIntentAndRetiresCapture(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Resuming = true
	h.player.Current.Playback.Position = 2 * time.Second
	h.refresh()
	rect(t, h, "正在恢复播放进度…")
	if a := access(t, h, "播放进度"); !a.Disabled || a.Now != 2 {
		t.Fatalf("resume displayed an unsampled command target: %+v", a)
	}
	h.ui.Key(0, gui.KeyLeft)
	h.ui.Key(0, gui.KeyRight)
	click(t, h, "播放进度")
	wantCalls(t, h)
	click(t, h, "播放")
	h.player.Current.DesiredPlaying = true
	h.refresh()
	click(t, h, "暂停")
	wantCalls(t, h, playertest.Call{Name: "toggle"}, playertest.Call{Name: "toggle"})

	drag := newRealHarness(t)
	r := rect(t, drag, "播放进度")
	point := r.Center()
	drag.ui.Press(point, 0)
	if len(drag.player.Calls) != 1 || !drag.view.seek.pressed {
		t.Fatal("test did not capture seek")
	}
	drag.player.Current.Resuming = true
	drag.player.Current.Playback.Position = 3 * time.Second
	drag.refresh()
	if drag.view.seek.pressed || access(t, drag, "播放进度").Now != 3 {
		t.Fatal("resume retained a command-target drag sample")
	}
	drag.player.Current.Resuming = false
	drag.refresh()
	point.X += 40
	drag.ui.MoveTo(point)
	drag.ui.Release(point)
	drag.refresh()
	if len(drag.player.Calls) != 1 || access(t, drag, "播放进度").Now != 3 {
		t.Fatal("retired seek capture submitted after resume")
	}
}

func TestResumeHidesDanmakuWithoutChangingSamplesOrSettings(t *testing.T) {
	h := newRealHarness(t)
	before, settings := h.view.Danmaku.State(), h.view.Danmaku.Settings()
	if before.Active != 1 {
		t.Fatal("test did not establish a rendered comment")
	}
	h.player.Current.Resuming = true
	h.player.Current.Playback.Position = 0
	h.refresh()
	if _, shown := h.ui.Find("Danmaku overlay"); shown {
		t.Fatal("resume displayed the intermediate zero-position frame")
	}
	if !reflect.DeepEqual(h.view.Danmaku.State(), before) || h.view.Danmaku.Settings() != settings {
		t.Fatal("hiding fed a fabricated native sample or changed settings")
	}
	h.player.Current.Resuming = false
	h.player.Current.Playback.Position = 2 * time.Second
	h.refresh()
	rect(t, h, "Danmaku overlay")
	if h.view.Danmaku.State().Active != 1 || h.view.Danmaku.Settings() != settings {
		t.Fatal("confirmed native sample did not restore presentation")
	}
	wantCalls(t, h)
}

func TestResumeFailureHasOneExplicitPlaybackRetry(t *testing.T) {
	for _, otherFailure := range []bool{false, true} {
		h := newRealHarness(t)
		h.player.Current.ResumeError = catalog.Timeout
		if otherFailure {
			h.player.Current.Playback.State, h.player.Current.Playback.Error = playback.Failed, playback.Media
			h.player.Current.PlaybackRetryError = catalog.Network
		}
		h.refresh()
		rect(t, h, "播放进度恢复未完成，播放保持暂停。")
		count := 0
		for _, a := range h.ui.AccessAll() {
			if a.Role == gui.RoleButton && a.Name == "重试播放" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("playback retry controls=%d", count)
		}
		h.ui.Advance(time.Second)
		wantCalls(t, h)
		click(t, h, "重试播放")
		wantCalls(t, h, playertest.Call{Name: "retry-playback"})
	}
}

func TestDanmakuLoaderFailuresHaveIndependentExplicitRetry(t *testing.T) {
	h := newRealHarness(t)
	retries := 0
	h.view.RetryDanmaku = func() error { retries++; return errors.New("private retry error sentinel") }
	h.view.DanmakuPrefetchError = catalog.InvalidResponse
	h.refresh()
	if _, shown := h.ui.Find("重试弹幕"); shown || h.ui.HasText("预加载") {
		t.Fatal("background prefetch failure covered the video or flagged current comments")
	}
	if _, marked := h.ui.Find("弹幕加载失败"); marked {
		t.Fatal("prefetch failure flagged current comments")
	}
	click(t, h, "弹幕设置")
	if !h.ui.HasText("弹幕预加载未完成，返回的数据格式异常。") || h.ui.HasText("当前弹幕加载未完成") || h.view.Danmaku.State().Active != 1 {
		t.Fatal("prefetch failure hid or misrepresented current comments")
	}
	if r := rect(t, h, "重试弹幕"); r.W > 120 || r.X < 0 || r.Y < 0 || r.X+r.W > 800 || r.Y+r.H > 600 {
		t.Fatalf("retry did not fit the settings popup: %+v", r)
	}
	h.ui.Advance(time.Second)
	if retries != 0 {
		t.Fatal("painting retried loader")
	}
	click(t, h, "重试弹幕")
	if retries != 1 || !h.ui.HasText("弹幕重试未完成") || h.ui.HasText("private retry error sentinel") || h.view.lastError != playback.NoError {
		t.Fatal("danmaku retry failed privacy or changed playback error")
	}
	h.view.DanmakuPrefetchError = catalog.Network
	h.refresh()
	if !h.ui.HasText("网络暂时不可用") {
		t.Fatal("new prefetch error was masked by an earlier retry")
	}
	h.view.DanmakuPrefetchError = catalog.None
	h.refresh()
	if _, shown := h.ui.Find("重试弹幕"); shown || h.ui.HasText("弹幕重试未完成") {
		t.Fatal("recovered segment kept a stale retry error")
	}
	h.ui.Key(0, gui.KeyEscape)
	h.view.DanmakuError = catalog.Timeout
	h.refresh()
	if _, shown := h.ui.Find("重试弹幕"); shown || h.ui.HasText("当前弹幕加载未完成") {
		t.Fatal("current segment error covered the video")
	}
	rect(t, h, "弹幕加载失败")
	click(t, h, "弹幕设置")
	if !h.ui.HasText("当前弹幕加载未完成") || h.ui.HasText("弹幕预加载未完成") {
		t.Fatal("current and prefetch failures were conflated")
	}
	h.view.RetryDanmaku = nil
	h.refresh()
	if !access(t, h, "重试弹幕").Disabled {
		t.Fatal("nil retry callback enabled")
	}
	h.view.RetryDanmaku = func() error { retries++; return nil }
	h.player.Current.Closing = true
	h.refresh()
	if _, shown := h.ui.Find("重试弹幕"); shown || !access(t, h, "弹幕设置").Disabled {
		t.Fatal("closing loader left the retry menu available")
	}
	click(t, h, "弹幕设置")
	if retries != 1 {
		t.Fatal("disabled retry ran")
	}
	wantCalls(t, h)
}

func TestRealCopyAndErrorsNeverExposeOpaqueValues(t *testing.T) {
	h := newRealHarness(t)
	if !h.ui.HasText("视频详情") || !h.ui.HasText("测试视频") || h.ui.HasText("LOCAL PREVIEW") {
		t.Fatal("real page uses fixture headings")
	}
	h.player.Err = catalog.QualityUnavailable
	click(t, h, "画质")
	click(t, h, "画质二")
	rect(t, h, "所选画质暂不可用。")
	if h.player.Current.PlaybackQuality != "returned-low-exact" {
		t.Fatal("failed selection claimed a new accepted quality")
	}
	sentinel := "private-error-https://invalid.local/secret"
	h.player.Current.DetailPhase = app.DetailFailed
	h.player.Current.DetailError = catalog.Code(sentinel)
	h.player.Current.SelectionError = catalog.Code(sentinel)
	h.player.Current.PlaybackRetryError = catalog.Code(sentinel)
	h.player.Current.Playback.State, h.player.Current.Playback.Error = playback.Failed, playback.ErrorCode(sentinel)
	h.view.lastError = playback.ErrorCode(sentinel)
	h.view.lastContentError = catalog.Code(sentinel)
	h.view.DanmakuError, h.view.DanmakuPrefetchError = catalog.Code(sentinel), catalog.Code(sentinel)
	h.player.Current.PlaybackQuality, h.player.Current.SelectedQuality = app.QualityID(sentinel), app.QualityID(sentinel+"2")
	h.refresh()
	if strings.Contains(strings.Join(h.ui.Texts(), " "), sentinel) {
		t.Fatal("real UI exposed an arbitrary error or opaque quality identity")
	}
	if !h.ui.HasText("实际画质：暂不可用") || !h.ui.HasText("请求画质：暂不可用") {
		t.Fatal("missing choice gained an invented label")
	}
}

func TestRealControlsWrapWithinPaneAndQualityPopupFits(t *testing.T) {
	h := newRealHarness(t)
	h.ui.Close()
	h.ui = gui.NewTester(func() { h.view.RenderSized(gui.Current(), 540, 500) }, 800, 600)
	t.Cleanup(h.ui.Close)
	video := rect(t, h, "视频画面")
	for _, label := range []string{"播放", "下一集", "分集", "播放速度", "播放模式", "画质", "静音", "音量", "全屏", "弹幕设置", "播放进度"} {
		a := access(t, h, label)
		if a.Bounds.W < 28 || a.Bounds.H < 28 || !a.Focusable || a.Offscreen || a.Bounds.X < video.X || a.Bounds.X+a.Bounds.W > video.X+video.W+1 || a.Bounds.Y+a.Bounds.H > video.Y+video.H+1 {
			t.Fatalf("control outside player pane: %s %+v video=%+v", label, a, video)
		}
	}
	click(t, h, "画质")
	for _, label := range []string{"画质一 · 当前播放", "画质二"} {
		a := access(t, h, label)
		if a.Bounds.X < 0 || a.Bounds.Y < 0 || a.Bounds.X+a.Bounds.W > 800 || a.Bounds.Y+a.Bounds.H > 600 {
			t.Fatalf("quality option outside window: %+v", a)
		}
	}
}

func TestPlaybackModeSwitchesShareOnePopover(t *testing.T) {
	h := newRealHarness(t)
	click(t, h, "播放模式")
	for _, label := range []string{"自动播放下一集", "末集后播放推荐视频", "单集循环（优先）"} {
		if node := access(t, h, label); node.Role != gui.RoleSwitch || !node.Focusable || node.Offscreen {
			t.Fatalf("unreachable mode: %s %+v", label, node)
		}
		click(t, h, label)
	}
	if h.player.Current.Modes != (app.PlaybackModes{NextPart: true, NextVideo: true, Loop: true}) {
		t.Fatal("switches did not retain independent settings")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.view.BlocksCommands() || !h.ui.HasText("循环") {
		t.Fatal("mode popup retained focus or lost loop indicator")
	}
}

func TestVolumeTrackIsCenteredOnSpeaker(t *testing.T) {
	h := newRealHarness(t)
	h.ui.Advance(time.Second / 2)
	volume := rect(t, h, "音量")
	speaker := rect(t, h, "静音")
	// Sample the unfilled track away from the thumb at 20% volume. Checking
	// the hit target alone misses a track displaced by tick marks.
	x, y := int(volume.X+volume.W*3/4), int(speaker.Y+speaker.H/2)
	img := h.ui.Image()
	for _, row := range []int{y - 2, y + 1} {
		if int(img.RGBAAt(x, row).R)-int(img.RGBAAt(x, y+8).R) < 25 {
			t.Fatalf("volume rail missing at row %d around speaker center %d", row, y)
		}
	}
}

func TestPlayerPopoversClearSeekBar(t *testing.T) {
	h := newRealHarness(t)
	h.view.DanmakuError = catalog.InvalidResponse
	h.view.RetryDanmaku = func() error { return nil }
	h.refresh()
	seek := rect(t, h, "播放进度")
	for _, menu := range []string{"弹幕设置", "画质", "播放速度", "播放模式", "分集"} {
		click(t, h, menu)
		var panel gui.Rect
		for _, node := range h.ui.AccessAll() {
			if node.Role == gui.RolePopup {
				panel = node.Bounds
			}
		}
		if panel.H == 0 || panel.Y+panel.H > seek.Y {
			t.Fatalf("%s popup %v should fit above seek bar %v", menu, panel, seek)
		}
		if menu == "弹幕设置" {
			retry := rect(t, h, "重试弹幕")
			if retry.Y+retry.H > panel.Y+panel.H || access(t, h, "显示弹幕").Role != gui.RoleSwitch {
				t.Fatalf("danmaku settings or retry clipped: %v in %v", retry, panel)
			}
		}
		h.ui.Key(0, gui.KeyEscape)
	}
}

func TestPointerMuteThenSpaceControlsPlayback(t *testing.T) {
	h := newRealHarness(t)
	click(t, h, "静音")
	h.ui.Key(0, gui.KeySpace)
	wantCalls(t, h, playertest.Call{Name: "mute"}, playertest.Call{Name: "toggle"})
	if err := h.ui.Focus("静音"); err != nil {
		t.Fatal(err)
	}
	h.ui.Key(0, gui.KeySpace)
	wantCalls(t, h, playertest.Call{Name: "mute"}, playertest.Call{Name: "toggle"}, playertest.Call{Name: "mute"})
}

func TestPlayerMenuOwnsArrows(t *testing.T) {
	h := newRealHarness(t)
	click(t, h, "播放速度")
	h.ui.Key(0, gui.KeyDown)
	h.ui.Key(0, gui.KeyRight)
	wantCalls(t, h)
	h.ui.Key(0, gui.KeyEnter)
	wantCalls(t, h, playertest.Call{Name: "rate", Value: 1.25})
	h.player.Calls = nil
	click(t, h, "画质")
	h.ui.Key(0, gui.KeyDown)
	h.ui.Key(0, gui.KeyLeft)
	h.ui.Key(0, gui.KeyEscape)
	wantCalls(t, h)
	h.ui.Key(0, gui.KeyRight)
	wantCalls(t, h, playertest.Call{Name: "seek", Value: 6})
}

func TestPlaybackStateAndDanmakuSwitch(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Playback.State = playback.Paused
	h.refresh()
	click(t, h, "分集")
	if !h.ui.HasText("P1 · 第一集 · 已暂停") {
		t.Fatal("wrong paused part")
	}
	h.ui.Key(0, gui.KeyEscape)
	before := h.view.Danmaku.Settings()
	click(t, h, "切换弹幕")
	before.Visible = !before.Visible
	if h.view.Danmaku.Settings() != before || h.view.menuOpen() || len(h.player.Calls) != 0 {
		t.Fatal("toggle affected settings or playback")
	}
	h.player.Current.Playback.State = playback.Ended
	h.refresh()
	click(t, h, "分集")
	if !h.ui.HasText("P1 · 第一集 · 已播完") {
		t.Fatal("wrong ended part")
	}
}

func TestFocusedPartDoesNotNeedTwoEscapes(t *testing.T) {
	h := newRealHarness(t)
	if err := h.ui.Focus("分集"); err != nil {
		t.Fatal(err)
	}
	h.ui.Key(0, gui.KeyEnter)
	h.ui.Advance(time.Second)
	if !h.view.menuOpen() {
		t.Fatal("parts menu did not open")
	}
	h.ui.Key(0, gui.KeyEscape)
	if h.view.menuOpen() || !h.ui.Focused("分集") {
		t.Fatal("Escape should close the parts menu and restore its trigger")
	}
}

func TestSeekHoverDoesNotSeek(t *testing.T) {
	h := newRealHarness(t)
	h.player.Current.Playback.Duration = 2 * time.Hour
	h.refresh()
	r := rect(t, h, "播放进度")
	for _, tc := range []struct {
		x     float32
		label string
	}{{r.X + 1, "00:00"}, {r.Center().X, "1:00:00"}, {r.X + r.W - 1, "2:00:00"}} {
		h.ui.MoveTo(gui.Point{X: tc.x, Y: r.Center().Y})
		h.ui.Frame()
		if !slices.Contains(h.ui.Texts(), tc.label) || len(h.player.Calls) != 0 {
			t.Fatalf("missing preview %s", tc.label)
		}
	}
	h.ui.MoveTo(gui.Point{})
	h.ui.Frame()
	if slices.Contains(h.ui.Texts(), "2:00:00") {
		t.Fatal("preview outlived hover")
	}
}
