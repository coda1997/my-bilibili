package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

const browseGridKey = "client-recommendation-grid"

func browseCardKey(number int) string { return fmt.Sprintf("recommendation-BV%010d", number) }

type browseViewport struct {
	anchor   string
	offset   float64
	viewport rectangle
	focus    string
}

func renderedBrowseViewport(tree treeResult) (browseViewport, error) {
	grid, err := uniqueNode(tree.Nodes, browseGridKey)
	if err != nil || !grid.Bounds.complete || grid.Bounds.Width < 200 || grid.Bounds.Height < 200 {
		return browseViewport{}, errors.New("rendered recommendation viewport unavailable")
	}
	result := browseViewport{viewport: grid.Bounds}
	first := rectangle{Y: math.Inf(1)}
	for number := 1; number <= 18; number++ {
		key := browseCardKey(number)
		card, err := uniqueNode(tree.Nodes, key)
		if err != nil || !card.Bounds.complete || card.ID == "" || !browseVisible(card, grid.Bounds) {
			continue
		}
		bounds := card.Bounds
		if bounds.Y < first.Y || bounds.Y == first.Y && bounds.X < first.X {
			first = bounds
			result.anchor, result.offset = key, bounds.Y-grid.Bounds.Y
		}
		if tree.Focus != "" && tree.Focus == card.ID {
			result.focus = key
		}
	}
	if result.anchor == "" {
		return browseViewport{}, errors.New("no card intersects the rendered viewport")
	}
	return result, nil
}

func browseVisible(card node, viewport rectangle) bool {
	bounds := card.Bounds
	return !slices.Contains(card.States, "offscreen") && bounds.Width > 0 && bounds.Height > 0 &&
		bounds.X < viewport.X+viewport.Width && bounds.X+bounds.Width > viewport.X &&
		bounds.Y < viewport.Y+viewport.Height && bounds.Y+bounds.Height > viewport.Y
}

func restoredBrowse(before, after browseViewport, card string) bool {
	return after.focus == card && after.anchor == before.anchor && math.Abs(before.offset-after.offset) <= 1
}

func (c *client) clientWindowUntil(ctx context.Context, id int, width, height float64) (window, error) {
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

func (c *client) browseTreeUntil(ctx context.Context, matched func(treeResult) bool) (treeResult, error) {
	return c.clientTreeUntil(ctx, 5*time.Second, matched)
}

func (c *client) clientTreeUntil(ctx context.Context, timeout time.Duration, matched func(treeResult) bool) (treeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		tree, err := c.renderedTree(ctx)
		if err != nil {
			return treeResult{}, err
		}
		if tree.Window == c.window && matched(tree) {
			return tree, nil
		}
		if err = wait(ctx, 25*time.Millisecond); err != nil {
			return treeResult{}, err
		}
	}
}

func (c *client) wheelBrowse(ctx context.Context, viewport rectangle, distance float64) error {
	x, y := viewport.X+viewport.Width/2, viewport.Y+viewport.Height/2
	return c.input(ctx, map[string]any{"type": "pointerMove", "x": x, "y": y},
		map[string]any{"type": "wheel", "x": x, "y": y, "dy": distance, "precise": true})
}

func (c *client) browseClick(ctx context.Context, tree treeResult, key string, viewport rectangle) error {
	card, err := uniqueNode(tree.Nodes, key)
	if err != nil || !browseVisible(card, viewport) {
		return errors.New("requested card is outside the actual viewport")
	}
	top := max(viewport.Y, card.Bounds.Y)
	bottom := min(viewport.Y+viewport.Height, card.Bounds.Y+card.Bounds.Height)
	return c.input(ctx, map[string]any{"type": "click", "x": card.Bounds.X + card.Bounds.Width/2, "y": (top + bottom) / 2})
}

func (c *client) browseLayoutPNG(ctx context.Context) ([]byte, error) {
	var capture struct{ PNG []byte }
	if err := c.call(ctx, "capture", map[string]any{"window": c.window}, &capture); err != nil {
		return nil, err
	}
	if len(capture.PNG) == 0 || len(capture.PNG) > 4<<20 {
		return nil, errors.New("invalid browse layout capture")
	}
	return capture.PNG, nil
}

func saveBrowseLayout(dir, name string, data []byte) error {
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		return errors.New("browse layout capture could not be saved")
	}
	return nil
}

func (c *client) browseLayoutCapture(ctx context.Context, dir, name string) error {
	data, err := c.browseLayoutPNG(ctx)
	if err != nil {
		return err
	}
	return saveBrowseLayout(dir, name, data)
}

func browseIdentity(card, part int, o clientObserved) string {
	return fmt.Sprintf("BV%010d/%d/%d/%d", card, 100*card+part, o.Navigation, o.Playback.Generation)
}

func matchesBrowseMedia(tree treeResult, card, part int, o clientObserved) bool {
	media, err := uniqueNode(tree.Nodes, "e2e-browse-media")
	return err == nil && media.Label == browseIdentity(card, part, o)
}

func browseDrained(o clientObserved, navigation uint64) bool {
	return o.Navigation == navigation && !o.Closing && !o.Closed && o.Authenticated && o.PlaybackPart == 0 &&
		o.Playback.State == playback.Closed && o.Resources == (mpv.Resources{}) &&
		o.SourceActive == 0 && o.DanmakuActiveRequests == 0 && o.CachedEntries == 0 &&
		o.VisibleComments == 0 && o.TextLayouts == 0 && !o.Resolving && !o.Resuming && !o.DesiredPlaying &&
		!o.VideoTrack && !o.AudioTrack && !o.PicturePresented
}

func browseResumedNearBack(before, resumed clientObserved) bool {
	return clientPlaying(before) && clientPlaying(resumed) && resumed.Navigation > before.Navigation &&
		resumed.PlaybackPart == before.PlaybackPart &&
		absDuration(resumed.Playback.Position-before.Playback.Position) <= 750*time.Millisecond
}

func (c *client) browseReady(ctx context.Context, prior clientObserved, card, part, parts int) (clientObserved, error) {
	current, err := c.clientUntil(ctx, 10*time.Second, func(o clientObserved) bool {
		return clientPlaying(o) && o.Navigation > prior.Navigation && o.PlaybackPart == part && o.Parts == parts
	})
	if err != nil {
		return current, err
	}
	_, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		return matchesBrowseMedia(tree, card, part, current)
	})
	return current, err
}

func (c *client) browseFullscreen(ctx context.Context, w window, card, part int, current clientObserved) error {
	if c.report == nil || c.report.Stage != "fullscreen" {
		return errForeground
	}
	if err := c.key(ctx, "F"); err != nil {
		return err
	}
	full, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		video, e := uniqueNode(tree.Nodes, "preview-video")
		_, toolbar := uniqueNode(tree.Nodes, "client-toolbar")
		mode, modeErr := uniqueNode(tree.Nodes, "e2e-browse-fullscreen")
		return e == nil && toolbar != nil && modeErr == nil && mode.Label == "1/0" &&
			fullscreenRectangle(video.Bounds) && matchesBrowseMedia(tree, card, part, current)
	})
	if err != nil {
		return fmt.Errorf("browse fullscreen entry: %w", err)
	}
	video, _ := uniqueNode(full.Nodes, "preview-video")
	if err := c.input(ctx, map[string]any{"type": "pointerMove", "x": video.Bounds.Width / 2, "y": video.Bounds.Height / 2}); err != nil {
		return err
	}
	if err := c.clientAction(ctx, "fullscreen-toggle"); err != nil {
		return err
	}
	var toolbarRestored, nativeExited, mediaRestored bool
	if _, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		_, e := uniqueNode(tree.Nodes, "client-toolbar")
		mode, modeErr := uniqueNode(tree.Nodes, "e2e-browse-fullscreen")
		toolbarRestored, nativeExited = e == nil, modeErr == nil && mode.Label == "1/1"
		mediaRestored = matchesBrowseMedia(tree, card, part, current)
		return toolbarRestored && nativeExited && mediaRestored
	}); err != nil {
		return fmt.Errorf("browse fullscreen exit (toolbar=%t native=%t media=%t): %w", toolbarRestored, nativeExited, mediaRestored, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		restored, err := c.identify(ctx)
		if err != nil || restored.ID != w.ID {
			return errors.New("fullscreen changed the owned client window")
		}
		if sameRectangle(restored.ContentBounds, w.ContentBounds) {
			return nil
		}
		if err := wait(ctx, 25*time.Millisecond); err != nil {
			return err
		}
	}
}

func (c *client) clientBrowseScene(ctx context.Context, dir string, r *report) error {
	initial, err := c.clientStart(ctx, true)
	if err != nil {
		return fmt.Errorf("browse start: %w", err)
	}
	w, err := c.identify(ctx)
	if err != nil {
		return err
	}
	tree, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedBrowseViewport(tree)
		o, readErr := clientObservation(tree.Nodes)
		return err == nil && v.anchor == browseCardKey(1) && readErr == nil && o.CoverRetained > 0
	})
	if err != nil {
		return fmt.Errorf("cold recommendation grid: %w", err)
	}
	start, err := clientObservation(tree.Nodes)
	if err != nil || start.SearchCalls != 0 || start.CoverRetained > 12 || start.HistoryCount != 0 {
		return errors.New("browse landing required Search, exceeded cover cap or had nonempty memory history")
	}
	top, _ := renderedBrowseViewport(tree)
	if err = c.browseLayoutCapture(ctx, dir, "browse-wide-grid.png"); err != nil {
		return err
	}
	if err = c.wheelBrowse(ctx, top.viewport, 470); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedBrowseViewport(tree)
		return err == nil && v.anchor != top.anchor
	})
	if err != nil {
		return fmt.Errorf("browse wheel: %w", err)
	}
	mark, _ := renderedBrowseViewport(tree)
	selected, err := strconv.Atoi(mark.anchor[len(mark.anchor)-2:])
	if err != nil || selected < 2 || selected >= 18 {
		return errors.New("wheel did not reach a multi-part card below the top")
	}
	if err = c.browseClick(ctx, tree, mark.anchor, mark.viewport); err != nil {
		return err
	}
	current, err := c.browseReady(ctx, initial, selected, 1, 2)
	if err != nil {
		return fmt.Errorf("wheel card open: %w", err)
	}
	if err = c.clientPopup(ctx, "danmaku-menu", "danmaku-visible"); err != nil {
		return fmt.Errorf("hide browse comments: %w", err)
	}
	if err = c.key(ctx, "Escape"); err != nil {
		return err
	}
	current, err = c.browseMotion(ctx, dir, "browse-part1", w, selected, 1)
	if err != nil {
		return fmt.Errorf("browse first part motion: %w", err)
	}
	r.passClient("browse-wheel-card-part1", "cold covers, wheel below the top, exact BV/CID and two changing fitted-video frames in one generation", current)
	if _, err = c.selectClientPartTwo(ctx, current, strconv.Itoa(100*selected+2)); err != nil {
		return fmt.Errorf("browse select second part: %w", err)
	}
	current, err = c.browseMotion(ctx, dir, "browse-part2", w, selected, 2)
	if err != nil {
		return fmt.Errorf("browse second part motion: %w", err)
	}
	if r.Stage == "fullscreen" {
		if err = c.browseFullscreen(ctx, w, selected, 2, current); err != nil {
			return err
		}
		r.passClient("browse-part2-fullscreen", "exact second part marker and native media motion, fullscreen and restored same window/navigation/engine", current)
		return nil
	}
	r.passClient("browse-part2-motion", "exact second part marker and native media motion", current)
	r.deferFullscreen("browse-part2-fullscreen")
	if err = c.clientAction(ctx, "client-history"); err != nil {
		return fmt.Errorf("browse temporary History: %w", err)
	}
	suspended, err := c.clientUntil(ctx, 3*time.Second, func(o clientObserved) bool {
		return o.Navigation == current.Navigation && o.Playback.Generation == current.Playback.Generation &&
			o.PlaybackPart == 2 && o.Playback.State == playback.Paused && !o.DesiredPlaying && o.Resources == current.Resources
	})
	if err != nil {
		return fmt.Errorf("browse pause before History: %w", err)
	}
	if err = c.clientAction(ctx, "client-return-player"); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		_, err := uniqueNode(tree.Nodes, "target-video")
		return err == nil && matchesBrowseMedia(tree, selected, 2, suspended)
	}); err != nil {
		return fmt.Errorf("browse contextual return: %w", err)
	}
	active, err := c.clientPlay(ctx)
	if err != nil {
		return fmt.Errorf("browse resume before Back: %w", err)
	}
	if active.Navigation != suspended.Navigation || active.Playback.Generation != suspended.Playback.Generation || active.PlaybackPart != 2 {
		return errors.New("browse playback after temporary History changed part or engine")
	}
	beforeBack, err := c.clientUntil(ctx, 3*time.Second, func(o clientObserved) bool {
		return clientProgressed(active, o) && o.PlaybackPart == 2 && o.Playback.Position >= suspended.Playback.Position+2*time.Second
	})
	if err != nil {
		return fmt.Errorf("browse active checkpoint distinct from the earlier pauses: %w", err)
	}
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedBrowseViewport(tree)
		return err == nil && restoredBrowse(mark, v, mark.anchor)
	}); err != nil {
		return fmt.Errorf("browse exact viewport and card focus: %w", err)
	}
	drained, err := c.clientUntil(ctx, 5*time.Second, func(o clientObserved) bool { return browseDrained(o, current.Navigation) && o.HistoryCount >= 1 })
	if err != nil {
		return fmt.Errorf("browse Back drain: %w", err)
	}
	r.passClient("browse-temporary-history-and-terminal-back", fmt.Sprintf("confirmed temporary History at %s; Back from active playback near %s restores card focus and anchor within 1pt, retains history and drains playback owners", suspended.Playback.Position, beforeBack.Playback.Position), drained)
	if err = c.key(ctx, "Enter"); err != nil {
		return err
	}
	reopened, err := c.browseReady(ctx, drained, selected, 2, 2)
	if err != nil {
		return fmt.Errorf("browse keyboard reopened focused card: %w", err)
	}
	if !browseResumedNearBack(beforeBack, reopened) {
		return fmt.Errorf("card reopened at %s, expected near %s", reopened.Playback.Position, beforeBack.Playback.Position)
	}
	if err = c.act(ctx, "e2e-narrow"); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		bar, err := uniqueNode(tree.Nodes, "client-toolbar")
		return err == nil && math.Abs(bar.Bounds.Width-800) <= 1 && matchesBrowseMedia(tree, selected, 2, reopened)
	}); err != nil {
		return fmt.Errorf("browse compact player: %w", err)
	}
	beforeBack, err = c.clientUntil(ctx, 3*time.Second, func(o clientObserved) bool { return clientProgressed(reopened, o) && o.PlaybackPart == 2 })
	if err != nil {
		return fmt.Errorf("reopened part did not advance: %w", err)
	}
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		v, err := renderedBrowseViewport(tree)
		return err == nil && v.focus == mark.anchor && v.viewport.Width < mark.viewport.Width
	})
	if err != nil {
		return fmt.Errorf("browse reflow focus by BV: %w", err)
	}
	compact, _ := renderedBrowseViewport(tree)
	if err = c.browseLayoutCapture(ctx, dir, "browse-compact-restored-focus.png"); err != nil {
		return err
	}
	if err = c.wheelBrowse(ctx, compact.viewport, 2300); err != nil {
		return err
	}
	tree, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		card, err := uniqueNode(tree.Nodes, browseCardKey(18))
		return err == nil && browseVisible(card, compact.viewport)
	})
	if err != nil {
		return fmt.Errorf("browse final card: %w", err)
	}
	if err = c.browseClick(ctx, tree, browseCardKey(18), compact.viewport); err != nil {
		return err
	}
	single, err := c.browseReady(ctx, reopened, 18, 1, 1)
	if err != nil {
		return fmt.Errorf("browse single-part open: %w", err)
	}
	tree, err = c.renderedTree(ctx)
	if err != nil {
		return err
	}
	for _, control := range []string{"parts-menu", "next-part", "parts-panel", "list-part-1802"} {
		if _, err := uniqueNode(tree.Nodes, control); err == nil {
			return errors.New("single part exposed a multiple-part control")
		}
	}
	r.passClient("browse-reflow-single-part", "Enter resumes the second part near the saved position; resize to 800pt restores focus by identity, and card 18 has no second part controls", single)
	if err = c.clientAction(ctx, "client-back"); err != nil {
		return err
	}
	if err = c.clientAction(ctx, "client-history"); err != nil {
		return err
	}
	continueKey := fmt.Sprintf("history-continue-BV%010d-%d", selected, 100*selected+2)
	if err = c.clientAction(ctx, continueKey); err != nil {
		return fmt.Errorf("browse Continue recorded second part: %w", err)
	}
	resumed, err := c.clientUntil(ctx, 10*time.Second, func(o clientObserved) bool {
		return clientPlaying(o) && o.Navigation > single.Navigation
	})
	if err != nil {
		return fmt.Errorf("browse Continue native position: %w", err)
	}
	if !browseResumedNearBack(beforeBack, resumed) {
		return fmt.Errorf("browse Continue missed Back checkpoint: resumed at %s, expected near %s", resumed.Playback.Position, beforeBack.Playback.Position)
	}
	progressed, err := c.clientProgress(ctx, resumed)
	if err != nil {
		return fmt.Errorf("browse Continue native progress: %w", err)
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool { return matchesBrowseMedia(tree, selected, 2, progressed) }); err != nil {
		return fmt.Errorf("browse Continue accepted part: %w", err)
	}
	r.passClient("browse-back-continue-same-part", fmt.Sprintf("local Continue opens the same BV/CID near Back checkpoint %s, starting at %s and advancing in one engine", beforeBack.Playback.Position, resumed.Playback.Position), progressed)
	if err = c.clientText(ctx, "client-search-text", "www.bilibili.com/video/BV0000000001"); err != nil {
		return err
	}
	if err = c.clientAction(ctx, "client-search-submit"); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		o, readErr := clientObservation(tree.Nodes)
		notice := slices.ContainsFunc(tree.Nodes, func(n node) bool { return n.Label == "输入内容不符合要求，请检查后重试。" })
		return notice && readErr == nil && o.Navigation == resumed.Navigation && o.SourceCalls == resumed.SourceCalls &&
			o.SearchCalls == resumed.SearchCalls && matchesBrowseMedia(tree, selected, 2, resumed)
	}); err != nil {
		return errors.New("invalid toolbar open changed the accepted visit")
	}
	if err = c.clientText(ctx, "client-search-text", "测试视频"); err != nil {
		return err
	}
	if err = c.key(ctx, "CmdOrCtrl+F"); err != nil {
		return err
	}
	if _, err = c.browseTreeUntil(ctx, func(tree treeResult) bool {
		field, err := uniqueNode(tree.Nodes, "client-search-text")
		return err == nil && field.ID != "" && field.ID == tree.Focus
	}); err != nil {
		return fmt.Errorf("browse keyboard field focus: %w", err)
	}
	if err = c.input(ctx, map[string]any{"type": "pointerMove", "x": 12, "y": 2}); err != nil {
		return err
	}
	if err = c.key(ctx, "Enter"); err != nil {
		return err
	}
	var last clientObserved
	search, err := c.clientUntil(ctx, 5*time.Second, func(o clientObserved) bool {
		last = o
		return o.SearchPhase == catalog.SearchReady && o.SearchCalls == resumed.SearchCalls+1 && o.Results > 0 && browseDrained(o, resumed.Navigation)
	})
	if err != nil {
		return fmt.Errorf("browse keyword Search (navigation=%d phase=%s calls=%d playback=%s resources=%v): %w",
			last.Navigation, last.SearchPhase, last.SearchCalls, last.Playback.State, last.Resources, err)
	}
	r.passClient("browse-toolbar-unified-search", "invalid link preserves playback and request counts. Enter searches a keyword and retires the visit", search)
	return nil
}
