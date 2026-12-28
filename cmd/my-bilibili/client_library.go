package main

import (
	"context"
	"slices"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

const libraryLimit = 500

// Keep one accumulated snapshot per section and one library worker per scope.
type clientLibrary struct {
	libraryPosition
	positions    map[catalog.LibrarySection]libraryPosition
	hidden       bool
	historyDirty bool
	section      catalog.LibrarySection
	pending      *libraryRead
}

type libraryPosition struct {
	accepted   time.Time
	reload     bool
	page       *catalog.LibraryPage
	failed     *libraryRead
	capped     bool
	appended   bool
	generation uint64
}

func (l *clientLibrary) selectSection(section catalog.LibrarySection) {
	if l.page != nil {
		if l.positions == nil {
			l.positions = make(map[catalog.LibrarySection]libraryPosition)
		}
		l.positions[l.section] = l.libraryPosition
	}
	l.libraryPosition = l.positions[section]
	delete(l.positions, section)
	l.section = section
}

type libraryMode uint8

const (
	libraryReplace libraryMode = iota
	libraryAppend
	libraryReload
	libraryWrite
)

type libraryRead struct {
	request catalog.LibraryRequest
	page    catalog.LibraryPage
	code    catalog.Code
	cancel  context.CancelFunc
	done    chan struct{}
	mode    libraryMode
	change  catalog.LibraryOperation
}

func (l *clientLibrary) writing() bool {
	return l.pending != nil && l.pending.mode == libraryWrite
}

func (l *clientLibrary) cancelRead() {
	if !l.writing() {
		if l.pending != nil && l.pending.mode == libraryReload {
			l.reload = true
		}
		l.cancel()
	}
}

func (l *clientLibrary) cancel() {
	if r := l.pending; r != nil && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (l *clientLibrary) clear() {
	l.cancel()
	*l = clientLibrary{pending: l.pending}
}

func (l *clientLibrary) joined() bool {
	return l.pending == nil || channelDone(l.pending.done)
}

func (a *clientApplication) libraryEligible(g *clientScope) bool {
	if g == nil || a.core.group != g || g.retiring || a.core.closing || a.backend.verify != nil {
		return false
	}
	state := a.core.account.Snapshot()
	return state.Phase == account.SignedIn && feedAccountMatches(state, g.scope.State()) &&
		(a.shell.LibrarySection() == 0 || !g.scope.ExpireIfNeeded())
}

func (a *clientApplication) syncLibrary(g *clientScope) {
	if a.backend.verify != nil || g == nil {
		return
	}
	l := &g.library
	section := a.shell.LibrarySection()
	if !a.libraryEligible(g) {
		if section != 0 && (l.section != 0 || l.pending != nil) {
			a.core.clearCoverDemand()
		}
		l.clear()
		if l.joined() {
			l.pending = nil
		}
		a.shell.SetLibrary(browse.State{})
		return
	}
	// A pending report may change both the resume target and the page order.
	// Wait for the worker without blocking navigation or using local progress.
	readingHistory := section == catalog.CloudHistory && l.section == section && l.page != nil && !l.hidden &&
		a.picture != nil && a.picture.window != nil && !a.picture.closed
	if section == catalog.CloudHistory && g.cloud != nil && g.cloud.writing.Load() {
		if readingHistory {
			a.shell.SetLibrary(browse.State{Section: section, Page: l.page, Generation: l.generation, Capped: l.capped, Loading: true, Covers: scopeCoverView{g}})
			return
		}
		l.cancelRead()
		a.shell.SetLibrary(browse.State{Section: section, Loading: true})
		return
	}
	if g.cloud != nil && g.cloud.changed.Swap(false) {
		// A report can move an archive across pages, invalidating old cursors.
		delete(l.positions, catalog.CloudHistory)
		if l.section == catalog.CloudHistory {
			l.cancelRead()
			l.historyDirty = true
			if readingHistory {
				// Keep the visible rows and scroll generation across heartbeats,
				// but never append using a cursor from the old ordering.
				if l.page.Next.Section != 0 {
					snapshot := *l.page
					snapshot.Next = catalog.LibraryRequest{}
					l.page = &snapshot
				}
				l.failed = nil
			}
		}
	}
	if l.historyDirty && !readingHistory {
		l.cancelRead()
		l.libraryPosition, l.historyDirty = libraryPosition{}, false
	}
	if section == 0 || l.section != section {
		l.cancelRead()
	}
	if r := l.pending; r != nil && l.joined() {
		l.pending = nil
		if r.cancel != nil {
			r.cancel()
			if r.mode == libraryWrite {
				// A lost receipt may still have changed the list. Retry reads only.
				a.shell.LibraryChangeFinished(r.request.Section, r.change, r.code)
				l.invalidateSaved(r.request.Section, 0)
			} else if r.code != catalog.None {
				l.failed = r
			} else {
				l.accept(r)
				a.shell.MarkLibraryPage(section, r.page)
			}
		}
	}
	if section == 0 {
		l.hidden = true
		return
	}
	returning := section != l.section || l.hidden
	if section != l.section {
		l.selectSection(section)
	}
	// A first-page expiry read cannot revalidate an accumulated cursor chain.
	// Keep it until an explicit refresh or a known collection mutation.
	if returning && l.page != nil && !l.appended && l.failed == nil && time.Since(l.accepted) >= 2*time.Minute {
		l.reload = true
	}
	l.hidden = false
	if l.reload && l.pending == nil {
		l.reload, l.accepted = false, time.Time{}
		l.load(g, l.firstRequest(), libraryReload)
	}
	if l.pending == nil && l.page == nil && l.failed == nil {
		l.load(g, l.firstRequest(), libraryReplace)
	}
	state := browse.State{Section: section, Page: l.page, Generation: l.generation, Capped: l.capped, Covers: scopeCoverView{g}}
	if l.pending != nil {
		state.LoadingMore = l.pending.cancel != nil && l.pending.mode == libraryAppend
		state.Loading = !state.LoadingMore
	} else if l.failed != nil {
		if l.failed.mode == libraryAppend {
			state.MoreError = l.failed.code
		} else {
			state.Error = l.failed.code
		}
	}
	a.shell.SetLibrary(state)
}

func (l *clientLibrary) firstRequest() catalog.LibraryRequest {
	req := catalog.LibraryRequest{Section: l.section}
	if l.page != nil {
		req.LibraryFilter = l.page.LibraryFilter
	}
	if l.section == catalog.Favorites && l.page != nil && l.page.Folder != 0 {
		req.Folder, req.ReloadFolders = l.page.Folder, true
	}
	return req
}

func (l *clientLibrary) load(g *clientScope, req catalog.LibraryRequest, mode libraryMode) {
	ctx, cancel := context.WithCancel(g.scope.Context())
	r := &libraryRead{request: req, mode: mode, done: make(chan struct{}), cancel: cancel}
	l.pending = r
	go func() {
		defer close(r.done)
		page, err := g.catalog.Library(ctx, req)
		if err != nil {
			r.code = catalog.FailureCode(err)
			return
		}
		if req.Section == catalog.CloudHistory && mode != libraryAppend {
			page.HistoryPaused, err = g.catalog.HistoryPaused(ctx)
			if err != nil {
				page.HistoryStatusError = catalog.FailureCode(err)
			}
		}
		r.page = page
	}()
}

func (l *clientLibrary) accept(r *libraryRead) {
	page := r.page
	if r.request.Section == catalog.Favorites && page.Folders == nil && l.page != nil && page.Folder != 0 {
		page.Folders = l.page.Folders
	}
	var previous []catalog.LibraryVideo
	l.appended = r.mode == libraryAppend && l.page != nil && l.page.Folder == page.Folder
	if l.appended {
		previous = l.page.Videos
		page.HistoryPaused, page.HistoryStatusError = l.page.HistoryPaused, l.page.HistoryStatusError
	} else if r.mode != libraryReload || l.page == nil || l.page.Folder != page.Folder {
		l.generation++
	}
	l.capped = false
	// Watch Later is already a complete, bounded server snapshot.
	if r.request.Section != catalog.WatchLater {
		capacity := min(libraryLimit, len(previous)+len(page.Videos))
		seen := make(map[catalog.VideoID]bool, capacity)
		videos := make([]catalog.LibraryVideo, 0, capacity)
		for _, batch := range [][]catalog.LibraryVideo{previous, page.Videos} {
			for _, item := range batch {
				if seen[item.ID] {
					continue
				}
				if len(videos) == libraryLimit {
					l.capped = true
					break
				}
				seen[item.ID] = true
				videos = append(videos, item)
			}
		}
		page.Videos = videos
		if len(videos) == libraryLimit && page.Next.Section != 0 {
			l.capped = true
			page.Next = catalog.LibraryRequest{}
		}
	}
	l.page, l.failed, l.accepted = &page, nil, time.Now()
	l.historyDirty = false
}

func (a *clientApplication) libraryAction(state browse.State, action browse.Action) error {
	g := a.core.group
	if !a.libraryEligible(g) {
		a.syncLibrary(g)
		return catalog.Canceled
	}
	if a.shell.LibrarySection() != state.Section || state.Section == 0 {
		return catalog.Canceled
	}
	if state.Section == catalog.CloudHistory && g.cloud != nil && (g.cloud.writing.Load() || g.cloud.changed.Load()) {
		a.syncLibrary(g)
		return catalog.Canceled
	}
	l := &g.library
	if l.section != state.Section || l.page != state.Page ||
		l.pending != nil && (action.Video == "" || action.Change.Kind != 0 || action.Filter != nil || l.pending.mode != libraryAppend || l.pending.cancel == nil) {
		return catalog.Canceled
	}
	page := l.page
	switch {
	case action.Change.Kind != 0:
		change := action.Change
		if change.Section() != l.section || !page.Allows(change) || l.failed != nil && l.failed.mode != libraryAppend {
			return catalog.Invalid
		}
		if g.saving != nil || g.engaging != nil && g.engaging.change.Action == catalog.Triple {
			return catalog.Unavailable
		}
		change.Archives = slices.Clone(change.Archives)
		g.saved, g.savedTarget = nil, nil
		ctx, cancel := context.WithCancel(g.scope.Context())
		r := &libraryRead{request: l.firstRequest(), mode: libraryWrite, change: change.Kind, done: make(chan struct{}), cancel: cancel}
		l.pending = r
		go func() {
			defer close(r.done)
			if err := g.catalog.ChangeLibrary(ctx, change); err != nil {
				r.code = catalog.FailureCode(err)
			}
		}()
	case action.Filter != nil && page != nil:
		if !action.Filter.Valid(l.section) {
			return catalog.Invalid
		}
		req := l.firstRequest()
		req.LibraryFilter = *action.Filter
		l.load(g, req, libraryReplace)
	case action.Video != "" && page != nil:
		for _, v := range page.Videos {
			if v.ID == action.Video {
				if p := a.picture; state.Section == catalog.CloudHistory && p != nil && p.window != nil &&
					!p.closed && p.video.session.State().Video.ID == v.ID {
					a.finishPicture(p, true)
					return nil
				}
				entry := catalog.Entry{Kind: catalog.BVEntry, ID: string(v.ID)}
				if state.Section == catalog.Favorites || state.Section == catalog.Following {
					return a.core.OpenEntry(entry)
				}
				return a.core.Open(entry, app.Options{InitialPart: v.Part, StartAt: v.Position, Autoplay: true})
			}
		}
		return catalog.Invalid
	case action.Folder != 0 && page != nil && l.section == catalog.Favorites:
		for _, folder := range page.Folders {
			if folder.ID == action.Folder {
				l.load(g, catalog.LibraryRequest{Section: catalog.Favorites, Folder: folder.ID, ReloadFolders: true}, libraryReplace)
				a.wake()
				a.syncLibrary(g)
				return nil
			}
		}
		return catalog.Invalid
	case action.LoadMore && l.failed == nil && page != nil && page.Next.Section == l.section:
		l.load(g, page.Next, libraryAppend)
	case action.Retry && l.failed != nil:
		l.load(g, l.failed.request, l.failed.mode)
	case action.Refresh:
		l.load(g, l.firstRequest(), libraryReplace)
	default:
		return catalog.Invalid
	}
	a.wake()
	a.syncLibrary(g)
	return nil
}
