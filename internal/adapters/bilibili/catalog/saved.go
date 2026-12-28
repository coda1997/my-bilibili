package catalog

import (
	"context"
	"time"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

// Saved reads the canonical archive identity and the account's current choices
// only when a user opens the corresponding menu.
func (c *Client) Saved(parent context.Context, video domain.VideoID, section domain.LibrarySection) (domain.SavedItem, error) {
	var item domain.SavedItem
	if err := c.check(parent); err != nil {
		return item, err
	}
	if !c.scope.State().Authenticated {
		return item, domain.LoginRequired
	}
	if section != domain.Favorites && section != domain.WatchLater {
		return item, domain.Invalid
	}
	ctx, finish := c.operation(parent)
	defer finish()
	detail, err := c.Detail(ctx, domain.Entry{Kind: domain.BVEntry, ID: string(video)})
	if err != nil {
		return item, err
	}
	item = domain.SavedItem{Video: video, ArchiveID: detail.ArchiveID, Section: section}
	if section == domain.WatchLater {
		index, _ := c.watchSnapshot()
		if index != nil && time.Now().Before(index.expires) {
			return c.watchMembership(ctx, item, index)
		}
	}
	return c.readMembership(ctx, item)
}

func (c *Client) watchMembership(ctx context.Context, item domain.SavedItem, index *watchIndex) (domain.SavedItem, error) {
	if index == nil {
		return domain.SavedItem{}, domain.InvalidResponse
	}
	aid, byVideo := index.byVideo[item.Video]
	id, byArchive := index.byArchive[item.ArchiveID]
	if aid > 0 && aid != item.ArchiveID || id != "" && id != item.Video || !index.complete && !byVideo && !byArchive {
		return domain.SavedItem{}, domain.InvalidResponse
	}
	item.Destinations = []domain.Destination{{Folder: domain.Folder{Title: "稍后再看"}, Saved: byVideo || byArchive}}
	return item, c.check(ctx)
}

func (c *Client) readMembership(ctx context.Context, item domain.SavedItem) (domain.SavedItem, error) {
	if item.Section == domain.Favorites {
		folders, err := c.favoriteFolders(ctx, item.ArchiveID)
		if err != nil {
			return domain.SavedItem{}, err
		}
		item.Destinations = folders
		return item, c.check(ctx)
	}
	_, revision := c.watchSnapshot()
	body, err := c.scope.JSON(ctx, transport.WatchLater, nil)
	if err != nil {
		return domain.SavedItem{}, err
	}
	data, _ := dataObject(body)
	rows, _, err := libraryRows(data, domain.LibraryRequest{Section: domain.WatchLater})
	if err != nil {
		return domain.SavedItem{}, err
	}
	index := indexWatchList(data, rows)
	actual, err := c.watchMembership(ctx, item, index)
	// Readbacks during a write may still show the previous membership.
	if err == nil && len(item.Destinations) == 0 {
		c.publishWatch(index, revision)
	}
	return actual, err
}

// ChangeSaved never repeats a write. A successful receipt still needs a
// matching read before the UI offers to reverse the change.
func (c *Client) ChangeSaved(parent context.Context, item domain.SavedItem, folder int64, save bool) (domain.SavedItem, error) {
	if err := c.check(parent); err != nil {
		return domain.SavedItem{}, err
	}
	target, ok := item.Destination(folder)
	if !ok || !validBV(string(item.Video)) || target.Saved == save {
		return domain.SavedItem{}, domain.Invalid
	}
	ctx, finish := c.operation(parent)
	defer finish()
	if item.Section == domain.WatchLater {
		c.invalidateWatch()
		defer c.invalidateWatch()
	}
	err := c.scope.SetSaved(ctx, item.Section, item.ArchiveID, folder, save)
	if err != nil {
		return domain.SavedItem{}, err
	}
	var actual domain.SavedItem
	err = confirmSaved(ctx, func() (bool, error) {
		snapshot, err := c.readMembership(ctx, item)
		if err != nil {
			return false, err
		}
		confirmed, ok := snapshot.Destination(folder)
		if ok && confirmed.Saved == save {
			actual = snapshot
			return true, nil
		}
		if !ok || item.Section != domain.WatchLater {
			return false, domain.Unavailable
		}
		return false, nil
	})
	return actual, err
}

// Watch Later can briefly return the previous list after acknowledging a
// change. Re-read only known stale values, within the original deadline.
func confirmSaved(ctx context.Context, read func() (bool, error)) error {
	for _, delay := range []time.Duration{0, 350 * time.Millisecond, time.Second} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return contextCode(ctx.Err())
			case <-time.After(delay):
			}
		}
		if ok, err := read(); ok || err != nil {
			return err
		}
	}
	return domain.Unavailable
}
