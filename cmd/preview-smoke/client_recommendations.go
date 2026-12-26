package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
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

const (
	recommendationsCards    = 12
	signedInRecommendations = "recommendations-signed-in"
)

func isRecommendationScene(scene string) bool {
	return scene == "recommendations" || scene == signedInRecommendations
}

type recommendationsViewport struct {
	browseViewport
	scroll float64
	cards  []rectangle
}

func recommendationsFeedReady(o clientObserved, calls, count int, want account.Phase) bool {
	guest := o.AccountPhase == account.SignedOut && o.AccountError == account.None && !o.Authenticated &&
		!o.Stored && !o.Restored && o.AccountEpoch == 0 && o.ScopeRevision > 0
	return o.AccountPhase == want && (guest || clientRestoredAccount(o)) && !o.Closing && !o.Closed &&
		o.FeedPhase == "ready" && o.FeedError == catalog.None && o.FeedCalls == calls &&
		o.FeedActive == 0 && o.FeedPeak == 1 && o.FeedCount == count && o.SearchCalls == 0 && o.SearchActive == 0
}

func recommendationsSameScope(o, prior clientObserved, calls, count int) bool {
	return recommendationsFeedReady(o, calls, count, prior.AccountPhase) && o.AccountEpoch == prior.AccountEpoch && o.ScopeRevision == prior.ScopeRevision
}

// Only a contiguous window of complete rows is mounted. The receipt checks
// the total; verify every mounted identity, label and position in that window.
func renderedRecommendations(tree treeResult, first int) (recommendationsViewport, error) {
	grid, err := uniqueNode(tree.Nodes, browseGridKey)
	if err != nil || grid.ID == "" || !grid.Bounds.complete || grid.Bounds.Width < 200 || grid.Bounds.Height < 200 {
		return recommendationsViewport{}, errors.New("rendered recording-feed viewport unavailable")
	}
	v := recommendationsViewport{browseViewport: browseViewport{viewport: grid.Bounds}}
	o, err := clientObservation(tree.Nodes)
	if err != nil || o.FeedCount != recommendationsCards && !(first == 1 && o.FeedCount == 2*recommendationsCards) {
		return recommendationsViewport{}, errors.New("unexpected recording-feed size")
	}
	start, count, columns := 0, 0, 0
	ids := map[string]bool{grid.ID: true}
	var previous rectangle
	for _, card := range tree.Nodes {
		key, ok := card.Key.(string)
		if !ok || !strings.HasPrefix(key, "recommendation-") {
			continue
		}
		if count == 0 {
			number, err := strconv.Atoi(strings.TrimPrefix(key, "recommendation-BV"))
			columns = int(math.Round(grid.Bounds.Width / (card.Bounds.Width + 18)))
			start = number - first
			if err != nil || columns < 2 || columns > 4 || start < 0 || start >= o.FeedCount || start%columns != 0 {
				return recommendationsViewport{}, errors.New("invalid first mounted recommendation row")
			}
			v.scroll = 8 + float64(start/columns)*(card.Bounds.Height+18) - (card.Bounds.Y - grid.Bounds.Y)
		}
		number := first + start + count
		if start+count >= o.FeedCount || key != browseCardKey(number) || card.ID == "" || ids[card.ID] ||
			card.Label != fmt.Sprintf("原创推荐视频 %02d · 测试 UP 主 · 00:30", number) ||
			!card.Bounds.complete || card.Bounds.Width <= 0 || card.Bounds.Height <= 0 ||
			count > 0 && (card.Bounds.Y < previous.Y || card.Bounds.Y == previous.Y && card.Bounds.X <= previous.X) ||
			count == 0 && start > 0 && card.Bounds.Y > grid.Bounds.Y+18 {
			return recommendationsViewport{}, errors.New("recording-feed cards differ from the exact ordered replacement batch")
		}
		ids[card.ID] = true
		if browseVisible(card, grid.Bounds) {
			v.cards = append(v.cards, card.Bounds)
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
	if v.anchor == "" || count%columns != 0 || start+count < o.FeedCount && previous.Y+previous.Height+18 < grid.Bounds.Y+grid.Bounds.Height {
		return recommendationsViewport{}, errors.New("recording-feed batch missing cards or visible content")
	}
	return v, nil
}

// The accessibility tree folds images into their card buttons. Check the blue
// synthetic gradient in the visible part of each cover, away from the clock.
func (v recommendationsViewport) coversPainted(img image.Image, content rectangle) bool {
	sx := float64(img.Bounds().Dx()) / content.Width
	sy := float64(img.Bounds().Dy()) / content.Height
	checked := 0
	for _, card := range v.cards {
		top := max(v.viewport.Y, card.Y)
		bottom := min(v.viewport.Y+v.viewport.Height, card.Y+card.Width*9/16)
		if bottom-top < 16 {
			continue
		}
		y := int((top + bottom) / 2 * sy)
		for _, fraction := range []float64{0.25, 0.75} {
			x := int((card.X + fraction*card.Width) * sx)
			r, g, b, _ := img.At(x, y).RGBA()
			if math.Abs(float64(r>>8)-(40+124*fraction)) > 24 || g>>8 < 60 || g>>8 > 170 || math.Abs(float64(b>>8)-160) > 24 {
				return false
			}
		}
		checked++
	}
	return checked > 0
}

func (c *client) captureRecommendationCovers(ctx context.Context, dir, name string, grid recommendationsViewport, content rectangle) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		data, err := c.browseLayoutPNG(ctx)
		if err != nil {
			return err
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width > 8192 || cfg.Height > 8192 || content.Width < 1 || content.Height < 1 ||
			math.Abs(float64(cfg.Width)/content.Width-float64(cfg.Height)/content.Height) > .05 {
			return errors.New("invalid recommendation capture geometry")
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return errors.New("invalid recommendation capture pixels")
		}
		if grid.coversPainted(img, content) {
			return saveBrowseLayout(dir, name, data)
		}
		if err = wait(ctx, 40*time.Millisecond); err != nil {
			return fmt.Errorf("visible synthetic covers missing from %s: %w", name, err)
		}
	}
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

func recommendationsAppendSettled(tree treeResult, initial clientObserved) bool {
	v, err := renderedRecommendations(tree, 1)
	o, readErr := clientObservation(tree.Nodes)
	last, lastErr := uniqueNode(tree.Nodes, browseCardKey(12))
	next, nextErr := uniqueNode(tree.Nodes, browseCardKey(13))
	return err == nil && readErr == nil && recommendationsSameScope(o, initial, 2, 2*recommendationsCards) &&
		lastErr == nil && nextErr == nil && browseVisible(last, v.viewport) && browseVisible(next, v.viewport) &&
		math.Abs(next.Bounds.Y-last.Bounds.Y-last.Bounds.Height-18) <= 1 &&
		o.CoverActive == 0 && o.CoverRetained >= len(v.cards)
}

func recommendationsRefreshSettled(tree treeResult, initial clientObserved) bool {
	o, err := clientObservation(tree.Nodes)
	v, viewErr := renderedRecommendations(tree, 13)
	control, controlErr := recommendationsRefreshControl(tree)
	grid, gridErr := uniqueNode(tree.Nodes, browseGridKey)
	return err == nil && recommendationsSameScope(o, initial, 3, recommendationsCards) && viewErr == nil && v.anchor == browseCardKey(13) &&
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

func recommendationsBackDrained(o, player clientObserved) bool {
	return recommendationsSameScope(o, player, 4, recommendationsCards) && o.Navigation == player.Navigation && o.PlaybackPart == 0 &&
		o.CoverRequests >= player.CoverRequests && o.CoverRetained >= max(1, player.CoverRetained) &&
		o.Playback.State == playback.Closed && o.Resources == (mpv.Resources{}) && o.PendingOwners == 0 &&
		o.SourceActive == 0 && o.DanmakuActiveRequests == 0 && o.CachedEntries == 0 && o.CachedSegments == 0 &&
		o.VisibleComments == 0 && o.TextLayouts == 0 && !o.Resolving && !o.Resuming && !o.DesiredPlaying &&
		!o.VideoTrack && !o.AudioTrack && !o.PicturePresented
}

func recommendationsReturned(tree treeResult, mark recommendationsViewport, card string, player clientObserved, reflow bool) bool {
	o, err := clientObservation(tree.Nodes)
	v, viewErr := renderedRecommendations(tree, 13)
	if err != nil || viewErr != nil || !recommendationsBackDrained(o, player) || v.focus != card {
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
	return o.Closed && o.PendingOwners == 0 && o.FeedPhase == "closed" && o.FeedActive == 0 && o.FeedCalls == 4 && o.SearchCalls == 0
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
	var phase account.Phase
	var coldCheck string
	switch r.Stage {
	case "recommendations":
		phase, coldCheck = account.SignedOut, "recommendations-cold-guest-batch"
	case signedInRecommendations:
		phase, coldCheck = account.SignedIn, "recommendations-cold-signed-in-batch"
	default:
		return errors.New("invalid recommendations stage")
	}
	initial, err := c.clientUntil(ctx, 10*time.Second, func(o clientObserved) bool {
		return recommendationsFeedReady(o, 1, recommendationsCards, phase) && o.HistoryPhase == history.Ready && !o.HistoryBusy &&
			o.HistoryError == history.None && o.HistoryCount == 0 && o.CoverRequests > 0 && o.CoverRetained > 0 && o.CoverRetained <= 12
	})
	if err != nil {
		return fmt.Errorf("%s first recording-feed batch: %w", phase, err)
	}
	if err = c.act(ctx, "e2e-wide"); err != nil {
		return err
	}
	w, err := c.clientWindowUntil(ctx, c.window, 1120, 760)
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
	if err = c.captureRecommendationCovers(ctx, dir, "recommendations-wide-first.png", top, w.ContentBounds); err != nil {
		return err
	}
	r.passClient(coldCheck, fmt.Sprintf("%s memory-only scene with one feed call, 12 ordered cards, cold covers and zero Search at 1120x760", phase), initial)
	if err = c.wheelBrowse(ctx, top.viewport, 3000); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return recommendationsAppendSettled(tree, initial)
	})
	if err != nil {
		return fmt.Errorf("recording-feed real wheel and visible covers: %w", err)
	}
	appended, _ := clientObservation(tree.Nodes)
	window, _ := renderedRecommendations(tree, 1)
	if err = c.captureRecommendationCovers(ctx, dir, "recommendations-wide-appended.png", window, w.ContentBounds); err != nil {
		return err
	}
	r.passClient("recommendations-scroll-append", "Wheel admits call 2; BV13 follows BV12 in a 24-card feed without resetting the viewport", appended)
	if err = c.recommendationsRefresh(ctx); err != nil {
		return fmt.Errorf("keyboard 换一换: %w", err)
	}
	// The replacement overlaps the appended batch, so some covers are warm.
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		o, err := clientObservation(tree.Nodes)
		return err == nil && o.CoverRequests >= appended.CoverRequests &&
			o.CoverActive == 0 && o.CoverRetained >= len(top.cards) && recommendationsRefreshSettled(tree, initial)
	})
	if err != nil {
		return fmt.Errorf("replacement order, covers, scroll reset and keyboard focus: %w", err)
	}
	replaced, _ := clientObservation(tree.Nodes)
	r.passClient("recommendations-keyboard-replacement", "Enter on focused 换一换 admits call 3; BV13..24 replace BV1..24, scroll resets and focus remains on refresh or list", replaced)
	top, _ = renderedRecommendations(tree, 13)
	if err = c.captureRecommendationCovers(ctx, dir, "recommendations-wide-replaced.png", top, w.ContentBounds); err != nil {
		return err
	}
	if err = c.wheelBrowse(ctx, top.viewport, 3000); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedRecommendations(tree, 13)
		o, readErr := clientObservation(tree.Nodes)
		// The synthetic source repeats BV13..24: no duplicate cards or further requests.
		return err == nil && v.scroll > 1 && v.anchor != top.anchor && readErr == nil && recommendationsSameScope(o, initial, 4, recommendationsCards)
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
	current, err := c.browseReady(ctx, initial, selected, 1, parts)
	if err != nil {
		return fmt.Errorf("replacement card same-window open: %w", err)
	}
	if !recommendationsSameScope(current, initial, 4, recommendationsCards) {
		return errors.New("opening a card changed the account scope or feed")
	}
	if err = c.clientPopup(ctx, "danmaku-menu", "danmaku-visible"); err != nil {
		return err
	}
	if err = c.key(ctx, "Escape"); err != nil {
		return err
	}
	current, err = c.browseMotion(ctx, dir, "recommendations-playing", w, selected, 1)
	if err != nil {
		return fmt.Errorf("replacement exact BV/CID and fitted motion: %w", err)
	}
	if !recommendationsSameScope(current, initial, 4, recommendationsCards) {
		return errors.New("playing a card changed the account scope or feed")
	}
	r.passClient("recommendations-same-window-play", fmt.Sprintf("BV%010d/CID%d autoplayed with two changing fitted-video captures and advancing native time in the original window", selected, selected*100+1), current)
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return recommendationsReturned(tree, mark, mark.anchor, current, false)
	})
	if err != nil {
		return fmt.Errorf("same-batch Back anchor/focus and zero reload: %w", err)
	}
	back, _ := clientObservation(tree.Nodes)
	r.passClient("recommendations-back-no-reload", "Replacement retains order, focus and anchor within 1pt. Cached covers retained, native playback drained and FeedCalls remains 4", back)
	if err = c.key(ctx, "Enter"); err != nil {
		return err
	}
	reopened, err := c.browseReady(ctx, back, selected, 1, parts)
	if err != nil {
		return fmt.Errorf("restored recommendation keyboard open: %w", err)
	}
	if !recommendationsSameScope(reopened, initial, 4, recommendationsCards) {
		return errors.New("reopening a card changed the account scope or feed")
	}
	if err = c.act(ctx, "e2e-narrow"); err != nil {
		return err
	}
	compact, err := c.clientWindowUntil(ctx, w.ID, 800, 600)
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
		return recommendationsReturned(tree, mark, mark.anchor, reopened, true)
	})
	if err != nil {
		return fmt.Errorf("compact Back stable-ID focus and zero reload: %w", err)
	}
	returned, _ := renderedRecommendations(tree, 13)
	if err = c.captureRecommendationCovers(ctx, dir, "recommendations-compact-return.png", returned, compact.ContentBounds); err != nil {
		return err
	}
	back, _ = clientObservation(tree.Nodes)
	r.passClient("recommendations-responsive-return", "Enter reopens the restored BV; 800x600 Back returns to that visible stable ID on the unchanged ordered batch with exactly four feed admissions", back)
	return nil
}

func runRecommendations(ctx context.Context, executable, dir string, r *report) error {
	return scenarioInvocation(ctx, executable, r.Stage, "", r.Stage, "", dir, r, func(ctx context.Context, c *client, p *ownedProcess) error {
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
		r.passClient("recommendations-feed-closed", "strict closed receipt: PendingOwners=0, FeedActive=0, FeedPhase=closed, FeedCalls=4, all native/HTTP/cache owners retired", closed)
		return nil
	})
}
