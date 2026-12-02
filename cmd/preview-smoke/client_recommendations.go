package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

const recommendationsCards = 12

type recommendationsViewport struct {
	browseViewport
	scroll float64
}

func recommendationsFeedReady(o clientObserved, calls int) bool {
	return o.AccountPhase == account.SignedOut && o.AccountError == account.None && !o.Authenticated && !o.Stored &&
		o.AccountEpoch == 0 && o.ScopeRevision > 0 && !o.Closing && !o.Closed &&
		o.FeedPhase == "ready" && o.FeedError == catalog.None && o.FeedCalls == calls &&
		o.FeedActive == 0 && o.FeedPeak == 1 && o.FeedCount == recommendationsCards && o.SearchCalls == 0 && o.SearchActive == 0
}

// The recording scene renders every card, including offscreen cards, in source
// order. Check the entire rendered batch, not just its first visible row or the
// observation count: an appended old batch must never pass as a replacement.
func renderedRecommendations(tree treeResult, first int) (recommendationsViewport, error) {
	grid, err := uniqueNode(tree.Nodes, browseGridKey)
	if err != nil || grid.ID == "" || !grid.Bounds.complete || grid.Bounds.Width < 200 || grid.Bounds.Height < 200 {
		return recommendationsViewport{}, errors.New("rendered recording-feed viewport unavailable")
	}
	v := recommendationsViewport{browseViewport: browseViewport{viewport: grid.Bounds}}
	count := 0
	ids := map[string]bool{grid.ID: true}
	var previous rectangle
	for _, card := range tree.Nodes {
		key, ok := card.Key.(string)
		if !ok || !strings.HasPrefix(key, "recommendation-") {
			continue
		}
		number := first + count
		if count >= recommendationsCards || key != browseCardKey(number) || card.ID == "" || ids[card.ID] ||
			card.Label != fmt.Sprintf("原创推荐视频 %02d · 测试 UP 主 · 00:30", number) ||
			!card.Bounds.complete || card.Bounds.Width <= 0 || card.Bounds.Height <= 0 ||
			count > 0 && (card.Bounds.Y < previous.Y || card.Bounds.Y == previous.Y && card.Bounds.X <= previous.X) {
			return recommendationsViewport{}, errors.New("recording-feed cards differ from the exact ordered replacement batch")
		}
		ids[card.ID] = true
		if count == 0 {
			// desktop/client_feed.go places row one 18pt inside the scroll
			// viewport. Its rendered displacement exposes actual scroll Y.
			v.scroll = 18 - (card.Bounds.Y - grid.Bounds.Y)
		}
		if browseVisible(card, grid.Bounds) {
			if v.anchor == "" {
				v.anchor, v.offset = key, card.Bounds.Y-grid.Bounds.Y
			}
			if tree.Focus == card.ID {
				v.focus = key
			}
		}
		previous = card.Bounds
		count++
	}
	if count != recommendationsCards || v.anchor == "" {
		return recommendationsViewport{}, errors.New("recording-feed batch missing cards or visible content")
	}
	return v, nil
}

func recommendationsRefreshControl(tree treeResult) (node, error) {
	var control node
	count := 0
	for _, n := range tree.Nodes {
		key, ok := n.Key.(string)
		if ok && strings.HasPrefix(key, "client-feed-refresh-") {
			control, count = n, count+1
		}
	}
	if count != 1 || control.ID == "" || control.Label != "换一换" || !fullscreenRectangle(control.Bounds) ||
		slices.Contains(control.States, "disabled") || slices.Contains(control.States, "offscreen") {
		return node{}, errors.New("current recording-feed refresh control unavailable")
	}
	return control, nil
}

func recommendationsRefreshSettled(tree treeResult) bool {
	o, err := clientObservation(tree.Nodes)
	v, viewErr := renderedRecommendations(tree, 13)
	control, controlErr := recommendationsRefreshControl(tree)
	grid, gridErr := uniqueNode(tree.Nodes, browseGridKey)
	return err == nil && recommendationsFeedReady(o, 2) && viewErr == nil && v.anchor == browseCardKey(13) &&
		math.Abs(v.scroll) <= 1 && controlErr == nil && gridErr == nil && tree.Focus != "" &&
		(tree.Focus == control.ID || tree.Focus == grid.ID)
}

// Resolve and focus the current revision's button, then observe focus before
// sending a real Enter key. Never press the refresh action through automation.
func (c *client) recommendationsRefresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tree, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		_, err := recommendationsRefreshControl(tree)
		return err == nil
	})
	if err != nil {
		return err
	}
	control, _ := recommendationsRefreshControl(tree)
	if err = c.call(ctx, "act", map[string]any{"window": c.window, "id": control.ID, "action": "focus"}, nil); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		current, err := recommendationsRefreshControl(tree)
		return err == nil && current.ID == control.ID && tree.Focus == control.ID
	}); err != nil {
		return err
	}
	return c.key(ctx, "Enter")
}

func recommendationsBackDrained(o clientObserved, navigation uint64) bool {
	return recommendationsFeedReady(o, 2) && o.Navigation == navigation && o.PlaybackPart == 0 &&
		o.Playback.State == playback.Closed && o.Resources == (mpv.Resources{}) && o.PendingOwners == 0 &&
		o.SourceActive == 0 && o.DanmakuActiveRequests == 0 && o.CachedEntries == 0 && o.CachedSegments == 0 &&
		o.VisibleComments == 0 && o.TextLayouts == 0 && !o.Resolving && !o.Resuming && !o.DesiredPlaying &&
		!o.VideoTrack && !o.AudioTrack && !o.PicturePresented
}

func recommendationsReturned(tree treeResult, mark recommendationsViewport, card string, navigation uint64, reflow bool) bool {
	o, err := clientObservation(tree.Nodes)
	v, viewErr := renderedRecommendations(tree, 13)
	if err != nil || viewErr != nil || !recommendationsBackDrained(o, navigation) || v.focus != card {
		return false
	}
	if reflow {
		return v.viewport.Width < mark.viewport.Width && v.scroll > 1
	}
	return restoredBrowse(mark.browseViewport, v.browseViewport, card) && math.Abs(v.scroll-mark.scroll) <= 1
}

func recommendationsClosed(o clientObserved) bool {
	// Retain the shared strict close parser's complete native/HTTP/cache checks.
	// This scene additionally requires an actual closed feed and exact call count.
	return o.Closed && o.PendingOwners == 0 && o.FeedPhase == "closed" && o.FeedActive == 0 && o.FeedCalls == 2 && o.SearchCalls == 0
}

func (c *client) recommendationsWindowUntil(ctx context.Context, id int, width, height float64) (window, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		w, err := c.identify(ctx)
		if err != nil {
			return window{}, err
		}
		if w.ID == id && math.Abs(w.ContentBounds.Width-width) <= 1 && math.Abs(w.ContentBounds.Height-height) <= 1 {
			return w, nil
		}
		if err = wait(ctx, 25*time.Millisecond); err != nil {
			return window{}, err
		}
	}
}

func recommendationsWideLayout(tree treeResult, w window) bool {
	bar, barErr := uniqueNode(tree.Nodes, "client-toolbar")
	grid, gridErr := uniqueNode(tree.Nodes, browseGridKey)
	bounds := w.ContentBounds
	// The rendered scroll viewport must catch up with the settled native resize.
	return tree.Window == w.ID && math.Abs(bounds.Width-1120) <= 1 && math.Abs(bounds.Height-760) <= 1 &&
		barErr == nil && math.Abs(bar.Bounds.Width-1120) <= 1 && gridErr == nil &&
		math.Abs(grid.Bounds.Y+grid.Bounds.Height-bounds.Height) <= 1
}

func recommendationsCompactLayout(tree treeResult, compact, wide window) bool {
	bar, err := uniqueNode(tree.Nodes, "client-toolbar")
	bounds := compact.ContentBounds
	return compact.ID == wide.ID && tree.Window == compact.ID && math.Abs(bounds.Width-800) <= 1 &&
		math.Abs(bounds.Height-600) <= 1 && bounds.Height < wide.ContentBounds.Height &&
		err == nil && math.Abs(bar.Bounds.Width-800) <= 1
}

func (c *client) clientRecommendationsScene(ctx context.Context, dir string, r *report) error {
	initial, err := c.clientUntil(ctx, 10*time.Second, func(o clientObserved) bool {
		return recommendationsFeedReady(o, 1) && o.HistoryPhase == history.Ready && !o.HistoryBusy &&
			o.HistoryError == history.None && o.HistoryCount == 0 && o.CoverRetained > 0 && o.CoverRetained <= 12
	})
	if err != nil {
		return fmt.Errorf("guest first recording-feed batch: %w", err)
	}
	if err = c.act(ctx, "e2e-wide"); err != nil {
		return err
	}
	w, err := c.recommendationsWindowUntil(ctx, c.window, 1120, 760)
	if err != nil {
		return fmt.Errorf("recommendations wide native window unavailable: %w", err)
	}
	tree, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedRecommendations(tree, 1)
		return err == nil && math.Abs(v.scroll) <= 1 && recommendationsWideLayout(tree, w)
	})
	if err != nil {
		return fmt.Errorf("ordered first batch at wide layout: %w", err)
	}
	top, _ := renderedRecommendations(tree, 1)
	if err = c.browseLayoutCapture(ctx, dir, "recommendations-wide-first.png"); err != nil {
		return err
	}
	r.passClient("recommendations-cold-guest-batch", "SignedOut memory-only scene; one admitted feed call, 12 ordered cards, cold covers and zero Search at 1120x760", initial)
	if err = c.wheelBrowse(ctx, top.viewport, 470); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedRecommendations(tree, 1)
		return err == nil && v.scroll > top.scroll+1 && v.anchor != top.anchor
	}); err != nil {
		return fmt.Errorf("recording-feed real wheel: %w", err)
	}
	if err = c.recommendationsRefresh(ctx); err != nil {
		return fmt.Errorf("keyboard 换一换: %w", err)
	}
	tree, err = c.browseTreeUntil(ctx, recommendationsRefreshSettled)
	if err != nil {
		return fmt.Errorf("replacement order, scroll reset and keyboard focus: %w", err)
	}
	replaced, _ := clientObservation(tree.Nodes)
	r.passClient("recommendations-keyboard-replacement", "Enter on focused 换一换 admits call 2; exactly BV13..24 replace BV1..12, rendered scroll Y is zero and focus remains on refresh or list", replaced)
	if err = c.browseLayoutCapture(ctx, dir, "recommendations-wide-replaced.png"); err != nil {
		return err
	}
	top, _ = renderedRecommendations(tree, 13)
	if err = c.wheelBrowse(ctx, top.viewport, 470); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedRecommendations(tree, 13)
		return err == nil && v.scroll > 1 && v.anchor != top.anchor
	})
	if err != nil {
		return fmt.Errorf("replacement batch wheel: %w", err)
	}
	mark, _ := renderedRecommendations(tree, 13)
	selected, err := strconv.Atoi(strings.TrimPrefix(mark.anchor, "recommendation-BV"))
	if err != nil || selected < 14 || selected > 24 {
		return errors.New("scrolled replacement card identity unavailable")
	}
	if err = c.browseClick(ctx, tree, mark.anchor, mark.viewport); err != nil {
		return err
	}
	parts := 2
	if selected == 18 {
		parts = 1 // The unchanged shared synthetic detail scene has one part for BV18.
	}
	current, err := c.browseReady(ctx, initial, selected, parts)
	if err != nil {
		return fmt.Errorf("replacement card same-window open: %w", err)
	}
	if err = c.clientPopup(ctx, "danmaku-menu", "danmaku-visible"); err != nil {
		return err
	}
	if err = c.key(ctx, "Escape"); err != nil {
		return err
	}
	if _, err = c.clientPlay(ctx); err != nil {
		return fmt.Errorf("replacement card explicit Play: %w", err)
	}
	current, err = c.browseMotion(ctx, dir, "recommendations-playing", w, selected, 1)
	if err != nil {
		return fmt.Errorf("replacement exact BV/CID and fitted motion: %w", err)
	}
	if !recommendationsFeedReady(current, 2) {
		return errors.New("opening or playing a card changed admitted feed calls")
	}
	r.passClient("recommendations-same-window-play", fmt.Sprintf("BV%010d/CID%d explicitly played; two changing fitted-video captures with advancing native time in the original window", selected, selected*100+1), current)
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return recommendationsReturned(tree, mark, mark.anchor, current.Navigation, false)
	})
	if err != nil {
		return fmt.Errorf("same-batch Back anchor/focus and zero reload: %w", err)
	}
	back, _ := clientObservation(tree.Nodes)
	r.passClient("recommendations-back-no-reload", "exact batch-2 order, card focus and rendered anchor/offset restored within 1pt; native playback drained and FeedCalls remains 2", back)
	if err = c.key(ctx, "Enter"); err != nil {
		return err
	}
	reopened, err := c.browseReady(ctx, back, selected, parts)
	if err != nil {
		return fmt.Errorf("restored recommendation keyboard open: %w", err)
	}
	if err = c.act(ctx, "e2e-narrow"); err != nil {
		return err
	}
	compact, err := c.recommendationsWindowUntil(ctx, w.ID, 800, 600)
	if err != nil {
		return fmt.Errorf("recommendation resize changed owned window or missed 800x600: %w", err)
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return recommendationsCompactLayout(tree, compact, w) && matchesBrowseMedia(tree, selected, 1, reopened)
	})
	if err != nil {
		return fmt.Errorf("compact recommendation player: %w", err)
	}
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return recommendationsReturned(tree, mark, mark.anchor, reopened.Navigation, true)
	})
	if err != nil {
		return fmt.Errorf("compact Back stable-ID focus and zero reload: %w", err)
	}
	if err = c.browseLayoutCapture(ctx, dir, "recommendations-compact-return.png"); err != nil {
		return err
	}
	back, _ = clientObservation(tree.Nodes)
	r.passClient("recommendations-responsive-return", "Enter reopens the restored BV; 800x600 Back returns to that visible stable ID on the unchanged ordered batch with exactly two feed admissions", back)
	return nil
}

func runRecommendations(ctx context.Context, executable, dir string, r *report) error {
	return scenarioInvocation(ctx, executable, "recommendations", "", "recommendations", "", dir, r, func(ctx context.Context, c *client, p *ownedProcess) error {
		if err := c.clientRecommendationsScene(ctx, dir, r); err != nil {
			return err
		}
		if err := c.act(ctx, "e2e-close-window"); err != nil {
			return err
		}
		p.closeRequested = true
		if !p.await(5*time.Second) || p.exit != nil {
			return errors.New("recommendations client did not finish owned close")
		}
		closed, err := clientClosed(p)
		if err != nil {
			return err
		}
		if !recommendationsClosed(closed) {
			return errors.New("recommendations close retained feed work or changed feed count")
		}
		r.passClient("recommendations-feed-closed", "strict closed receipt: PendingOwners=0, FeedActive=0, FeedPhase=closed, FeedCalls=2, all native/HTTP/cache owners retired", closed)
		return nil
	})
}
