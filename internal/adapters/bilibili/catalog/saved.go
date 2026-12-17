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
	return c.readMembership(ctx, item)
}

func (c *Client) readMembership(ctx context.Context, item domain.SavedItem) (domain.SavedItem, error) {
	if item.Section == domain.Favorites {
		folders, err := c.favoriteFolders(ctx, item.ArchiveID)
		if err != nil {
			return domain.SavedItem{}, err
		}
		item.Destinations = folders
	} else {
		body, err := c.scope.JSON(ctx, transport.WatchLater, nil)
		if err != nil {
			return domain.SavedItem{}, err
		}
		data, _ := dataObject(body)
		rows, _, err := libraryRows(data, domain.LibraryRequest{Section: domain.WatchLater})
		if err != nil {
			return domain.SavedItem{}, err
		}
		target := domain.Destination{Folder: domain.Folder{Title: "稍后再看"}}
		for _, raw := range rows {
			row, ok := object(raw)
			id, _ := text(row["bvid"])
			aid, _ := number(row["aid"])
			if !ok || (!validBV(id) && aid <= 0) {
				return domain.SavedItem{}, domain.InvalidResponse
			}
			if id == string(item.Video) || aid == item.ArchiveID {
				if id != "" && id != string(item.Video) || aid > 0 && aid != item.ArchiveID {
					return domain.SavedItem{}, domain.InvalidResponse
				}
				target.Saved = true
				break
			}
		}
		count, _ := number(data["count"])
		more, _ := boolean(data["has_more"])
		if !target.Saved && (more || count > int64(len(rows))) {
			return domain.SavedItem{}, domain.InvalidResponse
		}
		item.Destinations = []domain.Destination{target}
	}
	return item, c.check(ctx)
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
	err := c.scope.SetSaved(ctx, item.Section, item.ArchiveID, folder, save)
	if err != nil {
		return domain.SavedItem{}, err
	}
	// Watch later can briefly return the previous list after acknowledging
	// the change. Only re-read a known stale value, within the same deadline.
	for _, delay := range []time.Duration{0, 350 * time.Millisecond, time.Second} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return domain.SavedItem{}, contextCode(ctx.Err())
			case <-time.After(delay):
			}
		}
		actual, err := c.readMembership(ctx, item)
		if err != nil {
			return domain.SavedItem{}, err
		}
		confirmed, ok := actual.Destination(folder)
		if !ok {
			break
		}
		if confirmed.Saved == save {
			return actual, nil
		}
		if item.Section != domain.WatchLater {
			break
		}
	}
	return domain.SavedItem{}, domain.Unavailable
}
