package catalog

import (
	"context"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func (c *Client) HistoryPaused(parent context.Context) (bool, error) {
	if err := c.check(parent); err != nil {
		return false, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.HistoryShadow, nil)
	if err != nil {
		return false, err
	}
	root, _ := object(body)
	paused, ok := boolean(root["data"])
	if !ok {
		return false, domain.InvalidResponse
	}
	return paused, c.check(ctx)
}

func (c *Client) ChangeLibrary(parent context.Context, change domain.LibraryChange) error {
	if err := c.check(parent); err != nil {
		return err
	}
	if !change.Valid() {
		return domain.Invalid
	}
	if !c.scope.State().Authenticated {
		return domain.LoginRequired
	}
	ctx, finish := c.operation(parent)
	defer finish()
	var source domain.Folder
	var mid int64
	if change.Folder != 0 {
		folders, err := c.favoriteFolders(ctx, 0)
		if err != nil {
			return err
		}
		foundTarget := change.Target == 0
		for _, f := range folders {
			if f.ID == change.Folder {
				source = f.Folder
			}
			if f.ID == change.Target {
				foundTarget = true
			}
		}
		if source.ID == 0 || !foundTarget {
			return domain.Invalid
		}
		if change.Target != 0 {
			mid, err = c.accountMID(ctx)
			if err != nil {
				return err
			}
		}
	}
	if change.Section() == domain.WatchLater {
		c.invalidateWatch()
		defer c.invalidateWatch()
	}
	if err := c.scope.ChangeLibrary(ctx, change, source, mid); err != nil || change.Section() != domain.WatchLater {
		return err
	}
	return confirmSaved(ctx, func() (bool, error) {
		body, err := c.scope.JSON(ctx, transport.WatchLater, nil)
		if err != nil {
			return false, err
		}
		data, _ := dataObject(body)
		rows, _, err := libraryRows(data, domain.LibraryRequest{Section: domain.WatchLater})
		if err != nil {
			return false, err
		}
		if index := indexWatchList(data, rows); index == nil || !index.complete {
			return false, domain.InvalidResponse
		}
		if change.Kind == domain.ClearWatchLater {
			return len(rows) == 0, nil
		}
		for _, raw := range rows {
			row, _ := object(raw)
			progress, ok := number(row["progress"])
			if !ok {
				return false, domain.InvalidResponse
			}
			if progress != 0 {
				return false, nil
			}
		}
		return true, nil
	})
}
