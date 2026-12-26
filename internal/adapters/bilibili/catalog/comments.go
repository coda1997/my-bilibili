package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

// Comments keeps the anonymous, text-only probe compatible with redacted
// recordings, which deliberately omit reply identities.
func (c *Client) Comments(ctx context.Context, aid int64) ([]domain.Comment, error) {
	page, err := c.readComments(ctx, transport.Comments, aid, 0, 1, domain.Hot)
	return page.Comments, err
}

func (c *Client) CommentPage(ctx context.Context, aid int64, page int, sort domain.CommentSort) (domain.CommentPage, error) {
	return c.readComments(ctx, transport.CommentPage, aid, 0, page, sort)
}

func (c *Client) CommentReplies(ctx context.Context, aid, root int64, page int) (domain.CommentPage, error) {
	return c.readComments(ctx, transport.CommentReplies, aid, root, page, domain.Latest)
}

func (c *Client) readComments(parent context.Context, route transport.Route, aid, root int64, page int, sort domain.CommentSort) (domain.CommentPage, error) {
	if err := c.check(parent); err != nil {
		return domain.CommentPage{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	params := url.Values{"oid": {strconv.FormatInt(aid, 10)}, "pn": {strconv.Itoa(page)}}
	size := domain.CommentPageSize
	if route == transport.CommentReplies {
		params.Set("root", strconv.FormatInt(root, 10))
		size = domain.ReplyPageSize
	} else {
		params.Set("sort", strconv.Itoa(int(sort)))
	}
	body, err := c.browseJSON(ctx, route, params)
	if err != nil {
		return domain.CommentPage{}, err
	}
	data, _ := dataObject(body)
	result := domain.CommentPage{Page: page, Sort: sort}
	if raw, exists := data["page"]; exists {
		meta, _ := object(raw)
		count, ok := number(meta["count"])
		if !ok || count < 0 {
			return domain.CommentPage{}, domain.InvalidResponse
		}
		if raw, exists := meta["num"]; exists {
			n, ok := number(raw)
			// Beyond the guest hot preview the service can return code 0
			// with an all-zero page and null replies, not a real empty page.
			if ok && n == 0 && count == 0 && route == transport.CommentPage &&
				(page > 1 || sort == domain.Latest) && !c.scope.State().Authenticated &&
				bytes.Equal(data["replies"], []byte("null")) {
				size, sizeOK := number(meta["size"])
				total, totalOK := number(meta["acount"])
				if sizeOK && size == 0 && totalOK && total == 0 {
					return domain.CommentPage{}, domain.LoginRequired
				}
			}
			if !ok || n != int64(page) {
				return domain.CommentPage{}, domain.InvalidResponse
			}
		}
		result.TotalCount = count
		result.HasMore = int64(page)*int64(size) < count
	}
	result.Comments, err = c.commentRows(data["replies"], aid, root, size, route == transport.Comments)
	if err != nil {
		return domain.CommentPage{}, err
	}
	if data["page"] == nil {
		result.HasMore = len(result.Comments) == size
	}
	if err := c.check(ctx); err != nil {
		return domain.CommentPage{}, err
	}
	return result, nil
}

func (c *Client) commentRows(raw json.RawMessage, aid, root int64, limit int, legacy bool) ([]domain.Comment, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	rows, ok := array(raw)
	if !ok {
		return nil, domain.InvalidResponse
	}
	var comments []domain.Comment
	for _, raw := range rows {
		comment, err := c.decodeComment(raw, aid, root, legacy)
		if err != nil {
			return nil, err
		}
		if comment.Message == "" {
			continue
		}
		comments = append(comments, comment)
		if len(comments) == limit {
			break
		}
	}
	if len(rows) > 0 && len(comments) == 0 {
		return nil, domain.InvalidResponse
	}
	return comments, nil
}

func (c *Client) decodeComment(raw json.RawMessage, aid, root int64, legacy bool) (domain.Comment, error) {
	row, _ := object(raw)
	if oid, ok := number(row["oid"]); !ok || oid != aid {
		return domain.Comment{}, domain.InvalidResponse
	}
	member, _ := object(row["member"])
	content, _ := object(row["content"])
	name, authorOK := plain(member["uname"], 1, 256, false, false)
	message, textOK := plain(content["message"], 1, 16384, true, false)
	if !authorOK || !textOK {
		// Deleted and moderated rows can have no displayable text.
		return domain.Comment{}, nil
	}
	avatar, _ := text(member["avatar"])
	comment := domain.Comment{Author: name, Message: message, AvatarID: c.rememberAvatar(avatar)}
	if legacy {
		return comment, nil
	}
	var action int64
	for key, dst := range map[string]*int64{
		"rpid": &comment.ID, "root": &comment.RootID, "parent": &comment.ParentID,
		"mid": &comment.AuthorID, "ctime": &comment.Published, "like": &comment.Likes,
		"action": &action, "rcount": &comment.ReplyCount,
	} {
		if value, exists := row[key]; exists {
			n, ok := number(value)
			if !ok || n < 0 {
				return domain.Comment{}, domain.InvalidResponse
			}
			*dst = n
		}
	}
	if comment.AuthorID == 0 {
		mid, _ := text(member["mid"])
		id, err := strconv.ParseInt(mid, 10, 64)
		if err == nil && id > 0 {
			comment.AuthorID = id
		}
	}
	if comment.ID <= 0 || comment.RootID != root || (root == 0) != (comment.ParentID == 0) ||
		comment.ID == root || comment.ID == comment.ParentID || comment.Published > 253402300799 {
		return domain.Comment{}, domain.InvalidResponse
	}
	comment.Liked = action == 1
	if root == 0 && row["replies"] != nil {
		replies, err := c.commentRows(row["replies"], aid, comment.ID, domain.ReplyPageSize, false)
		if err != nil {
			return domain.Comment{}, err
		}
		comment.Replies = replies
		comment.ReplyCount = max(comment.ReplyCount, int64(len(replies)))
	}
	return comment, nil
}

func (c *Client) SetCommentLike(parent context.Context, aid, id int64, liked bool) error {
	if err := c.check(parent); err != nil {
		return err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	if err := c.scope.SetCommentLike(ctx, aid, id, liked); err != nil {
		return err
	}
	return c.check(ctx)
}

func (c *Client) PostComment(parent context.Context, aid int64, post domain.CommentPost) (domain.Comment, error) {
	if err := c.check(parent); err != nil {
		return domain.Comment{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.PostComment(ctx, aid, post)
	if err != nil {
		return domain.Comment{}, err
	}
	data, _ := dataObject(body)
	comment, err := c.decodeComment(data["reply"], aid, post.RootID, false)
	if err != nil || comment.ID == 0 || comment.ParentID != post.ParentID {
		return domain.Comment{}, domain.InvalidResponse
	}
	if err := c.check(ctx); err != nil {
		return domain.Comment{}, err
	}
	return comment, nil
}
