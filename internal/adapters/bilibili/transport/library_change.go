package transport

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"my-bilibili/internal/catalog"
)

// ChangeLibrary submits a single command. Folder metadata is freshly resolved
// by the catalog adapter; a missing/default source cannot authorize deletion.
func (s *Scope) ChangeLibrary(ctx context.Context, c catalog.LibraryChange, source catalog.Folder, mid int64) error {
	if ctx == nil || !c.Valid() || c.Folder != source.ID {
		return catalog.Invalid
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	form := url.Values{}
	var path string
	switch c.Kind {
	case catalog.DeleteVisit:
		path = "/x/v2/history/delete"
		form.Set("kid", "archive_"+id(c.Archives[0]))
	case catalog.ClearHistory:
		path = "/x/v2/history/clear"
	case catalog.PauseHistory, catalog.ResumeHistory:
		path = "/x/v2/history/shadow/set"
		form.Set("switch", strconv.FormatBool(c.Kind == catalog.PauseHistory))
	case catalog.CreateFolder, catalog.EditFolder:
		path = "/x/v3/fav/folder/add"
		if c.Kind == catalog.EditFolder {
			if !source.Custom {
				return catalog.Invalid
			}
			path = "/x/v3/fav/folder/edit"
			form.Set("media_id", id(c.Folder))
		}
		form.Set("title", c.Title)
		form.Set("intro", c.Intro)
		form.Set("privacy", "0")
		if c.Private {
			form.Set("privacy", "1")
		}
	case catalog.DeleteFolder:
		if !source.Custom {
			return catalog.Invalid
		}
		path = "/x/v3/fav/folder/del"
		form.Set("media_ids", id(c.Folder))
	case catalog.CleanFavorites:
		path = "/x/v3/fav/resource/clean"
		form.Set("media_id", id(c.Folder))
	case catalog.MoveFavorites, catalog.CopyFavorites, catalog.RemoveFavorites:
		resources := make([]string, len(c.Archives))
		for i, aid := range c.Archives {
			resources[i] = id(aid) + ":2"
		}
		form.Set("resources", strings.Join(resources, ","))
		if c.Kind == catalog.RemoveFavorites {
			path = "/x/v3/fav/resource/batch-del"
			form.Set("media_id", id(c.Folder))
		} else {
			if mid <= 0 {
				return catalog.Invalid
			}
			path = "/x/v3/fav/resource/move"
			if c.Kind == catalog.CopyFavorites {
				path = "/x/v3/fav/resource/copy"
			}
			form.Set("src_media_id", id(c.Folder))
			form.Set("tar_media_id", id(c.Target))
			form.Set("mid", id(mid))
		}
	case catalog.ClearWatchLater:
		path = "/x/v2/history/toview/clear"
	case catalog.RemoveWatched:
		path = "/x/v2/history/toview/del"
		form.Set("viewed", "true")
	default:
		return catalog.Invalid
	}
	return s.postForm(ctx, path, form)
}
