package transport

import (
	"context"
	"net/url"
	"strconv"

	"my-bilibili/internal/catalog"
)

func (s *Scope) SetCommentLike(ctx context.Context, aid, id int64, liked bool) error {
	if id <= 0 {
		return catalog.Invalid
	}
	action := "0"
	if liked {
		action = "1"
	}
	_, err := s.writeComment(ctx, aid, "action", url.Values{"rpid": {strconv.FormatInt(id, 10)}, "action": {action}})
	return err
}

func (s *Scope) PostComment(ctx context.Context, aid int64, post catalog.CommentPost) ([]byte, error) {
	post, err := post.Validate()
	if err != nil {
		return nil, err
	}
	form := url.Values{"message": {post.Message}}
	if post.RootID != 0 {
		form.Set("root", strconv.FormatInt(post.RootID, 10))
		form.Set("parent", strconv.FormatInt(post.ParentID, 10))
	}
	return s.writeComment(ctx, aid, "add", form)
}

func (s *Scope) writeComment(parent context.Context, aid int64, path string, form url.Values) ([]byte, error) {
	if parent == nil || aid <= 0 {
		return nil, catalog.Invalid
	}
	if s.epoch == 0 {
		return nil, catalog.LoginRequired
	}
	ctx, finish := s.operation(parent)
	defer finish()
	form.Set("type", "1")
	form.Set("oid", strconv.FormatInt(aid, 10))
	body, _, err := s.request(ctx, "https://api.bilibili.com/x/v2/reply/"+path, "", jsonLimit, requestOptions{credentials: true, feed: true, form: form})
	if err != nil {
		return nil, err
	}
	if _, err = s.acceptJSONResponse(ctx, saveReceipt, body, true); err != nil {
		return nil, err
	}
	return body, nil
}
