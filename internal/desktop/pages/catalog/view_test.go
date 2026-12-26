package catalogview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

type fakeController struct {
	state catalog.SearchState
	calls []string
	err   error
}

func (f *fakeController) State() catalog.SearchState {
	s := f.state
	s.Results = slices.Clone(s.Results)
	return s
}
func (f *fakeController) SearchWithOptions(query string, options catalog.SearchOptions) error {
	value, err := catalog.ValidateQuery(query)
	if err != nil {
		return err
	}
	f.calls = append(f.calls, "search:"+value)
	if f.err != nil {
		return f.err
	}
	f.state = catalog.SearchState{Query: value, Options: options, Phase: catalog.SearchLoading, Generation: f.state.Generation + 1}
	return nil
}
func (f *fakeController) NextPage() error {
	f.calls = append(f.calls, "next")
	if f.err == nil {
		f.state.LoadingMore = true
	}
	return f.err
}
func (f *fakeController) Retry() error { f.calls = append(f.calls, "retry"); return f.err }

type fakeCovers struct {
	drawn  map[string]bool
	builds int
}

func (f *fakeCovers) CachedCover(string) *gui.Bitmap { return nil }

func (f *fakeCovers) Render(c *gui.Context, id string, w, h float32) {
	f.drawn[id] = true
	f.builds++
	gui.Box().Style(style.Width(w), style.Height(h), style.Background(style.Palette.Surface))
}

type harness struct {
	view          *View
	controller    *fakeController
	covers        *fakeCovers
	ui            *gui.Tester
	visible       *gui.Signal[bool]
	opened        []catalog.Entry
	width, height float32
}

func newHarness(t *testing.T, state catalog.SearchState) *harness {
	t.Helper()
	h := &harness{controller: &fakeController{state: state}, covers: &fakeCovers{drawn: map[string]bool{}}, width: 280, height: 500}
	v, err := New(h.controller, func(e catalog.Entry) error { h.opened = append(h.opened, e); return h.controller.err }, h.covers)
	if err != nil {
		t.Fatal(err)
	}
	h.view = v
	h.visible = gui.NewSignal(true)
	h.ui = gui.NewTester(func() {
		gui.Show(h.visible, func() {
			h.view.Render(gui.Current(), h.width, h.height)
			h.view.VisibleCoverIDs()
		})
	}, 800, 600)
	t.Cleanup(h.ui.Close)
	return h
}
func (h *harness) refresh() {
	h.view.Refresh()
	h.ui.Frame()
}
func click(t *testing.T, h *harness, label string) {
	t.Helper()
	if err := h.ui.Click(label); err != nil {
		t.Fatal(err)
	}
}
func summary(n int) catalog.Summary {
	return catalog.Summary{ID: catalog.VideoID(fmt.Sprintf("BV%010d", n)), Title: fmt.Sprintf("原创测试视频 %d", n), Creator: "测试作者", CoverID: fmt.Sprintf("cover-%d", n)}
}

func TestSafeErrorsAndRetiredActions(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchReady, Results: []catalog.Summary{summary(1)}})
	h.controller.err = errors.New("https://secret.invalid/SERVER_SENTINEL")
	click(t, h, "播放视频")
	if !h.ui.HasText("当前内容暂不可用，请重试。") || strings.Contains(h.view.actionError, "SERVER_SENTINEL") || strings.Contains(fmt.Sprint(h.ui.Texts(), h.ui.AccessAll()), "SERVER_SENTINEL") {
		t.Fatal("unsafe source error")
	}
	h.controller.err = catalog.Code("PRIVATE_CODE_SENTINEL")
	click(t, h, "播放视频")
	if strings.Contains(h.view.actionError, "PRIVATE_CODE_SENTINEL") {
		t.Fatal("unsafe code retained")
	}
	before := len(h.controller.calls)
	h.view.Close()
	h.ui.Frame()
	if len(h.controller.calls) != before || h.view.controller != nil || h.view.covers != nil || h.view.open != nil || len(h.view.VisibleCoverIDs()) != 0 ||
		h.view.Search("new") != catalog.Closed || h.view.Open(catalog.Entry{}) != catalog.Closed {
		t.Fatal("retirement retained actions or references")
	}
	closed := newHarness(t, catalog.SearchState{Phase: catalog.SearchClosed})
	if closed.view.AcceptsInput() {
		t.Fatal("closed state accepted input")
	}
}

func TestSearchLoadingEmptyAppendRetryAndPageBounds(t *testing.T) {
	for _, tc := range []struct {
		state catalog.SearchState
		text  string
	}{
		{catalog.SearchState{Phase: catalog.SearchLoading}, "正在搜索…"},
		{catalog.SearchState{Phase: catalog.SearchReady}, "没有找到相关视频。"},
		{catalog.SearchState{Phase: catalog.SearchFailed, Error: catalog.Restricted}, "当前内容受限，暂时无法查看。"},
		{catalog.SearchState{Phase: catalog.SearchFailed, Error: catalog.LoginRequired}, "需要登录后才能查看此内容。"},
		{catalog.SearchState{Phase: catalog.SearchFailed, Error: catalog.SessionExpired}, "登录已失效，请重新登录。"},
		{catalog.SearchState{Phase: catalog.SearchFailed, Error: catalog.VerificationRequired}, "服务需要进一步验证。"},
	} {
		h := newHarness(t, tc.state)
		if !h.ui.HasText(tc.text) {
			t.Fatalf("missing state %s", tc.text)
		}
	}
	state := catalog.SearchState{Phase: catalog.SearchReady, Results: []catalog.Summary{summary(1)}, Page: 1, TotalPages: 3, LoadingMore: true}
	h := newHarness(t, state)
	if !h.ui.HasText("原创测试视频 1") || !h.ui.HasText("正在加载更多…") {
		t.Fatal("append removed accepted rows")
	}
	pending, ok := h.ui.Find("搜索结果")
	if !ok {
		t.Fatal("missing search viewport")
	}
	if _, ok := h.ui.AccessByRole(gui.RoleButton, "加载更多"); ok {
		t.Fatal("offered a duplicate request while loading")
	}
	h.controller.state.LoadingMore = false
	h.controller.state.Phase = catalog.SearchFailed
	h.controller.state.Error = catalog.Network
	h.refresh()
	if !h.ui.HasText("原创测试视频 1") {
		t.Fatal("failed append removed rows")
	}
	if h.ui.HasText("已加载全部结果") || h.ui.HasExactText("加载更多") {
		t.Fatal("failed append still shows the normal pagination footer")
	}
	click(t, h, "重试加载更多")
	if !slices.Equal(h.controller.calls, []string{"retry"}) {
		t.Fatal("wrong retry")
	}
	h.controller.calls = nil
	h.controller.state.Phase = catalog.SearchReady
	h.controller.state.Error = catalog.None
	h.refresh()
	if ready, ok := h.ui.Find("搜索结果"); !ok || ready != pending {
		t.Fatalf("loading next page changed viewport from %+v to %+v", ready, pending)
	}
	click(t, h, "加载更多")
	if !slices.Equal(h.controller.calls, []string{"next"}) {
		t.Fatal("next page not dispatched")
	}
	h.controller.calls = nil
	h.controller.state.LoadingMore = false
	h.controller.state.AtLimit = true
	h.refresh()
	if h.ui.HasExactText("加载更多") || !h.ui.HasText("已达加载上限") {
		t.Fatal("limit not preserved")
	}
	h.controller.state.AtLimit = false
	h.controller.state.Page = 3
	h.refresh()
	if h.ui.HasExactText("加载更多") || !h.ui.HasText("已加载全部结果") {
		t.Fatal("past final page")
	}
}

func TestSearchCanLoadVideosAfterFilteredFirstPage(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchReady, Page: 1, TotalPages: 2})
	click(t, h, "加载更多")
	if !slices.Equal(h.controller.calls, []string{"next"}) || !h.ui.HasText("正在加载更多…") || h.ui.HasText("没有找到相关视频。") {
		t.Fatal("filtered page blocked the next search page")
	}
	h.controller.state = catalog.SearchState{Phase: catalog.SearchReady, Page: 2, TotalPages: 2, Results: []catalog.Summary{summary(2)}}
	h.refresh()
	if !h.ui.HasText("原创测试视频 2") {
		t.Fatal("missing video from the second page")
	}
}

func TestSearchEmptyPageDefersNoMatchesUntilLastPage(t *testing.T) {
	for _, tc := range []struct {
		options catalog.SearchOptions
		final   string
		edit    bool
	}{
		{catalog.SearchOptions{Duration: 2, Category: 4}, "没有符合筛选条件的视频。", false},
		{catalog.SearchOptions{Order: catalog.ByViews}, "没有找到相关视频。", true},
		{catalog.SearchOptions{Creators: true}, "没有找到相关 UP 主。", true},
	} {
		t.Run(tc.final, func(t *testing.T) {
			h := newHarness(t, catalog.SearchState{Phase: catalog.SearchLoading, Query: "旅行", Options: tc.options})
			h.view.EditQuery = func(string) {}
			state := &h.controller.state
			state.Phase, state.Page, state.TotalPages = catalog.SearchReady, 1, 2
			h.refresh()
			if !h.ui.HasText("本页暂无结果，可继续加载。") || h.ui.HasText(tc.final) || h.ui.HasText("修改关键词") {
				t.Fatal("first page should invite pagination, not conclude the search", h.ui.Texts())
			}
			click(t, h, "加载更多")
			if !slices.Equal(h.controller.calls, []string{"next"}) || !h.ui.HasText("正在加载更多…") || h.ui.HasText(tc.final) || h.ui.HasText("可继续加载") {
				t.Fatal("pending page should only show loading feedback", h.ui.Texts())
			}
			state.Page, state.LoadingMore = 2, false
			h.refresh()
			if !h.ui.HasText(tc.final) || h.ui.HasExactText("加载更多") || h.ui.HasText("修改关键词") != tc.edit || h.ui.HasText("清除筛选") == tc.edit {
				t.Fatal("last empty page offered the wrong recovery", h.ui.Texts())
			}
		})
	}
}

func TestSearchEmptyAtLimitDoesNotOfferAnotherPage(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchReady, Query: "旅行", Page: 50, TotalPages: 60, AtLimit: true})
	if !h.ui.HasText("已加载的页面中暂无结果。") || !h.ui.HasText("已达加载上限") || h.ui.HasExactText("加载更多") {
		t.Fatal(h.ui.Texts())
	}
}

func TestSearchScrollStopsWhilePendingOrFailed(t *testing.T) {
	state := catalog.SearchState{Phase: catalog.SearchReady, Query: "旅行", Page: 1, TotalPages: 3}
	for i := range 20 {
		state.Results = append(state.Results, summary(i))
	}
	h := newHarness(t, state)
	scroll := func(delta float32) {
		list, ok := h.ui.Find("搜索结果")
		if !ok {
			t.Fatal("missing results")
		}
		h.ui.Scroll(list.Center(), 0, delta)
		h.ui.Frame()
	}
	scroll(5000)
	if !slices.Equal(h.controller.calls, []string{"next"}) || !h.ui.HasText("正在加载更多…") {
		t.Fatal("scroll did not request the next page", h.controller.calls)
	}
	scroll(-5000)
	scroll(5000)
	h.controller.state.LoadingMore = false
	h.controller.state.Error = catalog.Network
	h.controller.state.Phase = catalog.SearchFailed
	h.refresh()
	scroll(-5000)
	scroll(5000)
	click(t, h, "重试加载更多")
	if !slices.Equal(h.controller.calls, []string{"next", "retry"}) {
		t.Fatal("repeated request or missing explicit retry", h.controller.calls)
	}
	h.controller.state = state
	h.refresh()
	scroll(-5000)
	h.view.Hide()
	scroll(5000)
	if len(h.controller.calls) != 2 {
		t.Fatal("hidden search requested another page")
	}
}

type overlappingPages struct{}

func (overlappingPages) SearchWithOptions(_ context.Context, _ string, page int, _ catalog.SearchOptions) (catalog.Page, error) {
	result := catalog.Page{Number: page, TotalPages: 3, TotalResults: 1100}
	start, end := 0, 20
	if page == 2 {
		start, end = 19, 1001
	}
	for i := start; i < end; i++ {
		row := summary(i)
		row.Duration = time.Minute
		result.Videos = append(result.Videos, row)
	}
	return result, nil
}

func TestSearchScrollAppendsUniqueResultsToLimit(t *testing.T) {
	b, err := catalog.NewBrowser(overlappingPages{})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { b.Close(); <-b.Done() }()
	v, err := New(b, func(catalog.Entry) error { return nil }, &fakeCovers{drawn: map[string]bool{}})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.Search("旅行"); err != nil {
		t.Fatal(err)
	}
	ui := gui.NewTester(func() { v.Render(gui.Current(), 800, 600) }, 800, 600)
	defer ui.Close()
	settle := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for b.Busy() {
			if time.Now().After(deadline) {
				t.Fatal("search did not finish")
			}
			b.Tick()
			time.Sleep(time.Millisecond)
		}
		v.Refresh()
		ui.Frame()
	}
	settle()
	if !ui.HasText("已加载 20 条") || b.Busy() {
		t.Fatal("initial mount did not stop after the first page")
	}
	list, ok := ui.Find("搜索结果")
	if !ok {
		t.Fatal("missing results")
	}
	ui.Scroll(list.Center(), 0, 5000)
	ui.Frame()
	settle()
	rows := v.rows.Peek()
	if len(rows) != 1000 || rows[20].video.ID != summary(20).ID || rows[999].video.ID != summary(999).ID || !ui.HasText("已达加载上限") {
		t.Fatalf("unexpected append: %d rows, page %d, error %v", len(rows), b.State().Page, b.State().Error)
	}
	ui.Scroll(list.Center(), 0, 200000)
	ui.Frame()
	if b.Busy() || b.State().Page != 2 {
		t.Fatal("requested another page at the limit")
	}
}

func TestViewportDemandPaneSizeAndStableResults(t *testing.T) {
	state := catalog.SearchState{Phase: catalog.SearchReady, Query: "original", Page: 1, TotalPages: 2}
	for i := range 50 {
		state.Results = append(state.Results, summary(i))
	}
	h := newHarness(t, state)
	first := h.view.VisibleCoverIDs()
	if len(first) == 0 || len(first) > 6 || len(first) >= len(h.covers.drawn) {
		t.Fatalf("overscan or nonviewport demand: visible %d built %d", len(first), len(h.covers.drawn))
	}
	first[0] = "mutated"
	if h.view.VisibleCoverIDs()[0] == "mutated" {
		t.Fatal("visible demand aliases view")
	}
	for _, dark := range []bool{false, true} {
		h.ui.SetDark(dark)
		h.ui.Frame()
		for _, label := range []string{"播放视频", "加载更多"} {
			info, ok := h.ui.AccessNamed(label)
			if !ok || info.Bounds.W < 28 || info.Bounds.H < 28 || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > h.width+1 {
				t.Fatalf("pane bounds %s %+v", label, info)
			}
		}
	}
	before := slices.Clone(h.view.VisibleCoverIDs())
	info, ok := h.ui.AccessNamed("播放视频")
	if !ok {
		t.Fatal("row action missing")
	}
	h.ui.Scroll(gui.Point{X: info.Bounds.X + 10, Y: info.Bounds.Y + 10}, 0, 700)
	h.ui.Frame()
	after := h.view.VisibleCoverIDs()
	if len(after) == 0 || slices.Equal(before, after) {
		t.Fatal("viewport did not follow native scroll")
	}
	if len(h.controller.calls) != 0 || len(h.opened) != 0 {
		t.Fatal("scroll initiated content action")
	}
	h.view.Hide()
	if len(h.view.VisibleCoverIDs()) != 0 {
		t.Fatal("hidden pane retained demand")
	}
	h.visible.Set(false)
	h.refresh()
	if h.ui.HasText("播放视频") || len(h.view.VisibleCoverIDs()) != 0 {
		t.Fatal("unmounted pane retained results")
	}
	h.visible.Set(true)
	h.ui.Frame()
	if len(h.view.VisibleCoverIDs()) == 0 || !slices.Equal(h.view.VisibleCoverIDs(), after) {
		t.Fatal("shown pane did not restore viewport")
	}
	h.controller.state.Results = nil
	h.controller.state.Query = "another"
	h.controller.state.Phase = catalog.SearchLoading
	h.refresh()
	if len(h.view.VisibleCoverIDs()) != 0 {
		t.Fatal("new search retained previous demand")
	}
}

func TestResultFocusAndScrollSurviveRefreshAndReturn(test *testing.T) {
	state := catalog.SearchState{Phase: catalog.SearchReady, Query: "original", Page: 1, TotalPages: 2}
	for index := range 50 {
		state.Results = append(state.Results, summary(index))
	}
	screen := newHarness(test, state)
	screen.ui.Scroll(gui.Point{X: 100, Y: 200}, 0, 690)
	click(test, screen, "播放视频")
	if len(screen.opened) != 1 || !screen.ui.Focused("播放视频") {
		test.Fatal("result was not activated")
	}
	chosen := screen.opened[0]
	visible := screen.view.VisibleCoverIDs()
	builds := screen.covers.builds
	screen.refresh()
	screen.controller.state.Results = append(screen.controller.state.Results, summary(50))
	screen.refresh()
	if screen.covers.builds != builds || !screen.ui.Focused("播放视频") {
		test.Fatal("refresh or append rebuilt a mounted row")
	}
	screen.view.Hide()
	screen.visible.Set(false)
	screen.ui.Frame()
	if !screen.view.RestoreResult(catalog.VideoID(chosen.ID)) {
		test.Fatal("restore rejected result")
	}
	screen.visible.Set(true)
	screen.ui.Frame()
	if !slices.Equal(screen.view.VisibleCoverIDs(), visible) || !screen.ui.Focused("播放视频") {
		test.Fatal("return lost result focus or viewport")
	}
	screen.ui.Key(0, gui.KeySpace)
	if len(screen.opened) != 2 || screen.opened[1] != chosen {
		test.Fatal("restored focus did not open the same result")
	}
	if err := screen.view.Search("original"); err != nil {
		test.Fatal(err)
	}
	screen.ui.Frame()
	if len(screen.view.VisibleCoverIDs()) != 0 || !screen.ui.HasText("正在搜索…") {
		test.Fatal("same query retained prior results")
	}
	screen.controller.state = state
	screen.refresh()
	if ids := screen.view.VisibleCoverIDs(); len(ids) == 0 || ids[0] != summary(0).CoverID {
		test.Fatalf("new search did not start at the top: visible=%v scroll=%v", ids, screen.view.scroll.Y())
	}
	if len(screen.ui.Untracked()) != 0 || len(screen.ui.OwnedWrites()) != 0 {
		test.Fatalf("catalog binding diagnostics: untracked=%v writes=%v", screen.ui.Untracked(), screen.ui.OwnedWrites())
	}
}

func TestResultReturnAfterResize(test *testing.T) {
	state := catalog.SearchState{Phase: catalog.SearchReady, Query: "original"}
	for index := range 30 {
		state.Results = append(state.Results, summary(index))
	}
	screen := newHarness(test, state)
	screen.ui.Scroll(gui.Point{X: 100, Y: 200}, 0, 690)
	var target gui.Rect
	for _, button := range screen.ui.AccessAll() {
		if button.Name == "播放视频" && button.Focusable && button.Bounds.H >= 28 {
			target = button.Bounds
		}
	}
	screen.ui.ClickAt(target.Center())
	if len(screen.opened) != 1 {
		test.Fatal("could not open the bottom visible result")
	}
	chosen := screen.opened[0]
	for index, height := range []float32{screen.height, 300} {
		screen.view.Hide()
		screen.visible.Set(false)
		screen.ui.Frame()
		screen.height = height
		screen.view.RestoreResult(catalog.VideoID(chosen.ID))
		screen.visible.Set(true)
		screen.ui.Frame()
		buttons := screen.ui.AccessAll()
		focused := slices.IndexFunc(buttons, func(button gui.AccessInfo) bool { return button.Name == "播放视频" && button.Focused })
		if focused < 0 || buttons[focused].Bounds.H < 28 {
			test.Fatalf("focused result is not visible at height %v", height)
		}
		if index == 0 && buttons[focused].Bounds.Y != target.Y {
			test.Fatal("same-size return moved the result")
		}
		screen.ui.Key(0, gui.KeyEnter)
		if len(screen.opened) != index+2 || screen.opened[index+1] != chosen {
			test.Fatal("return activated a different search result")
		}
	}
}

func TestResultCallbackUsesCopiedCanonicalEntry(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchReady, Results: []catalog.Summary{summary(7)}})
	click(t, h, "播放视频")
	if len(h.opened) != 1 || h.opened[0].Kind != catalog.BVEntry || h.opened[0].ID != "BV0000000007" || h.opened[0].Page != 0 {
		t.Fatalf("wrong result identity %+v", h.opened)
	}
	if _, err := New(nil, func(catalog.Entry) error { return nil }, h.covers); err != catalog.Invalid {
		t.Fatal(err)
	}
}

func TestNavigationCallbackCanRetireItsView(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchReady, Results: []catalog.Summary{summary(1), summary(2)}})
	h.view.open = func(catalog.Entry) error { h.view.Close(); return nil }
	h.ui.Frame()
	click(t, h, "播放视频")
	h.ui.Frame()
	if !h.view.closed || h.view.covers != nil || h.view.controller != nil {
		t.Fatal("navigation did not retire view")
	}
}

func TestCommittedQueryAndFiltersSurvivePagination(t *testing.T) {
	a, b := summary(1), summary(2)
	a.Duration, b.Duration = time.Minute, 11*time.Minute
	a.Views, b.Views = 2, 4
	h := newHarness(t, catalog.SearchState{Query: "测试", Phase: catalog.SearchReady, Page: 1, TotalPages: 2, Results: []catalog.Summary{a, b}})
	if !h.ui.HasText("「测试」") || !h.ui.HasText("11:00") {
		t.Fatal("no committed query or duration")
	}
	click(t, h, "综合排序")
	click(t, h, "最多播放")
	click(t, h, "全部时长")
	click(t, h, "10 分钟以下")
	if !slices.Equal(h.controller.calls, []string{"search:测试", "search:测试"}) || h.controller.state.Options != (catalog.SearchOptions{Order: catalog.ByViews, Duration: 1}) ||
		len(h.view.VisibleCoverIDs()) != 0 {
		t.Fatal("did not replace pending search with selected options", h.controller.state, h.controller.calls)
	}
	h.controller.state.Phase = catalog.SearchReady
	h.controller.state.Page, h.controller.state.TotalPages = 1, 2
	h.controller.state.Results = []catalog.Summary{a}
	h.refresh()
	click(t, h, "加载更多")
	c := summary(3)
	c.Duration = time.Minute
	c.Views = 8
	h.controller.state.Results = append(h.controller.state.Results, c)
	h.controller.state.Page = 2
	h.controller.state.LoadingMore = false
	h.refresh()
	if !slices.Equal(h.view.VisibleCoverIDs(), []string{a.CoverID, c.CoverID}) || !h.ui.HasText("10 分钟以下") || !h.ui.HasText("最多播放") {
		t.Fatal("server ordering or filter lost", h.view.VisibleCoverIDs())
	}
}

func TestChooseCreatorsBeforeSubmitting(t *testing.T) {
	h := newHarness(t, catalog.SearchState{Phase: catalog.SearchInitial})
	click(t, h, "UP 主")
	if len(h.controller.calls) != 0 || !h.ui.HasText("默认排序") {
		t.Fatal("switching before submission must not issue a query")
	}
	if err := h.view.Search("作者"); err != nil || !h.controller.state.Options.Creators {
		t.Fatal("did not submit a creator search", err)
	}
	h.controller.state.Phase = catalog.SearchReady
	h.refresh()
	if !h.ui.HasText("没有找到相关 UP 主。") {
		t.Fatal(h.ui.Texts())
	}
	click(t, h, "视频")
	if h.controller.state.Options.Creators || h.controller.state.Query != "作者" || !h.ui.HasText("全部分区") {
		t.Fatal("switching back lost the submitted keyword")
	}
}
