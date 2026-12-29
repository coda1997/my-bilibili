package main

import (
	"context"
	"strconv"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

const liveBrowseLimit = 500

type liveReadMode uint8

const (
	liveReplace liveReadMode = iota
	liveAppend
	liveReload
)

type liveRead struct {
	section browse.LiveSection
	pageNum int
	page    catalog.LiveListPage
	code    catalog.Code
	cancel  context.CancelFunc
	done    chan struct{}
	mode    liveReadMode
}

type livePosition struct {
	accepted   time.Time
	reload     bool
	page       *catalog.LiveListPage
	nextPage   int
	failed     *liveRead
	capped     bool
	appended   bool
	generation uint64
}

type clientLive struct {
	livePosition
	positions map[browse.LiveSection]livePosition
	hidden    bool
	section   browse.LiveSection
	pending   *liveRead
}

func (l *clientLive) selectSection(section browse.LiveSection) {
	if l.section == section {
		return
	}
	if l.page != nil || l.failed != nil {
		if l.positions == nil {
			l.positions = make(map[browse.LiveSection]livePosition)
		}
		l.positions[l.section] = l.livePosition
	}
	l.livePosition = l.positions[section]
	delete(l.positions, section)
	l.section = section
}

func (l *clientLive) cancel() {
	if r := l.pending; r != nil && r.cancel != nil {
		if r.mode == liveReload {
			l.reload = true
		}
		r.cancel()
		r.cancel = nil
	}
}

func (l *clientLive) clear() {
	l.cancel()
	*l = clientLive{pending: l.pending}
}

func (l *clientLive) joined() bool {
	return l.pending == nil || channelDone(l.pending.done)
}

func (a *clientApplication) liveEligible(g *clientScope, section browse.LiveSection) bool {
	if g == nil || a.core.group != g || g.retiring || a.core.closing || a.backend.verify != nil {
		return false
	}
	if section == browse.LiveRecommendSection {
		return true
	}
	state := a.core.account.Snapshot()
	return state.Phase == account.SignedIn && feedAccountMatches(state, g.scope.State()) && !g.scope.ExpireIfNeeded()
}

func (a *clientApplication) syncLive(g *clientScope) {
	if a.backend.verify != nil || g == nil {
		return
	}
	l := &g.live
	visible := a.shell.LiveVisible()
	section := a.shell.LiveSection()
	if !visible || l.section != section {
		l.cancel()
	}
	if r := l.pending; r != nil && l.joined() {
		l.pending = nil
		if r.cancel != nil {
			r.cancel()
			if r.section == l.section {
				if r.code != catalog.None {
					l.failed = r
				} else {
					l.accept(r)
				}
			}
		}
	}
	if !visible {
		l.hidden = true
		return
	}
	if !a.liveEligible(g, section) {
		if section == browse.LiveFollowingSection {
			delete(l.positions, browse.LiveFollowingSection)
			if l.section == browse.LiveFollowingSection {
				l.livePosition = livePosition{}
			}
		}
		a.shell.SetLive(browse.LiveState{Section: section})
		return
	}
	returning := section != l.section || l.hidden
	if section != l.section {
		l.selectSection(section)
	}
	if returning && l.page != nil && !l.appended && l.failed == nil && time.Since(l.accepted) >= 2*time.Minute {
		l.reload = true
	}
	l.hidden = false
	if l.reload && l.pending == nil {
		l.reload, l.accepted = false, time.Time{}
		l.load(g, section, 1, liveReload)
	}
	if l.pending == nil && l.page == nil && l.failed == nil {
		l.load(g, section, 1, liveReplace)
	}
	state := browse.LiveState{Section: section, Page: l.page, Generation: l.generation, Capped: l.capped, Covers: scopeCoverView{g}}
	if l.pending != nil {
		state.LoadingMore = l.pending.cancel != nil && l.pending.mode == liveAppend
		state.Loading = !state.LoadingMore
	} else if l.failed != nil {
		if l.failed.mode == liveAppend {
			state.MoreError = l.failed.code
		} else {
			state.Error = l.failed.code
		}
	}
	a.shell.SetLive(state)
}

func (l *clientLive) load(g *clientScope, section browse.LiveSection, pageNum int, mode liveReadMode) {
	ctx, cancel := context.WithCancel(g.scope.Context())
	r := &liveRead{section: section, pageNum: pageNum, mode: mode, done: make(chan struct{}), cancel: cancel}
	l.pending = r
	go func() {
		defer close(r.done)
		var (
			page catalog.LiveListPage
			err  error
		)
		if section == browse.LiveFollowingSection {
			page, err = g.catalog.LiveFollowing(ctx, pageNum)
		} else {
			page, err = g.catalog.LiveRecommendations(ctx, pageNum)
		}
		if err != nil {
			r.code = catalog.FailureCode(err)
			return
		}
		r.page = page
	}()
}

func (l *clientLive) accept(r *liveRead) {
	page := r.page
	var previous []catalog.LiveRoom
	l.appended = r.mode == liveAppend && l.page != nil
	if l.appended {
		previous = l.page.Rooms
	} else if r.mode != liveReload || l.page == nil {
		l.generation++
	}
	l.capped = false
	capacity := min(liveBrowseLimit, len(previous)+len(page.Rooms))
	seen := make(map[int64]bool, capacity)
	rooms := make([]catalog.LiveRoom, 0, capacity)
	for _, batch := range [][]catalog.LiveRoom{previous, page.Rooms} {
		for _, room := range batch {
			if seen[room.RoomID] {
				continue
			}
			if len(rooms) == liveBrowseLimit {
				l.capped = true
				break
			}
			seen[room.RoomID] = true
			rooms = append(rooms, room)
		}
	}
	page.Rooms = rooms
	if len(rooms) == liveBrowseLimit && page.HasMore {
		l.capped = true
		page.HasMore = false
	}
	if page.HasMore {
		l.nextPage = r.pageNum + 1
	} else {
		l.nextPage = 0
	}
	l.page, l.failed, l.accepted = &page, nil, time.Now()
}

func (a *clientApplication) liveAction(state browse.LiveState, action browse.LiveAction) error {
	g := a.core.group
	if g == nil || a.core.group != g || g.retiring || a.core.closing || !a.shell.LiveVisible() {
		return catalog.Canceled
	}
	l := &g.live
	if action.SwitchSection {
		l.cancel()
		l.selectSection(action.Section)
		a.wake()
		a.syncLive(g)
		return nil
	}
	if !a.liveEligible(g, state.Section) {
		a.syncLive(g)
		return catalog.Canceled
	}
	if a.shell.LiveSection() != state.Section || l.section != state.Section || l.page != state.Page {
		return catalog.Canceled
	}
	if l.pending != nil && (action.RoomID == 0 || l.pending.mode != liveAppend || l.pending.cancel == nil) {
		return catalog.Canceled
	}
	switch {
	case action.RoomID > 0 && l.page != nil:
		roomKey := strconv.FormatInt(action.RoomID, 10)
		videoID := catalog.VideoID("live:" + roomKey)
		if p := a.picture; p != nil && p.window != nil && !p.closed && p.video.session.State().Video.ID == videoID {
			a.finishPicture(p, true)
			return nil
		}
		return a.core.OpenEntry(catalog.Entry{Kind: catalog.LiveEntry, ID: roomKey})
	case action.LoadMore && l.failed == nil && l.page != nil && l.page.HasMore && l.nextPage > 1:
		l.load(g, state.Section, l.nextPage, liveAppend)
	case action.Retry && l.failed != nil:
		l.load(g, state.Section, l.failed.pageNum, l.failed.mode)
	case action.Refresh:
		l.load(g, state.Section, 1, liveReplace)
	default:
		return catalog.Invalid
	}
	a.wake()
	a.syncLive(g)
	return nil
}
