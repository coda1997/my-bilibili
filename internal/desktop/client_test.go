package desktop

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/internal/playertest"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/desktop/pages/browse"
	catalogview "my-bilibili/internal/desktop/pages/catalog"
	historyview "my-bilibili/internal/desktop/pages/history"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/history"
)

type shellSearch struct {
	state catalog.SearchState
	calls []string
}

func (s *shellSearch) State() catalog.SearchState {
	value := s.state
	value.Results = slices.Clone(value.Results)
	return value
}
func (s *shellSearch) SearchWithOptions(query string, options catalog.SearchOptions) error {
	s.calls = append(s.calls, "search:"+query)
	s.state.Options = options
	return nil
}
func (s *shellSearch) NextPage() error { s.calls = append(s.calls, "next"); return nil }
func (s *shellSearch) Retry() error    { s.calls = append(s.calls, "retry"); return nil }

type shellCovers struct{}

func (shellCovers) CachedCover(string) *gui.Bitmap { return nil }

func (shellCovers) Avatar(_, _ string, size float32, fallback func()) {
	gui.Box().Style(style.Size(size)).Label("Synthetic avatar").Children(fallback)
}

func (shellCovers) Render(c *gui.Context, _ string, w, h float32) {
	gui.Box().Style(style.Width(w), style.Height(h)).Label("Synthetic cover")
}

type shellHistory struct {
	state history.State
	calls []string
}

func (s *shellHistory) State() history.State {
	value := s.state
	value.Records = slices.Clone(value.Records)
	return value
}
func (s *shellHistory) Delete(catalog.PartRef) error { s.calls = append(s.calls, "delete"); return nil }
func (s *shellHistory) Clear() error                 { s.calls = append(s.calls, "clear"); return nil }
func (s *shellHistory) ResetCorrupt() error          { s.calls = append(s.calls, "reset"); return nil }
func (s *shellHistory) Retry() error                 { s.calls = append(s.calls, "retry"); return nil }

type shellAccount struct {
	state         account.State
	calls         []string
	reads, closes int
	err           error
}

func (s *shellAccount) Snapshot() account.State  { s.reads++; return s.state }
func (s *shellAccount) record(name string) error { s.calls = append(s.calls, name); return s.err }
func (s *shellAccount) Restore() error           { return s.record("restore") }
func (s *shellAccount) Begin() error             { return s.record("begin") }
func (s *shellAccount) Cancel() error            { return s.record("cancel") }
func (s *shellAccount) RetrySave() error         { return s.record("save") }
func (s *shellAccount) RetryVerify() error       { return s.record("verify") }
func (s *shellAccount) Logout() error            { return s.record("logout") }
func (s *shellAccount) DiscardUnsaved() error    { return s.record("discard") }
func (s *shellAccount) RequestClose(bool) bool   { s.closes++; return false }

type clientHarness struct {
	*harness
	client              *Client
	status              ClientStatus
	search              *shellSearch
	recent              *shellHistory
	account             *shellAccount
	opened              []catalog.Entry
	continued, replayed []history.Record
	closes              []bool
	onOpen              func(catalog.Entry) error
	onContinue          func(history.Record) error
}

func newClientHarness(t *testing.T, width, height int) *clientHarness {
	t.Helper()
	h := &clientHarness{
		harness: newRealHarness(t),
		search:  &shellSearch{state: catalog.SearchState{Phase: catalog.SearchReady, Page: 1, TotalPages: 1, Results: []catalog.Summary{{ID: "BV0123456789", Title: "搜索结果", Creator: "测试作者", CoverID: "synthetic-cover"}}}},
		recent:  &shellHistory{state: history.State{Phase: history.Ready, Records: []history.Record{{Ref: catalog.PartRef{Video: "BV0123456789", Part: "123"}, Title: "历史视频", PartTitle: "第一集", Position: 17 * time.Second, Duration: time.Minute}}}},
		account: &shellAccount{state: account.State{Phase: account.SignedOut}},
		status:  ClientStatus{AccountPhase: account.SignedOut, HistoryPhase: history.Ready},
	}
	h.client = &Client{}
	h.client.SetScope(1)
	h.client.Leave = func(id NavigationID) { h.client.Back(id) }
	h.client.Suspend = func(id NavigationID, pane TemporaryPane) { h.client.CommitSuspend(id, pane) }
	var err error
	h.client.Catalog, err = catalogview.New(h.search, func(entry catalog.Entry) error {
		h.opened = append(h.opened, entry)
		if h.onOpen != nil {
			return h.onOpen(entry)
		}
		return nil
	}, shellCovers{})
	if err != nil {
		t.Fatal(err)
	}
	h.client.History, err = historyview.New(h.recent, historyview.Actions{
		Continue: func(record history.Record) error {
			h.continued = append(h.continued, record)
			if h.onContinue != nil {
				return h.onContinue(record)
			}
			return nil
		},
		Replay:       func(record history.Record) error { h.replayed = append(h.replayed, record); return nil },
		RequestClose: func(discard bool) { h.closes = append(h.closes, discard) },
	})
	if err != nil {
		t.Fatal(err)
	}
	h.client.Account = accountview.NewPane(h.account, h.client.DismissAccount)
	h.ui = gui.NewTester(func() {
		h.client.Render(func() ClientStatus { return h.status })
		gui.OnFrame(func(gui.Frame) bool {
			h.client.Refresh()
			return true
		})
	}, float32(width), float32(height))
	return h
}

func (h *clientHarness) openPlayer(player *playerview.View) NavigationID {
	id := NavigationID{h.client.scope, h.client.sequence + 1}
	h.client.AcceptOpen(id)
	if player != nil {
		h.client.Mount(id, player)
	}
	h.ui.Frame()
	return id
}

func TestSidebarStaysAlignedAcrossRoutes(t *testing.T) {
	for _, width := range []int{800, 1120} {
		h := newClientHarness(t, width, 700)
		h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
		h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
		h.ui.Frame()
		item := rect(t, h.harness, "视频搜索")
		toggle := rect(t, h.harness, "切换侧栏")
		for _, label := range []string{"视频搜索", "关注动态", "历史", "我的收藏", "账号", "推荐"} {
			click(t, h.harness, label)
			if r := rect(t, h.harness, "视频搜索"); r.W != item.W || rect(t, h.harness, "切换侧栏") != toggle {
				t.Fatalf("%d pt window: sidebar moved on %s, item width %g -> %g", width, label, item.W, r.W)
			}
		}
	}
}

func TestHistorySourcesShareNavigationAndReturnToPlayer(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.LibraryAction = func(browse.State, browse.Action) error { return nil }
	h.client.SetRecommendations(liveGridCards(1), shellCovers{}, nil)
	h.ui.Frame()
	for _, label := range []string{"云历史", "B 站历史"} {
		if _, exists := h.ui.Find(label); exists {
			t.Fatal("duplicate history item in the sidebar", label)
		}
	}
	h.openPlayer(h.view)
	click(t, h.harness, "历史")
	if !access(t, h.harness, "本机").Selected || !h.ui.HasText("历史视频") {
		t.Fatal("current device progress unavailable on entry")
	}
	click(t, h.harness, "B 站")
	if !access(t, h.harness, "历史").Selected || !access(t, h.harness, "B 站").Selected || h.ui.HasText("历史视频") {
		t.Fatal("cloud source lost sidebar selection or exposed local records")
	}
	click(t, h.harness, "本机")
	if !h.ui.HasText("历史视频") {
		t.Fatal("switching back lost the local record")
	}
	click(t, h.harness, "B 站")
	click(t, h.harness, "返回播放器")
	if !h.client.PlayerVisible() {
		t.Fatal("switching history sources discarded the suspended player")
	}
}

func TestClientCompactWideAccountAndFullscreenLayout(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	before := h.player.State()
	rect(t, h.harness, toolbarLabel)
	if h.client.PlayerVisible() || h.ui.HasText("视频画面") {
		t.Fatal("compact discovery mounted player")
	}
	h.openPlayer(h.view)
	if !h.client.PlayerVisible() {
		t.Fatal("compact player not mounted")
	}
	video := rect(t, h.harness, "视频画面")
	if video.X < 0 || video.Y < 52 || video.X+video.W > 800 || video.Y+video.H > 600 {
		t.Fatalf("compact video bounds=%+v", video)
	}
	click(t, h.harness, "历史")
	if h.client.PlayerVisible() || h.ui.HasText("视频画面") || !h.ui.HasText("本地历史记录") {
		t.Fatal("compact history mounted wrong pane")
	}
	click(t, h.harness, "账号")
	if h.client.PlayerVisible() || h.ui.HasText("视频画面") || !h.ui.HasText(toolbarLabel) {
		t.Fatal("account did not replace body")
	}
	copy := "登录仅保存在这台 Mac 的钥匙串中。会话失效时需要重新登录。"
	if r := rect(t, h.harness, copy); r.X != 192 || r.W != 584 {
		t.Fatalf("account was squeezed or double padded: %+v", r)
	}
	h.ui.Resize(1320, 800)
	if r := rect(t, h.harness, copy); r.X != 230 || r.W != 1066 {
		t.Fatalf("wide account was squeezed: %+v", r)
	}
	click(t, h.harness, "关闭面板")
	if !h.ui.HasText("本地历史记录") {
		t.Fatal("account dismissal did not restore the covered history route")
	}
	click(t, h.harness, "返回播放器")
	search, video := rect(t, h.harness, toolbarLabel), rect(t, h.harness, "视频画面")
	if !h.client.PlayerVisible() || h.ui.HasText("本地历史记录") || search.Y+search.H > video.Y || video.X+video.W > 1320 {
		t.Fatalf("wide pane bounds: search=%+v video=%+v", search, video)
	}
	h.full = true
	h.ui.Frame()
	video = rect(t, h.harness, "视频画面")
	if video != (gui.Rect{W: 1320, H: 800}) || !h.client.PlayerVisible() || h.ui.HasText("本地历史记录") || h.ui.HasText(toolbarLabel) {
		t.Fatalf("fullscreen retained shell: %+v", video)
	}
	if !reflect.DeepEqual(before, h.player.State()) || h.player.Ticks != 0 || len(h.player.Calls) != 0 {
		t.Fatal("layout or tabs changed player lifecycle/state")
	}
}

func TestClientPaneTransitionsAreExplicitAndAccountHideErrorsStayVisible(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.account.state.Phase = account.Generating
	h.client.ShowAccount()
	h.ui.Frame()
	h.client.ShowAccount()
	for range 3 {
		h.ui.Frame()
	}
	if !h.client.Account.Visible() || len(h.account.calls) != 0 || h.account.closes != 0 {
		t.Fatal("painting/showing an account pane started work")
	}
	h.account.err = errors.New("private cancel error sentinel")
	h.client.ShowHistory()
	h.ui.Frame()
	if h.client.Account.Visible() || !slices.Equal(h.account.calls, []string{"cancel"}) || h.account.closes != 0 {
		t.Fatal("hiding account failed cancellation or took owner close authority")
	}
	if !h.ui.HasText("账号面板已收起，但取消登录未完成") || h.ui.HasText("private cancel error sentinel") {
		t.Fatal("account Hide error was dropped or exposed")
	}
	reads := h.account.reads
	h.openPlayer(h.view)
	for range 3 {
		h.ui.Frame()
	}
	if h.account.reads != reads || len(h.account.calls) != 1 {
		t.Fatal("hidden painting or another tab repeated account Hide work")
	}
	if len(h.search.calls) != 0 || len(h.recent.calls) != 0 || len(h.closes) != 0 || len(h.player.Calls) != 0 {
		t.Fatal("pane transition took controller lifecycle authority")
	}
}

func TestClientTabsRetireCoverDemandAndHistoryConfirmation(t *testing.T) {
	h := newClientHarness(t, 1320, 800)
	if ids := h.client.Catalog.VisibleCoverIDs(); !slices.Equal(ids, []string{"synthetic-cover"}) {
		t.Fatalf("test did not establish visible cover demand: %v", ids)
	}
	h.client.ShowAccount()
	if len(h.client.Catalog.VisibleCoverIDs()) != 0 {
		t.Fatal("explicit account transition retained hidden search cover demand")
	}
	h.client.ShowHistory()
	h.ui.Frame()
	click(t, h.harness, "清空历史记录…")
	if !h.ui.HasText("确认清空这台设备上的全部历史记录？") {
		t.Fatal("test did not open history confirmation")
	}
	h.openPlayer(h.view)
	h.client.ShowHistory()
	h.ui.Frame()
	if h.ui.HasText("确认清空这台设备上的全部历史记录？") || len(h.recent.calls) != 0 {
		t.Fatal("tab transition retained a destructive confirmation or executed it")
	}
}

func TestClientRapidReturnRemountsHiddenCatalog(t *testing.T) {
	shell := newClientHarness(t, 800, 600)
	shell.ui.Key(gui.Super, gui.KeyF)
	shell.ui.Type("保留输入")
	shell.client.ShowHistory()
	shell.client.ShowCatalog()
	shell.ui.Frame()
	if !slices.Equal(shell.client.VisibleCoverIDs(), []string{"synthetic-cover"}) {
		t.Fatal("return within one frame left the catalog hidden")
	}
	shell.status.AccountPhase = account.SignedIn
	shell.ui.Frame()
	if !shell.ui.Focused(toolbarLabel) || shell.client.query.Peek() != "保留输入" || !shell.ui.HasText("账号 · 已登录") {
		t.Fatal("unrelated updates replaced the focused search field or left stale account state")
	}
}

func TestClientPlayerVisibilityTracksMountAndCurrentReference(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	if h.client.PlayerVisible() {
		t.Fatal("unmounted player visible")
	}
	id := NavigationID{1, 1}
	h.client.AcceptOpen(id)
	h.client.Mount(id, h.view)
	if h.client.PlayerVisible() {
		t.Fatal("tab intent was treated as a completed mount")
	}
	h.ui.Frame()
	if !h.client.PlayerVisible() {
		t.Fatal("mounted player invisible")
	}
	replacement := newRealHarness(t)
	h.client.Mount(id, replacement.view)
	if h.client.PlayerVisible() {
		t.Fatal("old mount describes replacement")
	}
	h.ui.Frame()
	if !h.client.PlayerVisible() {
		t.Fatal("replacement mount invisible")
	}
	h.client.CommitSuspend(id, AccountPane)
	if h.client.PlayerVisible() {
		t.Fatal("account transition retained player visibility")
	}
	h.ui.Frame()
	h.client.DismissAccount()
	h.ui.Frame()
	replacement.full = true
	if h.client.PlayerVisible() {
		t.Fatal("old geometry described fullscreen transition")
	}
	h.ui.Frame()
	if !h.client.PlayerVisible() {
		t.Fatal("fullscreen player invisible")
	}
	replacement.full = false
	if h.client.PlayerVisible() {
		t.Fatal("old fullscreen mount survived native state change")
	}
	h.ui.Frame()
	h.client.OpenFailed(id, catalog.Timeout, false)
	if h.client.PlayerVisible() {
		t.Fatal("nil player visible")
	}
	h.ui.Frame()
	if !h.ui.HasText(feedback.ContentMessage(catalog.Timeout)) {
		t.Fatal("no-player placeholder missing")
	}
}

func TestClientReplacementAndTabsRetireCapturedAndDeferredInput(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	id := h.openPlayer(h.view)
	r := rect(t, h.harness, "播放进度")
	x, y := r.X+r.W/2, r.Y+r.H/2
	h.ui.Press(gui.Point{X: x, Y: y}, 0)
	if len(h.player.Calls) != 1 || !h.view.BlocksCommands() {
		t.Fatal("test did not capture old player slider")
	}
	replacement := newRealHarness(t)
	replacement.player.Current.Playback.Position = 3 * time.Second
	h.client.Mount(id, replacement.view)
	h.ui.Frame()
	h.ui.MoveTo(gui.Point{X: x + 40, Y: y})
	h.ui.Release(gui.Point{X: x + 40, Y: y})
	h.ui.Frame()
	if len(replacement.player.Calls) != 0 {
		t.Fatal("new video inherited old native-generation-one capture")
	}

	h = newClientHarness(t, 800, 600)
	id = h.openPlayer(h.view)
	surface := rect(t, h.harness, "视频画面")
	h.ui.ClickAt(gui.Point{X: surface.X + surface.W/2, Y: surface.Y + 20})
	h.client.CommitSuspend(id, AccountPane)
	h.ui.Advance(time.Second)
	h.client.DismissAccount()
	h.ui.Frame()
	wantCalls(t, h.harness)
	click(t, h.harness, "画质")
	h.client.CommitSuspend(id, HistoryPane)
	h.ui.Frame()
	click(t, h.harness, "返回播放器")
	if h.view.BlocksCommands() || h.ui.HasText("画质二") {
		t.Fatal("unmounted player retained a popup")
	}
	h.ui.Advance(time.Second)
	wantCalls(t, h.harness)
}

func TestToolbarEnterOpensExactVideoIDs(t *testing.T) {
	h := newClientHarness(t, 1320, 800)
	for _, text := range []string{" BV0123456789 ", "av123"} {
		h.client.query.Set(text)
		h.ui.Key(gui.Super, gui.KeyF)
		h.ui.Key(0, gui.KeyEnter)
	}
	want := []catalog.Entry{{Kind: catalog.BVEntry, ID: "BV0123456789"}, {Kind: catalog.AVEntry, ID: "123"}}
	if !slices.Equal(h.opened, want) || len(h.search.calls) != 0 {
		t.Fatalf("opened=%v searches=%v", h.opened, h.search.calls)
	}
}

func TestInvalidSearchShowsFeedbackForEachSubmission(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.query.Set("www.bilibili.com/video/BV0123456789")
	for range 2 {
		click(t, h.harness, "搜索")
		if !h.ui.HasText(feedback.ContentMessage(catalog.Invalid)) {
			t.Fatal("missing invalid search toast")
		}
		h.ui.Advance(5 * time.Second)
		if h.ui.HasText(feedback.ContentMessage(catalog.Invalid)) {
			t.Fatal("invalid search toast did not time out")
		}
	}
}

func TestClientFeatureInputsOwnKeysBeforePlayerShortcuts(t *testing.T) {
	h := newClientHarness(t, 1320, 800)
	h.ui.Key(gui.Super, gui.KeyF)
	if !h.ui.Focused(toolbarLabel) {
		t.Fatal("command-F did not focus the toolbar")
	}
	h.ui.Type("BV教程")
	h.ui.Frame()
	if len(h.search.calls) != 0 || len(h.opened) != 0 {
		t.Fatal("typing implicitly submitted")
	}
	h.ui.Key(0, gui.KeyEnter)
	if !slices.Equal(h.search.calls, []string{"search:BV教程"}) || len(h.opened) != 0 || !h.ui.Focused(toolbarLabel) {
		t.Fatal("Enter did not search a keyword with a BV prefix")
	}
	h.onOpen = func(catalog.Entry) error {
		h.client.AcceptOpen(NavigationID{1, 1})
		return nil
	}
	h.client.query.Set("https://www.bilibili.com/video/BV0123456789?p=2")
	h.ui.Frame()
	click(t, h.harness, "搜索")
	if !slices.Equal(h.opened, []catalog.Entry{{Kind: catalog.BVEntry, ID: "BV0123456789", Page: 2}}) || len(h.search.calls) != 1 {
		t.Fatal("Open did not use only the parsed entry")
	}
	h.client.Mount(NavigationID{1, 1}, h.view)
	h.client.query.Set("www.bilibili.com/video/BV0123456789")
	h.ui.Frame()
	click(t, h.harness, "搜索")
	if len(h.opened) != 1 || len(h.search.calls) != 1 || !h.client.PlayerVisible() || !h.ui.HasText(feedback.ContentMessage(catalog.Invalid)) {
		t.Fatal("invalid Open dispatched I/O or retired the player")
	}
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Key(0, gui.KeyF)
	h.ui.Type("f")
	h.ui.Key(0, gui.KeyM)
	h.ui.Type("m")
	h.ui.Key(0, gui.KeySpace)
	h.ui.Type(" ")
	for _, key := range []gui.Key{gui.KeyLeft, gui.KeyRight, gui.KeyUp, gui.KeyDown} {
		h.ui.Key(0, key)
	}
	if h.full || !h.ui.Focused(toolbarLabel) {
		t.Fatal("player stole toolbar input")
	}
	click(t, h.harness, "返回")
	if !h.ui.Focused(toolbarLabel) {
		t.Fatal("direct open did not restore the field")
	}
	wantCalls(t, h.harness)
	h.ui.Resize(800, 600)
	h.openPlayer(h.view)
	click(t, h.harness, "历史")
	h.ui.ClickAt(gui.Point{})
	for _, key := range []gui.Key{gui.KeySpace, gui.KeyM, gui.KeyF, gui.KeyLeft, gui.KeyRight} {
		h.ui.Key(0, key)
	}
	if h.full {
		t.Fatal("hidden player consumed fullscreen shortcut")
	}
	wantCalls(t, h.harness)
	click(t, h.harness, "返回播放器")
	h.ui.ClickAt(gui.Point{})
	h.ui.Key(0, gui.KeySpace)
	h.ui.Key(0, gui.KeyM)
	h.ui.Key(0, gui.KeyRight)
	wantCalls(t, h.harness, playertest.Call{Name: "toggle"}, playertest.Call{Name: "mute"}, playertest.Call{Name: "seek", Value: 6})
}

func TestClientToleratesSynchronousPaneAndPlayerRetirement(t *testing.T) {
	for _, feature := range []string{"catalog", "history"} {
		t.Run(feature, func(t *testing.T) {
			h := newClientHarness(t, 1320, 800)
			retired, stalePaints := false, 0
			h.view.Surface = func(c *gui.Context, w, height float32) {
				if retired {
					stalePaints++
				}
				gui.Box().Style(style.Width(w), style.Height(height))
			}
			retire := func() {
				retired = true
				h.client.AcceptOpen(NavigationID{1, 1})
				if feature == "catalog" {
					h.client.Catalog.Close()
					h.client.Catalog = nil
				} else {
					h.client.History.Close()
					h.client.History = nil
				}
			}
			if feature == "catalog" {
				h.onOpen = func(catalog.Entry) error { retire(); return nil }
			} else {
				h.onContinue = func(history.Record) error { retire(); return nil }
				h.client.ShowHistory()
			}
			h.ui.Frame()
			label := "播放视频"
			if feature == "history" {
				label = "继续播放"
			}
			click(t, h.harness, label)
			if !retired || stalePaints != 0 || h.client.PlayerVisible() || !h.ui.HasText("正在准备视频…") {
				t.Fatalf("retired pane or player was used again: stale=%d", stalePaints)
			}
			wantCalls(t, h.harness)
		})
	}
}

func TestClientNavigationRetryIsExplicitSafeAndRetirementTolerant(t *testing.T) {
	h := newClientHarness(t, 1320, 800)
	retries := 0
	id := h.openPlayer(nil)
	h.client.OpenFailed(id, catalog.Timeout, true)
	h.client.RetryOpen = func(retryID NavigationID) error {
		if retryID != id {
			t.Fatalf("retry belongs to %+v, want %+v", retryID, id)
		}
		retries++
		return errors.New("private navigation error sentinel")
	}
	h.ui.Frame()
	for range 3 {
		h.ui.Frame()
	}
	if retries != 0 {
		t.Fatal("painting retried navigation")
	}
	for _, phase := range []string{"switching", "closing"} {
		h.status.Switching, h.status.Closing = phase == "switching", phase == "closing"
		h.ui.Frame()
		if !access(t, h.harness, "重试打开视频").Disabled {
			t.Fatal("conflicting retry enabled")
		}
		click(t, h.harness, "重试打开视频")
	}
	if retries != 0 {
		t.Fatal("disabled retry invoked callback")
	}
	h.status.Switching, h.status.Closing = false, false
	h.ui.Frame()
	click(t, h.harness, "重试打开视频")
	if retries != 1 || !h.ui.HasText("当前内容暂不可用，请重试。") || h.ui.HasText("private navigation error sentinel") {
		t.Fatal("retry error was dropped or exposed")
	}
	h.client.RetryOpen = func(NavigationID) error { retries++; h.client.AcceptOpen(NavigationID{1, 2}); return nil }
	click(t, h.harness, "重试打开视频")
	if retries != 2 || h.client.PlayerVisible() {
		t.Fatal("retry callback retirement was ignored")
	}
	h.ui.Frame()
	if _, shown := h.ui.Find("重试打开视频"); shown {
		t.Fatal("unavailable navigation retry shown")
	}
	h.client.OpenFailed(NavigationID{1, 2}, catalog.Timeout, true)
	h.client.RetryOpen = nil
	h.ui.Frame()
	if _, shown := h.ui.Find("重试打开视频"); shown {
		t.Fatal("nil navigation callback shown")
	}
}

func TestRecommendationWheelReturnAndReflow(t *testing.T) {
	for _, width := range []int{800, 1120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			height := 600
			if width == 1120 {
				height = 760
			}
			h := newClientHarness(t, width, height)
			var cards []catalog.Summary
			for index := 1; index <= 18; index++ {
				cards = append(cards, catalog.Summary{ID: catalog.VideoID(fmt.Sprintf("BV%010d", index)), Title: fmt.Sprintf("合成视频 %02d", index),
					Creator: "测试 UP 主", Duration: 12 * time.Second, CoverID: fmt.Sprint(index)})
			}
			h.client.SetRecommendations(cards, shellCovers{}, func(entry catalog.Entry) error {
				h.opened = append(h.opened, entry)
				h.client.AcceptOpen(NavigationID{1, h.client.sequence + 1})
				return nil
			})
			h.ui.Frame()
			cards[0].Title = "mutation"
			const first = "合成视频 01 · 测试 UP 主 · 00:12"
			for _, dark := range []bool{false, true} {
				h.ui.SetDark(dark)
				h.ui.Frame()
				for _, label := range []string{"切换侧栏", toolbarLabel, "视频搜索", "历史", first} {
					r := rect(t, h.harness, label)
					if r.W <= 0 || r.H <= 0 || r.X+r.W > float32(width) || r.Y+r.H > float32(height) {
						t.Fatalf("out of window %s: %+v", label, r)
					}
				}
				if !access(t, h.harness, "推荐").Selected {
					t.Fatal("recommendation landing route not selected")
				}
			}
			before := h.client.VisibleCoverIDs()
			grid := rect(t, h.harness, "推荐视频列表")
			h.ui.Scroll(gui.Point{X: grid.X + 60, Y: grid.Y + 100}, 0, 459)
			h.ui.Frame()
			if got := h.client.VisibleCoverIDs(); len(got) == 0 || slices.Equal(got, before) || slices.Contains(got, "1") || len(got) >= 18 {
				t.Fatalf("demand did not track the actual viewport: %v", got)
			}
			mark := h.client.feed.Bookmark()
			target := h.client.feed.Index(mark.Anchor)
			label := fmt.Sprintf("合成视频 %02d · 测试 UP 主 · 00:12", target+1)
			targetRect := rect(t, h.harness, label)
			anchor := targetRect.Y + targetRect.H - grid.Y
			visible := targetRect.Intersect(grid)
			if visible.W <= 20 || visible.H <= 0 {
				t.Fatalf("bookmarked card not in viewport: grid=%+v card=%+v", grid, targetRect)
			}
			h.ui.ClickAt(gui.Point{X: visible.X + 20, Y: visible.Center().Y})
			if len(h.opened) != 1 || h.opened[0].ID != string(cards[target].ID) || !h.ui.HasText("正在准备视频…") || !h.ui.HasText(cards[target].Title) || len(h.client.VisibleCoverIDs()) != 0 {
				t.Fatalf("open did not replace the exact visible card: selected=%s opened=%+v grid=%+v card=%+v route=%v demand=%v", label, h.opened, grid, targetRect, h.client.tab, h.client.VisibleCoverIDs())
			}
			id := h.client.navigation
			if !h.client.Mount(id, h.view) {
				t.Fatal("matching mount rejected")
			}
			h.ui.Frame()
			click(t, h.harness, "返回")
			h.ui.Frame()
			restored := h.client.feed.Bookmark()
			current := rect(t, h.harness, label)
			gotAnchor := current.Y + current.H - rect(t, h.harness, "推荐视频列表").Y
			if !h.ui.Focused(label) || restored.Anchor != mark.Anchor || gotAnchor < anchor-1 || gotAnchor > anchor+1 {
				t.Fatalf("return did not restore focus and exact anchor: before=%+v after=%+v geometry=%v/%v focus=%v", mark, restored, anchor, gotAnchor, h.ui.Focused(label))
			}
			h.ui.Key(0, gui.KeyEnter)
			if len(h.opened) != 2 || h.opened[1] != h.opened[0] {
				t.Fatal("keyboard did not activate restored card")
			}
			resized := 1120
			if width == 1120 {
				resized = 800
			}
			h.ui.Resize(float32(resized), 600)
			click(t, h.harness, "返回")
			if !h.ui.Focused(label) || h.client.feed.Bookmark().Columns == mark.Columns || !slices.Contains(h.client.VisibleCoverIDs(), cards[target].CoverID) {
				t.Fatal("reflow did not reveal the original card")
			}
			click(t, h.harness, "切换侧栏")
			if _, shown := h.ui.Find("历史"); shown {
				t.Fatal("sidebar did not collapse")
			}
			click(t, h.harness, "切换侧栏")
			rect(t, h.harness, "历史")
		})
	}
}

func TestNavigationRejectsStaleUpdatesAndRevokedAccountReturn(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	first := h.openPlayer(nil)
	h.client.OpenFailed(first, catalog.Timeout, true)
	h.ui.Frame()
	if !h.ui.HasText(feedback.ContentMessage(catalog.Timeout)) {
		t.Fatal("matching error did not paint")
	}
	click(t, h.harness, "返回")
	second := h.openPlayer(nil)
	if h.client.Mount(first, h.view) || h.client.OpenFailed(first, catalog.Timeout, true) ||
		h.client.Back(first) || h.client.CommitSuspend(first, AccountPane) || h.client.AcceptOpen(first) {
		t.Fatal("retired same-scope ID was accepted")
	}
	h.client.Mount(second, h.view)
	h.client.CommitSuspend(second, AccountPane)
	h.client.SetScope(2)
	h.ui.Frame()
	click(t, h.harness, "关闭面板")
	if h.client.PlayerVisible() || h.client.Mount(second, h.view) || !h.ui.HasText("搜索视频") {
		t.Fatal("account dismissed to a revoked player instead of landing")
	}
}

func TestSearchAndHistoryReturnUseStableItem(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.onOpen = func(catalog.Entry) error {
		h.client.AcceptOpen(NavigationID{1, 1})
		return nil
	}
	click(t, h.harness, "播放视频")
	click(t, h.harness, "返回")
	if !h.ui.Focused("播放视频") || len(h.search.calls) != 0 || !h.ui.HasText("搜索结果") {
		t.Fatal("search return did not preserve the accepted results")
	}
	click(t, h.harness, "历史")
	h.onContinue = func(history.Record) error {
		h.client.AcceptOpen(NavigationID{1, 2})
		return nil
	}
	click(t, h.harness, "继续播放")
	want := h.recent.state.Records[0]
	other := want
	other.Ref.Part = "456"
	h.recent.state.Records = append([]history.Record{other}, want)
	click(t, h.harness, "返回")
	h.ui.Key(0, gui.KeyEnter)
	if len(h.continued) != 2 || h.continued[1].Ref != want.Ref {
		t.Fatalf("history focus moved to a different part after reordering: %+v", h.continued)
	}
}

func TestClientPartSelectorAdaptsToWidthAndPartCount(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.openPlayer(h.view)
	rect(t, h.harness, "分集")
	rect(t, h.harness, "下一集")
	h.ui.Resize(1120, 760)
	if part := rect(t, h.harness, "P2 · 第二集"); part.X < rect(t, h.harness, "视频画面").X+rect(t, h.harness, "视频画面").W {
		t.Fatal("wide part list did not sit alongside the player")
	}
	h.player.Current.Video.Parts = h.player.Current.Video.Parts[:1]
	for _, width := range []int{800, 1120} {
		h.ui.Resize(float32(width), 600)
		for _, label := range []string{"分集", "下一集", "P1 · 第一集 · 正在播放"} {
			if _, shown := h.ui.Find(label); shown {
				t.Fatalf("single part exposed %s at width %d", label, width)
			}
		}
	}
}

func TestHistoryToastDoesNotMoveContentOrRepeatOnRefresh(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.client.SetRecommendations(liveGridCards(6), shellCovers{}, nil)
	h.ui.Frame()
	grid := rect(t, h.harness, "推荐视频列表")
	sidebar := rect(t, h.harness, "视频搜索")
	h.recent.state = history.State{Phase: history.Failed, Error: history.InUse}
	h.status.HistoryPhase, h.status.HistoryError = history.Failed, history.InUse
	h.ui.Frame()
	if grid != rect(t, h.harness, "推荐视频列表") || sidebar != rect(t, h.harness, "视频搜索") || h.ui.HasText("立即重试") {
		t.Fatal("brief contention interrupted browsing")
	}
	h.ui.Advance(2 * time.Second)
	if !h.ui.HasText("本机历史记录被占用") || grid != rect(t, h.harness, "推荐视频列表") || rect(t, h.harness, "立即重试").Y < 500 {
		t.Fatal("expected an actionable toast over the bottom of the unchanged page")
	}
	h.status.HistoryBusy, h.recent.state.Busy = true, true
	h.ui.Frame()
	if !access(t, h.harness, "立即重试").Disabled {
		t.Fatal("manual retry available during an automatic retry")
	}
	h.status.HistoryBusy, h.recent.state.Busy = false, false
	h.ui.Frame()
	if access(t, h.harness, "立即重试").Disabled {
		t.Fatal("manual retry unavailable after automatic retry")
	}
	click(t, h.harness, "关闭提示")
	h.client.ShowHistory()
	h.ui.Frame()
	h.client.ShowCatalog()
	h.ui.Frame()
	h.ui.Advance(2 * time.Second)
	if h.ui.HasText("立即重试") {
		t.Fatal("leaving local history revived a dismissed toast")
	}
	h.ui.Advance(10 * time.Second)
	if h.ui.HasText("立即重试") || len(h.recent.calls) != 0 {
		t.Fatal("dismissed toast returned or triggered storage work")
	}
	h.status.HistoryPhase, h.status.HistoryError = history.Ready, history.None
	h.ui.Frame()
	h.status.HistoryPhase, h.status.HistoryError = history.Failed, history.InUse
	h.ui.Frame()
	h.ui.Advance(2 * time.Second)
	click(t, h.harness, "立即重试")
	if !slices.Equal(h.recent.calls, []string{"retry"}) || h.ui.HasText("立即重试") {
		t.Fatal("toast did not send a single explicit retry")
	}
	h.status.HistoryPhase = history.Loading
	h.ui.Frame()
	h.status.HistoryPhase = history.Failed
	h.ui.Frame()
	h.ui.Advance(2 * time.Second)
	if !h.ui.HasText("立即重试") {
		t.Fatal("failed manual retry did not show feedback")
	}
	h.status.HistoryPhase, h.status.HistoryError = history.Ready, history.None
	h.ui.Frame()
	if h.ui.HasText("立即重试") {
		t.Fatal("recovery left stale toast")
	}
}

func TestHistoryContentionHasOneRecoveryActionAndClearsInPlace(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	h.recent.state = history.State{Phase: history.Failed, Error: history.InUse}
	h.status.HistoryPhase, h.status.HistoryError = history.Failed, history.InUse
	h.ui.Frame()
	h.ui.Advance(2 * time.Second)
	click(t, h.harness, "历史")
	h.ui.Advance(2 * time.Second)
	if !h.ui.HasText("正在自动重试") || !h.ui.HasText("本机历史记录被占用") || h.ui.HasText("关闭提示") || h.ui.HasText("关闭应用") || h.ui.HasText("重置历史记录") {
		t.Fatal("lock contention should only offer inline recovery", h.ui.Texts())
	}
	h.recent.state.Busy = true
	h.ui.Frame()
	if !access(t, h.harness, "立即重试").Disabled {
		t.Fatal("retry available while busy")
	}
	h.recent.state.Busy = false
	h.ui.Frame()
	click(t, h.harness, "立即重试")
	h.recent.state = history.State{Phase: history.Ready}
	h.status.HistoryPhase, h.status.HistoryError = history.Ready, history.None
	h.ui.Frame()
	if !slices.Equal(h.recent.calls, []string{"retry"}) || len(h.closes) != 0 || h.ui.HasText("重试") || !h.ui.HasText("还没有播放记录") {
		t.Fatal("history recovery did not settle in place", h.ui.Texts())
	}
}

func TestAccountIdentityAndFocusAfterCancelAndDone(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	h.status.AccountPhase = account.SignedIn
	h.account.state = account.State{Phase: account.SignedIn, Stored: true}
	h.status.Profile.Name = "Test UP 01"
	for _, compact := range []bool{false, true} {
		if compact {
			click(t, h.harness, "切换侧栏")
			h.ui.Advance(250 * time.Millisecond)
		}
		click(t, h.harness, "账号")
		done, logout := rect(t, h.harness, "完成"), rect(t, h.harness, "退出登录…")
		if !h.ui.HasText("登录已保存") || done.Y+done.H >= logout.Y || compact && !h.ui.HasText("Test UP 01") {
			t.Fatal("account header or separate logout missing", h.ui.Texts())
		}
		click(t, h.harness, "退出登录…")
		if !h.ui.Focused("取消退出") || !h.ui.HasText("确认退出登录") {
			t.Fatal("confirmation did not default to cancel")
		}
		click(t, h.harness, "取消退出")
		if !h.ui.Focused("退出登录…") || len(h.account.calls) > 0 {
			t.Fatal("cancel did not return to logout")
		}
		click(t, h.harness, "完成")
		if !h.ui.Focused("账号") || h.client.Account.Visible() || len(h.account.calls) > 0 {
			t.Fatalf("did not restore account trigger, compact=%t", compact)
		}
	}
}

func TestClientKeepAccountCloseOnlyForIdleDeleteFailure(t *testing.T) {
	for _, test := range []struct {
		name                    string
		closing, busy, callback bool
		phase                   account.Phase
		allowed                 bool
	}{
		{"idle close failure", true, false, true, account.DeleteFailed, true},
		{"busy close failure", true, true, true, account.DeleteFailed, false},
		{"normal failure", false, false, true, account.DeleteFailed, false},
		{"normal signed in close", true, false, true, account.SignedIn, false},
		{"unsaved failure", true, false, true, account.SaveFailed, false},
		{"no close callback", true, false, false, account.DeleteFailed, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newClientHarness(t, 800, 600)
			keeps := 0
			if test.callback {
				h.client.KeepAccountAndClose = func() { keeps++ }
			}
			h.status.Closing, h.status.AccountBusy, h.status.AccountPhase = test.closing, test.busy, test.phase
			h.ui.Frame()
			_, shown := h.ui.Find("保留登录并关闭")
			if shown != test.allowed || keeps != 0 {
				t.Fatal("keep-close gate or repaint action violated")
			}
			if shown {
				click(t, h.harness, "保留登录并关闭")
				h.ui.Frame()
				if keeps != 1 {
					t.Fatal("keep-close was not one explicit action")
				}
			}
			if h.account.closes != 0 || len(h.account.calls) != 0 || len(h.closes) != 0 {
				t.Fatal("shell independently closed or changed a domain owner")
			}
		})
	}
}

func TestClientPassesHistoryClosingStateWithoutAutomaticRecovery(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.status.Closing, h.status.HistoryPhase, h.status.HistoryError = true, history.Failed, history.Storage
	h.recent.state.Phase, h.recent.state.Error = history.Failed, history.Storage
	h.client.ShowHistory()
	h.ui.Frame()
	_, closeOffered := h.ui.AccessByRole(gui.RoleButton, "关闭应用")
	_, discardOffered := h.ui.AccessByRole(gui.RoleButton, "不确认保存并关闭")
	if !h.ui.HasText("历史记录清理未完成，请重试。") || closeOffered || discardOffered {
		t.Fatal("terminal cleanup failure was treated as ordinary history load failure")
	}
	if len(h.recent.calls) != 0 || len(h.closes) != 0 {
		t.Fatal("history failure recovered automatically")
	}
	click(t, h.harness, "重试")
	if !slices.Equal(h.recent.calls, []string{"retry"}) {
		t.Fatal("history recovery lost explicit action")
	}
	h.recent.state.Dirty, h.status.HistoryDirty = true, true
	h.ui.Frame()
	click(t, h.harness, "不确认保存并关闭")
	if !slices.Equal(h.closes, []bool{true}) {
		t.Fatal("history discard choice did not reach its existing controller action")
	}
}

func TestClientStatusCopyIsSafeAndNilViewsRemainUsable(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	for _, phase := range []struct {
		phase account.Phase
		text  string
	}{{account.SignedOut, "账号 · 未登录"}, {account.SignedIn, "账号 · 已登录"}, {account.Expired, "账号 · 登录失效"}} {
		h.status.AccountPhase = phase.phase
		h.ui.Frame()
		if !h.ui.HasText(phase.text) {
			t.Fatalf("account phase not distinguishable: %s", phase.text)
		}
	}
	sentinel := "private-status-sentinel"
	h.status = ClientStatus{AccountPhase: account.Phase(sentinel), AccountError: account.Code(sentinel), HistoryPhase: history.Phase(sentinel), HistoryError: history.Code(sentinel), Error: catalog.Code(sentinel)}
	h.ui.Frame()
	if h.ui.HasText(sentinel) || h.ui.HasText("LOCAL PREVIEW") {
		t.Fatal("shell exposed arbitrary status text")
	}
	empty := &Client{}
	ui := gui.NewTester(func() { empty.Render(func() ClientStatus { return ClientStatus{} }) }, 800, 600)
	for _, show := range []func(){empty.ShowCatalog, empty.ShowHistory, empty.ShowAccount} {
		show()
		ui.Frame()
		if empty.PlayerVisible() {
			t.Fatal("nil pane produced player visibility")
		}
	}
}

func TestSearchEditorAndRecentsAreScoped(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	h.ui.Frame()
	before := h.client.query
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Type("第一组")
	h.ui.Frame()
	h.client.rememberSearch("第一组")
	h.client.SetScope(2)
	h.ui.Frame()
	h.ui.Key(gui.Super, gui.KeyF)
	h.ui.Key(gui.Super, gui.KeyZ)
	h.ui.Frame()
	if before == h.client.query || h.client.query.Peek() != "" || len(h.client.recent.Peek()) > 0 {
		t.Fatal("search history crossed accounts")
	}
}
