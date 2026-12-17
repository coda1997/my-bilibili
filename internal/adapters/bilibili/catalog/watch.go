package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

// Related reads public summaries only. A click still goes through Detail and
// its normal playability checks. Keep cover locations within this client.
func (c *Client) Related(parent context.Context, id domain.VideoID) ([]domain.Summary, error) {
	if err := c.check(parent); err != nil {
		return nil, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.Related, url.Values{"bvid": {string(id)}})
	if err != nil {
		return nil, err
	}
	root, _ := object(body)
	rows, ok := array(root["data"])
	if !ok {
		return nil, domain.InvalidResponse
	}
	seen := map[string]bool{string(id): true}
	invalid := false
	var videos []domain.Summary
	for _, raw := range rows {
		row, _ := object(raw)
		bv, _ := text(row["bvid"])
		if seen[bv] {
			continue
		}
		item, valid := archiveSummary(row)
		if !valid {
			invalid = true
			continue
		}
		seen[bv] = true
		location, _ := text(row["pic"])
		if normalized, ok := archiveCoverURL(location); ok {
			item.CoverID = c.registerCover(normalized)
		}
		videos = append(videos, item)
		if len(videos) == 12 {
			break
		}
	}
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	if len(videos) == 0 && invalid {
		return nil, domain.InvalidResponse
	}
	return videos, nil
}

func archiveSummary(row map[string]json.RawMessage) (domain.Summary, bool) {
	id, _ := text(row["bvid"])
	title, validTitle := plain(row["title"], 1, 512, false, false)
	owner, _ := object(row["owner"])
	creator, validOwner := plain(owner["name"], 1, 256, false, false)
	seconds, _ := number(row["duration"])
	if !validBV(id) || !validTitle || !validOwner || seconds <= 0 || seconds > 7*24*3600 {
		return domain.Summary{}, false
	}
	item := domain.Summary{ID: domain.VideoID(id), Title: title, Creator: creator, Duration: time.Duration(seconds) * time.Second}
	stats, _ := object(row["stat"])
	item.CreatorID, _ = number(owner["mid"])
	item.Danmaku, _ = number(stats["danmaku"])
	if n, ok := number(stats["view"]); ok && n > 0 {
		item.Views = n
	}
	if ts, ok := number(row["pubdate"]); ok && ts > 0 && ts <= 253402300799 {
		item.Published = ts
	}
	return item, true
}

func (c *Client) Comments(parent context.Context, archiveID int64) ([]domain.Comment, error) {
	if err := c.check(parent); err != nil {
		return nil, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.Comments, url.Values{"oid": {strconv.FormatInt(archiveID, 10)}})
	if err != nil {
		return nil, err
	}
	data, _ := dataObject(body)
	raw := data["replies"]
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	rows, ok := array(raw)
	if !ok {
		return nil, domain.InvalidResponse
	}
	var comments []domain.Comment
	for _, raw := range rows {
		row, _ := object(raw)
		oid, ok := number(row["oid"])
		if !ok || oid != archiveID {
			return nil, domain.InvalidResponse
		}
		member, _ := object(row["member"])
		content, _ := object(row["content"])
		name, authorOK := plain(member["uname"], 1, 256, false, false)
		message, textOK := plain(content["message"], 1, 16384, true, false)
		if !authorOK || !textOK {
			continue
		}
		avatar, _ := text(member["avatar"])
		comments = append(comments, domain.Comment{Author: name, Message: message, AvatarID: c.rememberAvatar(avatar)})
		if len(comments) == 20 {
			break
		}
	}
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	if len(rows) > 0 && len(comments) == 0 {
		return nil, domain.InvalidResponse
	}
	return comments, nil
}
