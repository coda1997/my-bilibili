package browse

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
)

const maxFeedCards = 18

type Feed struct {
	grid
	available, live, eligible                    bool
	filter                                       int
	all                                          []catalog.Summary
	state                                        catalog.RecommendationState
	notice                                       string
	scope                                        uint64
	refresh, retry                               func(uint64, uint64) error
	focusRefresh, restoreRefresh, controlPending bool
	frame                                        *gui.Signal[feedPresentation]
	error                                        catalog.Code
}

func (g *Feed) Available() bool          { return g.available }
func (g *Feed) Live() bool               { return g.live }
func (g *Feed) ShowsAccountNotice() bool { return g.live && !g.eligible && g.notice != "" }
func (g *Feed) CanChangeLayout() bool    { return len(g.cards) > 0 || g.filter != 0 }

func (g *Feed) CanRefresh() bool {
	f := g.snapshot()
	return f.live && f.eligible && f.canRefresh && !f.pending && (f.phase == catalog.RecommendationReady || f.phase == catalog.RecommendationEmpty)
}

func (g *Feed) Refresh() { g.requestRefresh(g.snapshot()) }

func (g *Feed) Mount() {
	frame := gui.NewSignal(g.snapshot())
	g.frame = frame
	gui.OnCleanup(func() {
		if g.frame == frame {
			g.frame = nil
		}
	})
}

func (g *Feed) ResetScroll() {
	g.Hide()
	g.scroll = gui.NewScrollState()
}

func (g *Feed) Hide() {
	g.grid.Hide()
	g.focusRefresh, g.restoreRefresh = false, false
	g.error = catalog.None
}

type feedPresentation struct {
	batch, scope, revision             uint64
	list                               bool
	filter                             int
	phase                              catalog.RecommendationPhase
	status                             string
	live, eligible, pending, hasVideos bool
	canRefresh, canRetry               bool
	openError                          catalog.Code
}

func (f feedPresentation) loading() bool {
	return f.live && f.eligible && !f.hasVideos && (f.phase == catalog.RecommendationInitial || f.phase == catalog.RecommendationLoading || f.pending)
}

func (g *Feed) SetCards(cards []catalog.Summary, covers video.Images, open func(catalog.Entry) error) {
	g.available, g.live = len(cards) > 0, false
	g.anchor = Bookmark{}
	g.batch++
	g.all = slices.Clone(cards[:min(maxFeedCards, len(cards))])
	g.filter = 0
	g.cards = g.all
	g.covers, g.open = covers, open
	g.Publish()
}

func (g *Feed) Update(scope uint64, state catalog.RecommendationState, eligible bool, notice string,
	covers video.Images, open func(catalog.Entry) error, refresh, retry func(uint64, uint64) error) {
	cards := state.Videos[:min(maxFeedCards, len(state.Videos))]
	if !eligible {
		cards = nil
	}
	changed := !slices.Equal(cards, g.all)
	// Successful acceptance keeps the submitted generation. Cancellation advances
	// it again while restoring the previous batch; that must not reset its view.
	accepted := state.Generation == g.state.Generation && (g.state.Refreshing || g.state.Phase == catalog.RecommendationLoading) ||
		state.Generation == g.state.Generation+1 && (g.controlPending && !g.state.Refreshing || g.state.Phase == catalog.RecommendationInitial)
	committed := state.LifecycleRevision != g.state.LifecycleRevision &&
		(state.Phase == catalog.RecommendationReady || state.Phase == catalog.RecommendationEmpty) && !state.Refreshing &&
		(accepted || changed)
	if scope != g.scope || state.LifecycleRevision != g.state.LifecycleRevision || !eligible {
		g.controlPending = false
	}
	if scope != g.scope || !eligible || committed {
		if scope != g.scope || g.eligible || committed {
			g.scroll = gui.NewScrollState()
		}
		g.restore = nil
		g.anchor = Bookmark{}
		g.error = catalog.None
		g.focusFallback = committed && !g.focusRefresh
		g.restoreRefresh = committed && (g.focusRefresh || len(state.Videos) == 0)
		if committed {
			g.focusRefresh = false
		}
	}
	if scope != g.scope || !eligible {
		g.focusRefresh, g.restoreRefresh = false, false
	}
	if scope != g.scope || !g.live || committed || g.eligible != eligible || changed {
		g.batch++
		g.all = slices.Clone(cards)
		if scope != g.scope || !g.live {
			g.filter = 0
		}
		g.cards = navigation.FilterDuration(g.all, g.filter)
	}
	g.available, g.live, g.eligible, g.scope = true, true, eligible, scope
	g.state, g.notice, g.covers, g.open, g.refresh, g.retry = state, notice, covers, open, refresh, retry
	if !eligible {
		g.visible, g.error = false, catalog.None
	}
	g.Publish()
}

func (g *Feed) snapshot() feedPresentation {
	frame := feedPresentation{
		list: g.list, filter: g.filter, batch: g.batch, scope: g.scope, revision: g.state.LifecycleRevision,
		phase: g.state.Phase, live: g.live, eligible: g.eligible, openError: g.error,
		hasVideos: len(g.cards) > 0, pending: g.controlPending || g.state.Refreshing,
		canRefresh: !g.state.Blocked && g.refresh != nil,
		canRetry:   g.state.Retryable && !g.state.Blocked && g.retry != nil,
	}
	switch {
	case frame.loading():
		frame.status = "正在加载推荐视频…"
	case g.filter != 0 && (!g.live || g.eligible) && !frame.hasVideos && g.state.Error == catalog.None:
		frame.status = "本批暂无「" + navigation.DurationLabel(g.filter) + "」的视频"
	case !g.eligible:
		frame.status = g.notice
	case g.state.Phase == catalog.RecommendationEmpty:
		frame.status = "暂无推荐视频"
	case g.state.Error != catalog.None:
		frame.status = feedback.ContentMessage(g.state.Error)
	}
	return frame
}

func (g *Feed) Publish() {
	if g.frame != nil {
		g.frame.Set(g.snapshot())
	}
}

func (g *Feed) Render(width, height float32, closing bool, options CardOptions) {
	frame := g.frame
	gui.Column().Key("client-feed").Style(style.Width(width), style.Height(height)).Children(func() {
		available := height
		gui.DynamicOn(frame.Get, func(current feedPresentation) {
			message := current.status
			if current.openError != catalog.None {
				message = feedback.ContentMessage(current.openError)
			}
			if message == "" {
				return
			}
			if !current.hasVideos {
				if current.loading() {
					feedback.Skeleton(width, available, current.list)
				} else if !current.eligible && current.canRetry {
					feedback.Centered(width, available, nil, message).Children(func() {
						feedback.Retry("home-retry-verify", "重新检查登录").Disabled(closing).OnClick(func() {
							if !g.eligible && g.retry != nil && current.revision == g.state.LifecycleRevision {
								g.retry(current.scope, current.revision)
							}
						})
					})
				} else if current.filter != 0 && (!current.live || current.eligible) && g.state.Error == catalog.None {
					feedback.Centered(width, available, nil, message).Children(func() {
						basic.Button("查看全部", basic.SecondaryAction).Style(style.Width(112)).Disabled(closing).OnClick(func() { g.selectDuration(current, 0) })
					})
				} else {
					feedback.Centered(width, available, basic.HomeIcon, message)
				}
				return
			}
			basic.Text(message).Key("client-feed-status").Style(style.Width(width), style.PaddingX(video.Padding),
				style.Height(40), style.MaxLines(2), basic.Secondary)
		})
		type viewport struct {
			batch  uint64
			notice bool
		}
		gui.DynamicOn(func() viewport {
			f := frame.Get()
			return viewport{f.batch, f.status != "" || f.openError != catalog.None}
		}, func(view viewport) {
			current := frame.Peek()
			if !current.hasVideos || current.live && !current.eligible {
				g.visible = false
				return
			}
			gridHeight := available
			if view.notice {
				gridHeight -= 40
			}
			g.renderGrid("推荐视频列表", width, max(1, gridHeight), closing, options, func(code catalog.Code) {
				g.error = code
				g.Publish()
			})
		})
	})
}

func (g *Feed) requestRefresh(frame feedPresentation) {
	if g.controlPending || !g.eligible || g.scope != frame.scope || g.state.LifecycleRevision != frame.revision || g.refresh == nil {
		return
	}
	if g.refresh(frame.scope, frame.revision) == nil {
		g.focusRefresh, g.controlPending = true, true
		g.Publish()
	}
}

func (g *Feed) controls(frame feedPresentation, closing bool) {
	valid := func() bool {
		return !closing && !g.controlPending && g.eligible && g.scope == frame.scope && g.state.LifecycleRevision == frame.revision
	}
	switch frame.phase {
	case catalog.RecommendationReady, catalog.RecommendationEmpty:
		caption := "换一换"
		if frame.filter != 0 && !frame.hasVideos {
			caption = "换一批看看"
		}
		button := basic.Action(basic.ToolbarAction).Label(caption).Key(fmt.Sprintf("client-feed-refresh-%d-%d", frame.scope, frame.revision)).Tooltip(caption).Disabled(closing || frame.pending || !frame.canRefresh)
		button.Children(func() {
			if frame.pending && frame.hasVideos {
				basic.Spinner().Label("正在更换推荐视频").Style(style.Size(14))
			} else {
				basic.Icon(basic.RefreshIcon, 17, basic.PrimaryInk)
			}
		})
		if g.restoreRefresh && !frame.pending {
			button.AutoFocus()
			g.restoreRefresh = false
		}
		button.OnClick(func() {
			if !closing {
				g.requestRefresh(frame)
			}
		})
	case catalog.RecommendationFailed:
		if frame.canRetry {
			feedback.Retry(fmt.Sprintf("client-feed-retry-%d-%d", frame.scope, frame.revision), "重试").
				Disabled(closing || frame.pending).OnClick(func() {
				if valid() && g.retry != nil && g.retry(frame.scope, frame.revision) == nil {
					g.controlPending = true
					g.Publish()
				}
			})
		}
	}
}

func (g *Feed) selectDuration(frame feedPresentation, index int) {
	if frame.batch != g.batch || index == g.filter {
		return
	}
	g.filter = index
	g.cards = navigation.FilterDuration(g.all, index)
	g.resetLayout()
	g.error = catalog.None
	g.Publish()
}

func (g *Feed) filters(frame feedPresentation, closing, compact bool) {
	choose := func(index int) { g.selectDuration(frame, index) }
	if compact {
		navigation.DurationMenu(frame.filter, closing, choose)
	} else {
		navigation.DurationFilters(frame.filter, closing, choose)
		basic.Spacer()
	}
	basic.ToolbarGroup().Children(func() {
		for i, option := range []struct {
			label string
			icon  *gui.SVG
		}{{"网格视图", basic.GridIcon}, {"列表视图", basic.ListIcon}} {
			list := i == 1
			selected := func() bool { return frame.list == list }
			button := basic.Segment(selected).KeepFocus().Key(fmt.Sprintf("feed-layout-%d", i)).Label(option.label).Tooltip(option.label).Disabled(closing).Style(style.Width(34))
			button.Children(func() { basic.Icon(option.icon, 16, basic.PrimaryInk) })
			button.OnClick(func() {
				if frame.batch == g.batch {
					g.SetList(list)
				}
			})
		}
	})
}

func (g *Feed) SetList(list bool) {
	if g.list == list {
		return
	}
	g.PrepareReflow()
	g.list = list
	g.batch++
	g.error = catalog.None
	g.Publish()
}

func (g *Feed) Toolbar(closing, compact bool) {
	gui.DynamicOn(g.frame.Get, func(frame feedPresentation) {
		if frame.loading() && frame.phase != catalog.RecommendationEmpty {
			basic.LoadingLabel(frame.status)
			return
		}
		if frame.hasVideos || frame.filter != 0 {
			g.filters(frame, closing, compact)
		}
		if frame.live && frame.eligible {
			g.controls(frame, closing)
		}
	})
}
