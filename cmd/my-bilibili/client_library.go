package main

import (
	"context"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/pages/browse"
)

// Keep one accepted page per section, but only one reader across the scope.
type clientLibrary struct {
	libraryPosition
	positions map[catalog.LibrarySection]libraryPosition
	hidden    bool
	section   catalog.LibrarySection
	pending   *libraryRead
	failed    *libraryRead
}

type libraryPosition struct {
	accepted time.Time
	reload   bool
	page     *catalog.LibraryPage
	previous []catalog.LibraryRequest
	current  catalog.LibraryRequest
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
	l.section, l.failed = section, nil
}

type libraryRead struct {
	request catalog.LibraryRequest
	page    catalog.LibraryPage
	code    catalog.Code
	cancel  context.CancelFunc
	done    chan struct{}
	index   int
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
	if g.cloud != nil && g.cloud.changed.Swap(false) {
		// A report can move an archive across pages, invalidating old cursors.
		delete(l.positions, catalog.CloudHistory)
		if l.section == catalog.CloudHistory {
			l.cancel()
			l.libraryPosition, l.failed = libraryPosition{}, nil
		}
	}
	if section == 0 || l.section != section {
		l.cancel()
	}
	if r := l.pending; r != nil && l.joined() {
		l.pending = nil
		if r.cancel != nil {
			r.cancel()
			if r.code != catalog.None {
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
	if returning && l.page != nil && time.Since(l.accepted) >= 2*time.Minute {
		l.reload = true
	}
	l.hidden = false
	if l.reload && l.pending == nil {
		request := l.current
		if request.Section == 0 {
			request.Section = section
		}
		request.ReloadFolders = section == catalog.Favorites
		l.reload, l.accepted = false, time.Time{}
		l.load(g, request, len(l.previous))
	}
	if l.pending == nil && l.page == nil && l.failed == nil {
		l.load(g, catalog.LibraryRequest{Section: section}, 0)
	}
	state := browse.State{Section: section, Page: l.page, Number: len(l.previous) + 1, Loading: l.pending != nil, Covers: scopeCoverView{g}}
	if l.failed != nil {
		state.Error = l.failed.code
	}
	a.shell.SetLibrary(state)
}

func (l *clientLibrary) load(g *clientScope, req catalog.LibraryRequest, index int) {
	ctx, cancel := context.WithCancel(g.scope.Context())
	r := &libraryRead{request: req, index: index, done: make(chan struct{}), cancel: cancel}
	l.pending, l.failed = r, nil
	go func() {
		defer close(r.done)
		page, err := g.catalog.Library(ctx, req)
		if err != nil {
			r.code = catalog.FailureCode(err)
			return
		}
		r.page = page
	}()
}

func (l *clientLibrary) accept(r *libraryRead) {
	if r.request.Section == catalog.Favorites {
		if r.request.Folder != 0 && r.request.Folder != r.page.Folder {
			r.index, r.request.Page = 0, 1
		}
		r.request.ReloadFolders = false
		r.request.Folder = r.page.Folder
		if r.page.Folders == nil && l.page != nil && r.request.Folder != 0 {
			r.page.Folders = l.page.Folders
		}
	}
	if r.index > len(l.previous) {
		l.previous = append(l.previous, l.current)
	} else {
		l.previous = l.previous[:r.index]
	}
	l.page, l.current = &r.page, r.request
	l.accepted = time.Now()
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
	l := &g.library
	if l.section != state.Section || l.pending != nil || l.page != state.Page {
		return catalog.Canceled
	}
	page := l.page
	index := len(l.previous)
	switch {
	case action.Direction != 0 && state.Section == catalog.WatchLater && page != nil:
		return nil // The current page contains the full list, already checked above.
	case action.Video != "" && page != nil:
		for _, v := range page.Videos {
			if v.ID == action.Video {
				entry := catalog.Entry{Kind: catalog.BVEntry, ID: string(v.ID)}
				if state.Section == catalog.Favorites || state.Section == catalog.Following {
					return a.core.OpenEntry(entry)
				}
				return a.core.openWithProgress(entry, v)
			}
		}
		return catalog.Invalid
	case action.Folder != 0 && page != nil:
		for _, folder := range page.Folders {
			if folder.ID == action.Folder {
				l.load(g, catalog.LibraryRequest{Section: catalog.Favorites, Folder: folder.ID}, 0)
				a.syncLibrary(g)
				return nil
			}
		}
		return catalog.Invalid
	case action.Direction < 0 && index > 0:
		l.load(g, l.previous[index-1], index-1)
	case action.Direction > 0 && page != nil && page.Next.Section != 0:
		l.load(g, page.Next, index+1)
	case action.Retry && l.failed != nil:
		l.load(g, l.failed.request, l.failed.index)
	case action.Refresh:
		request := catalog.LibraryRequest{Section: l.section}
		if page != nil && l.section == catalog.Favorites && page.Folder != 0 {
			request.Folder = page.Folder
			request.ReloadFolders = true
		}
		l.load(g, request, 0)
	default:
		return catalog.Invalid
	}
	a.syncLibrary(g)
	return nil
}
