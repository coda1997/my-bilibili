package main

import (
	"context"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
)

// A collection edit belongs to the signed-in scope, not the player. Closing
// its dialog dismisses the result but does not abandon a submitted change.
type saveOperation struct {
	target *desktop.SaveTarget
	folder int64
	cancel context.CancelFunc
	done   chan struct{}
	result desktop.SaveStatus
}

func (a *clientApplication) saveAction(target *desktop.SaveTarget, from *desktop.SaveStatus, folder int64) error {
	g := a.core.group
	if target == nil || !a.libraryEligible(g) || g.scope.State().Revision != target.Scope || g.scope.ExpireIfNeeded() {
		return catalog.Canceled
	}
	if g.saving != nil || g.library.writing() || g.engaging != nil && g.engaging.change.Action == catalog.Triple {
		return catalog.Unavailable
	}
	var destination catalog.Destination
	if from != nil {
		if from != g.saved || target != g.savedTarget || from.Item.Video != target.Video || from.Item.Section != target.Section {
			return catalog.Canceled
		}
		var ok bool
		destination, ok = from.Item.Destination(folder)
		if !ok {
			return catalog.Invalid
		}
	}
	ctx, cancel := context.WithCancel(g.scope.Context())
	op := &saveOperation{target: target, folder: folder, cancel: cancel, done: make(chan struct{})}
	op.result.Changing = from != nil
	g.saving, g.saved, g.savedTarget = op, nil, nil
	a.wake()
	a.shell.SetSaveBusy(true)
	go func() {
		defer close(op.done)
		var err error
		if from == nil {
			op.result.Item, err = g.catalog.Saved(ctx, target.Video, target.Section)
		} else {
			op.result.Item, err = g.catalog.ChangeSaved(ctx, from.Item, folder, !destination.Saved)
			if err == nil {
				op.result.Message = savedFeedback(target.Section, destination)
			}
		}
		if err != nil {
			op.result.Error = catalog.FailureCode(err)
		}
	}()
	return nil
}

func savedFeedback(section catalog.LibrarySection, previous catalog.Destination) string {
	if section == catalog.WatchLater {
		if previous.Saved {
			return "已移出稍后再看"
		}
		return "已加入稍后再看"
	}
	if previous.Saved {
		return "已从「" + previous.Title + "」移除"
	}
	return "已收藏到「" + previous.Title + "」"
}

func (a *clientApplication) syncSaved(g *clientScope) {
	op := g.saving
	if op == nil || !channelDone(op.done) {
		return
	}
	op.cancel()
	g.saving = nil
	a.shell.SetSaveBusy(false)
	if !a.libraryEligible(g) {
		a.shell.SetSaveStatus(op.target, &desktop.SaveStatus{Error: catalog.LoginRequired})
		return
	}
	if op.result.Changing {
		g.library.invalidateSaved(op.target.Section, op.folder)
	}
	if op.result.Error == catalog.None {
		g.savedTarget, g.saved = op.target, &op.result
	}
	a.shell.SetSaveStatus(op.target, &op.result)
	if op.target.Section == catalog.Favorites {
		g.syncFavorite(op)
	}
}

func (l *clientLibrary) invalidateSaved(section catalog.LibrarySection, folder int64) {
	if position, ok := l.positions[section]; ok {
		position.reload = true
		l.positions[section] = position
	}
	if l.section == section && (folder == 0 || l.pending != nil || l.page == nil || l.page.Folder == folder) {
		// An interrupted request may have reached the server. Retire any older
		// list read, but retain the selected folder when returning from playback.
		l.cancelRead()
		l.reload = true
	}
}
