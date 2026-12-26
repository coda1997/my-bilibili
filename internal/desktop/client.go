package desktop

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	accountview "my-bilibili/internal/desktop/pages/account"
	"my-bilibili/internal/desktop/pages/browse"
	catalogview "my-bilibili/internal/desktop/pages/catalog"
	historyview "my-bilibili/internal/desktop/pages/history"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/history"
)

type AccountProfile struct {
	Name, AvatarID string
	Covers         video.Images
}

// ClientStatus contains presentation state only. Composition owns all account,
// content, persistence and close decisions, including rechecking button actions.
type ClientStatus struct {
	Profile                   AccountProfile
	AccountPhase              account.Phase
	AccountError              account.Code
	AccountBusy, Stored       bool
	HistoryPhase              history.Phase
	HistoryError              history.Code
	HistoryDirty, HistoryBusy bool
	Switching, Closing        bool
	Error                     catalog.Code
}

type clientRoute uint8

const (
	catalogTab clientRoute = iota
	playerTab
	historyTab
	accountTab
	feedTab
	followingTab
	cloudTab
	laterTab
	favoritesTab
	creatorTab
)

// Client mounts the feature views on the UI thread. It never starts or closes
// their controllers, performs I/O, or owns the native window. Show methods are
// explicit transitions.
type Client struct {
	Wake                       func()
	UseBrandAccent             func() bool
	SaveAction                 SaveAction
	save                       saveDialog
	OpenCreator                func(int64) error
	CreatorAction              func(*CreatorVisit, CreatorAction) error
	VideoLink                  func(catalog.VideoID, bool) error
	LocalHistory               func() []history.Record
	Catalog                    *catalogview.View
	History                    *historyview.View
	Account                    *accountview.View
	KeepAccountAndClose        func()
	Leave                      func(NavigationID)
	PreviousVideo              func(NavigationID) bool
	RetryOpen                  func(NavigationID) error
	Suspend                    func(NavigationID, TemporaryPane)
	RecommendationRouteChanged func(bool)
	LibraryAction              func(browse.State, browse.Action) error
	LibraryRouteChanged        func()

	tab, accountOrigin           clientRoute
	player                       *playerview.View
	sidebarHidden, playerSidebar bool
	mountedFullscreen            bool
	mounted                      *playerview.View
	paneEpoch                    uint64
	paneNotice                   bool
	watchTitle                   *gui.Signal[string]
	query                        *gui.Signal[string]
	recent                       *gui.Signal[[]string]
	searchInput                  *gui.TextInputElement
	contentFocus                 gui.Element
	context                      *gui.Context
	popup                        *gui.Signal[bool]

	presentation            *gui.Signal[clientPresentation]
	status                  func() ClientStatus
	nextFrame               *gui.FrameLoop
	focusField, focusRoute  bool
	focusAccount            bool
	openFromField           bool
	scope, sequence         uint64
	navigation              NavigationID
	entry                   catalog.Entry
	bookmark                returnBookmark
	opening                 video.Opening
	openError               catalog.Code
	canRetry, suspendFailed bool
	feed                    browse.Feed
	library                 browse.Library
	creator, pendingCreator *CreatorVisit
}

type clientPane struct {
	historyReady                         bool
	tab                                  clientRoute
	navigation                           NavigationID
	player                               *playerview.View
	epoch                                uint64
	catalog                              *catalogview.View
	history                              *historyview.View
	account                              *accountview.View
	openError                            catalog.Code
	canRetry, closing, full, hideSidebar bool
	recommendations, playerSidebar       bool
}

type clientPresentation struct {
	scope uint64
	ClientStatus
	pane                          clientPane
	inputDisabled, backDisabled   bool
	keep, paneNotice, suspendFail bool
}

func (v *Client) ShowCatalog() { v.browse(catalogTab) }
func (v *Client) ShowHistory() { v.show(historyTab) }
func (v *Client) ShowAccount() { v.show(accountTab) }

func (v *Client) DismissAccount() {
	if v.tab == accountTab {
		v.show(v.accountOrigin)
		v.focusAccount = true
	}
}

func (v *Client) show(tab clientRoute) {
	if v.tab == tab {
		return
	}
	v.dismissSave()
	previousSection := v.LibrarySection()
	if v.tab == playerTab {
		v.detachPlayer()
	}
	switch v.tab {
	case catalogTab:
		if pane := v.Catalog; pane != nil {
			pane.Hide()
		}
	case feedTab:
		v.feed.Hide()
	case creatorTab:
		v.creator.view.Hide()
		if tab != accountTab {
			v.creator = nil
		}
	case followingTab, cloudTab, laterTab, favoritesTab:
		v.library.Hide()
	case historyTab:
		if pane := v.History; pane != nil {
			pane.Hide()
		}
	case accountTab:
		if pane := v.Account; pane != nil {
			if err := pane.Hide(); err != nil || pane.DismissFailed() {
				v.paneNotice = true
			}
		}
	}
	if tab == accountTab {
		v.accountOrigin = v.tab
		v.paneNotice = false
		if pane := v.Account; pane != nil {
			pane.Show()
		}
	}
	v.focusField, v.focusRoute, v.focusAccount = false, false, false
	v.tab = tab
	if previousSection != v.LibrarySection() && v.LibraryRouteChanged != nil {
		v.LibraryRouteChanged()
	}
	v.playerSidebar = false
	v.paneEpoch++
	v.invalidate()
	if v.RecommendationRouteChanged != nil {
		v.RecommendationRouteChanged(tab == feedTab)
	}
}

func (v *Client) detachPlayer() {
	if player := v.player; player != nil {
		player.Detach()
	}
	v.paneEpoch++
	v.mounted = nil
}

// PlayerVisible reports current mount intent, not a painted picture or native
// window visibility. Composition must also check its window and current engine.
func (v *Client) PlayerVisible() bool {
	if v.player == nil || v.mounted != v.player || v.player.Fullscreen() != v.mountedFullscreen {
		return false
	}
	return v.tab == playerTab
}

func (v *Client) snapshot() clientPresentation {
	status := v.status()
	pane := clientPane{
		tab: v.tab, navigation: v.navigation, player: v.player, epoch: v.paneEpoch,
		openError: v.openError, canRetry: v.canRetry && v.RetryOpen != nil,
		closing: status.Closing, hideSidebar: v.sidebarHidden && v.tab != playerTab, playerSidebar: v.playerSidebar, recommendations: v.feed.Available(),
	}
	switch v.tab {
	case accountTab:
		pane.account = v.Account
	case historyTab:
		pane.history = v.History
	case playerTab:
		pane.full = v.player != nil && v.player.Fullscreen()
	case catalogTab:
		pane.catalog = v.Catalog
		pane.historyReady = status.HistoryPhase == history.Ready
	case favoritesTab, followingTab, cloudTab, laterTab, creatorTab:
		pane.historyReady = status.HistoryPhase == history.Ready
	case feedTab:
		pane.historyReady = status.HistoryPhase == history.Ready
		// The feed already explains how to sign in again in place of the cards.
		if v.feed.ShowsAccountNotice() && status.AccountError == account.ExpiredSession {
			status.AccountError = account.None
		}
	}
	return clientPresentation{
		scope: v.scope, ClientStatus: status, pane: pane,
		inputDisabled: status.Closing || v.Catalog == nil || !v.Catalog.AcceptsInput(),
		backDisabled:  status.Closing || v.Leave == nil || !v.matches(v.navigation),
		keep:          status.Closing && status.AccountPhase == account.DeleteFailed && !status.AccountBusy && v.KeepAccountAndClose != nil,
		paneNotice:    v.paneNotice, suspendFail: v.suspendFailed && v.tab == playerTab,
	}
}

func (v *Client) invalidate() {
	if v.Wake != nil {
		v.Wake()
	}
	if v.nextFrame != nil {
		v.nextFrame.Start()
	}
}

func (v *Client) Refresh() {
	if v.presentation == nil {
		return
	}
	v.presentation.Set(v.snapshot())
	if v.focusField && v.searchInput != nil && !v.presentation.Peek().inputDisabled {
		v.focusField = false
		v.searchInput.AutoFocus()
	}
	switch v.tab {
	case accountTab:
		if v.Account != nil {
			v.Account.Refresh()
		}
	case historyTab:
		if v.History != nil {
			v.History.Refresh()
		}
	case playerTab:
		if v.PlayerVisible() {
			v.mounted.Refresh()
		}
	case catalogTab:
		if v.Catalog != nil {
			v.Catalog.Refresh()
		}
	case feedTab:
		v.feed.Publish()
	}
}

func (v *Client) Render(status func() ClientStatus) {
	context := gui.Current()
	basic.FollowAppearance(context, v.UseBrandAccent)
	context.Root().Style(basic.ClearBackground)
	v.status = status
	v.context = context
	// MyGo emits KeyBack for a committed macOS swipe or a mouse back button.
	gui.Shortcut(0, gui.KeyBack, func() {
		if !context.ShortcutRepeated() {
			v.Perform(Back)
		}
	})
	v.watchTitle = gui.NewSignal("")
	v.query = gui.NewSignal("")
	v.recent = gui.NewSignalFunc([]string(nil), slices.Equal[[]string])
	v.feed.Mount()
	gui.OnCleanup(func() { v.recent = nil; v.query = nil; v.watchTitle = nil })
	v.presentation = gui.NewSignal(v.snapshot())
	v.setupSave()
	v.setupToasts(context)
	v.nextFrame = gui.OnFrame(func(gui.Frame) bool {
		v.Refresh()
		return false
	})
	gui.OnCleanup(func() {
		v.mounted, v.presentation, v.nextFrame, v.status, v.context = nil, nil, nil, nil, nil
	})
	type layout struct {
		clientPane
		width, height float32
	}
	gui.DynamicOn(func() bool { return v.presentation.Get().pane.full }, func(full bool) {
		if full {
			gui.DynamicOn(func() layout {
				pane, size := v.presentation.Get().pane, context.Size().Get()
				return layout{pane, size.Width, size.Height}
			}, func(body layout) {
				v.paintPlayer(context, body.player, body.width, body.height, true, func() bool { return true })
			})
			return
		}
		shell := gui.Column().Key("client-shell").Style(style.Size(style.Fill))
		basic.OnInteraction(shell, func() {
			if v.player != nil && v.player.Panel != nil {
				v.player.Panel.Restore = playerview.RelatedPosition{}
			}
		})
		shell.Children(func() {
			toolbar := v.toolbar()
			bodyLayout := func() layout {
				frame, size := v.presentation.Get(), context.Size().Get()
				return layout{frame.pane, size.Width, max(size.Height-ToolbarHeight, 1)}
			}
			gui.Row().Key("client-body").Style(style.Width(style.Fill), style.Grow(1), basic.SidebarBackground(context)).Children(func() {
				var sidebar gui.Element
				basic.SidebarTransition(func() bool {
					body := bodyLayout()
					return sidebarWidth(body.clientPane, body.width) > 0
				}, func(rail gui.Element) {
					sidebar = rail
					rail.Children(func() {
						gui.DynamicOn(func() layout {
							body := bodyLayout()
							// Keep the outgoing rail intact until its exit finishes.
							body.hideSidebar, body.playerSidebar = false, true
							return body
						}, func(body layout) { v.sidebar(body.clientPane, body.height) })
					})
				})
				gui.DynamicOn(bodyLayout, func(body layout) {
					width := max(body.width-sidebarWidth(body.clientPane, body.width), 1)
					v.contentFocus = gui.Box().Focusable().TabStop(false).Style(style.Width(width), style.Height(body.height), basic.ContentBackground)
					v.contentFocus.Children(func() {
						v.renderPane(context, body.clientPane, width, body.height, func() bool {
							return !context.FocusTakesText() && !toolbar.FocusWithin() && !sidebar.FocusWithin() && (v.popup == nil || !v.popup.Peek())
						})
						if body.tab != playerTab {
							gui.Show(func() bool { return !context.Preferences().ReduceTransparency }, func() {
								basic.ScrollEdge(gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(width), style.Height(8)))
							})
						}
					})
				})
			})
			// A blocking close decision must remain available until resolved.
			gui.Show(func() bool { return v.presentation.Get().keep }, func() {
				basic.Button("保留登录并关闭", basic.SecondaryAction).Key("client-keep-account-close").Style(style.Position(style.Absolute), style.Right(22), style.Bottom(22), style.Height(34)).OnClick(func() {
					if v.snapshot().keep {
						v.KeepAccountAndClose()
						v.invalidate()
					}
				})
			})
		})
	})
}

func (v *Client) renderPane(context *gui.Context, pane clientPane, width, height float32, shortcuts func() bool) {
	switch pane.tab {
	case accountTab:
		if pane.account != nil {
			pane.account.Identity = func() string { return v.presentation.Get().Profile.Name }
			pane.account.RenderSized(context, width)
		} else {
			clientPlaceholder(width, height, "账号面板暂不可用。")
		}
	case historyTab, cloudTab:
		v.renderHistory(context, pane, width, height)
	case playerTab:
		v.renderDetail(context, pane, width, height, shortcuts)
	case feedTab:
		options := v.cardOptions()
		options.Progress = v.localProgress()
		v.feed.Render(width, height, pane.closing, options)
	case followingTab, laterTab, favoritesTab:
		v.renderLibrary(width, height, pane.closing)
	case creatorTab:
		v.renderCreator(width, height, pane.closing)
	default:
		if pane.catalog != nil {
			pane.catalog.Wake = v.Wake
			pane.catalog.Progress = v.localProgress()
			pane.catalog.Recent = v.recentSearches
			pane.catalog.OpenCreator = v.OpenCreator
			pane.catalog.SetQuery = func(query string) { v.query.Set(query); v.rememberSearch(query) }
			pane.catalog.Typing = func() bool { return v.query.Get() != "" }
			pane.catalog.EditQuery = v.editQuery
			pane.catalog.Render(context, width, height)
		} else {
			clientPlaceholder(width, height, "搜索页面正在准备…")
		}
	}
}

func (v *Client) paintPlayer(c *gui.Context, player *playerview.View, width, height float32, full bool, shortcuts func() bool) {
	if player == nil || player != v.player || v.tab != playerTab {
		return
	}
	tab := v.tab
	// A new video may restart native generation numbering. Retire GUI capture
	// by view identity as well, while retaining the public child control keys.
	gui.Box().Key(fmt.Sprintf("client-player-mount-%d", v.paneEpoch)).Style(style.Width(width), style.Height(height), style.Overflow(style.Clip)).Children(func() {
		id := v.navigation
		player.RenderEmbedded(c, width, height, playerview.Host{
			Back: func() { v.leavePlayer(id) }, Shortcuts: shortcuts,
			Actions: v.cardActions(), Opening: v.opening,
		})
		gui.Watch(player.TheaterTitle, func(title, _ string) { v.watchTitle.Set(title) })
	})
	if player == v.player && tab == v.tab && player.Fullscreen() == full {
		v.mounted, v.mountedFullscreen = player, full
	}
}

func clientPlaceholder(width, height float32, text string) {
	gui.Column().Style(style.Width(width), style.Height(height), style.Padding(24)).Children(func() {
		basic.Text(text).Style(style.Width(max(width-48, 1)), basic.Status, basic.SecondaryInk)
	})
}

func accountLabel(s ClientStatus) string {
	switch s.AccountPhase {
	case account.SignedIn:
		return "已登录"
	case account.SignedOut:
		return "未登录"
	case account.Expired:
		return "登录失效"
	case account.SaveFailed, account.DeleteFailed, account.VerifyFailed, account.Failed:
		return "需要处理"
	default:
		if s.AccountBusy {
			return "处理中"
		}
		if s.Stored {
			return "已保存登录"
		}
		return "待确认"
	}
}

func accountMessage(code account.Code) string {
	switch code {
	case account.Storage:
		return "登录保存操作未完成，请在账号页处理。"
	case account.Network:
		return "账号暂时无法连接网络，请在账号页重试。"
	case account.Timeout:
		return "账号请求超时，请在账号页重试。"
	case account.ExpiredSession:
		return "登录已失效，请在账号页重新登录。"
	case account.Missing:
		return "尚未保存登录，可以在账号页扫码登录。"
	case account.Busy:
		return "账号操作尚未完成，请稍候。"
	case account.Canceled:
		return "账号操作已取消。"
	case account.Closed:
		return "账号会话已关闭。"
	case account.ServiceRejected:
		return "登录服务暂时无法完成请求，请在账号页重试。"
	default:
		return "账号操作未完成，请在账号页处理。"
	}
}

func historyMessage(s ClientStatus) string {
	if s.Closing || s.HistoryPhase == history.Loading {
		return ""
	}
	if s.HistoryError == history.Uncertain || s.HistoryPhase == history.Failed && s.HistoryDirty {
		return "最新播放进度尚未确认保存，请在历史页处理。"
	}
	switch s.HistoryError {
	case history.None:
		return ""
	case history.InUse:
		return "本机历史记录被占用"
	case history.LockUnsupported:
		return "当前系统无法安全访问历史记录，当前播放进度暂不保存。"
	case history.Corrupt, history.UnsupportedVersion:
		return "历史记录无法读取，原文件已保留，请在历史页处理。"
	case history.Closed:
		return "历史记录已关闭。"
	default:
		return "历史记录暂不可用，请在历史页重试。"
	}
}
