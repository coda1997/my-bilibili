package transport

import (
	"context"
	"net/url"
	"strconv"

	"my-bilibili/internal/catalog"
)

// SetSaved sends one explicit change. The caller reconciles the membership by
// reading it again, including after an uncertain network outcome.
func (s *Scope) SetSaved(parent context.Context, section catalog.LibrarySection, aid, folder int64, save bool) error {
	if parent == nil || aid <= 0 {
		return catalog.Invalid
	}
	var path string
	form := url.Values{}
	archive := strconv.FormatInt(aid, 10)
	switch section {
	case catalog.Favorites:
		if folder <= 0 {
			return catalog.Invalid
		}
		path = "/x/v3/fav/resource/deal"
		form.Set("rid", archive)
		form.Set("type", "2")
		key := "add_media_ids"
		if !save {
			key = "del_media_ids"
		}
		form.Set(key, strconv.FormatInt(folder, 10))
	case catalog.WatchLater:
		if folder != 0 {
			return catalog.Invalid
		}
		path = "/x/v2/history/toview/add"
		if !save {
			path = "/x/v2/history/toview/del"
		}
		form.Set("aid", archive)
	default:
		return catalog.Invalid
	}
	return s.postForm(parent, path, form)
}

func (s *Scope) postForm(parent context.Context, path string, form url.Values) error {
	if s.epoch == 0 {
		return catalog.LoginRequired
	}
	ctx, finish := s.operation(parent)
	defer finish()
	body, _, err := s.request(ctx, "https://api.bilibili.com"+path, "", jsonLimit, requestOptions{credentials: true, feed: true, form: form})
	if err != nil {
		return err
	}
	_, err = s.acceptJSONResponse(ctx, saveReceipt, body, true)
	return err
}
