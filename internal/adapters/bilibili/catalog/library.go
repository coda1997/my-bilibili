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

// Library reads one account-owned page. Watch later returns its whole list,
// which the desktop paginates locally. Folder discovery shares the page deadline.
func (c *Client) Library(parent context.Context, req domain.LibraryRequest) (domain.LibraryPage, error) {
	var page domain.LibraryPage
	if err := c.check(parent); err != nil {
		return page, err
	}
	if !c.scope.State().Authenticated {
		return page, domain.LoginRequired
	}
	ctx, finish := c.operation(parent)
	defer finish()
	if !req.LibraryFilter.Valid(req.Section) || req.Page < 0 || req.Folder < 0 {
		return page, domain.Invalid
	}
	page.LibraryFilter = req.LibraryFilter
	var route transport.Route
	var watchRevision uint64
	params := url.Values{}
	if req.Keyword != "" {
		params.Set("keyword", req.Keyword)
	}
	switch req.Section {
	case domain.Following:
		route = transport.Following
		if req.Offset != "" {
			params.Set("offset", req.Offset)
		}
	case domain.CloudHistory:
		route = transport.CloudHistory
		if req.Keyword != "" {
			if req.Max != 0 || req.ViewAt != 0 {
				return page, domain.Invalid
			}
			route = transport.HistorySearch
			req.Page = max(1, req.Page)
			params.Set("pn", strconv.Itoa(req.Page))
		} else if req.Max != 0 || req.ViewAt != 0 {
			params.Set("max", strconv.FormatInt(req.Max, 10))
			params.Set("view_at", strconv.FormatInt(req.ViewAt, 10))
		}
	case domain.WatchLater:
		route = transport.WatchLater
		_, watchRevision = c.watchSnapshot()
	case domain.Favorites:
		route = transport.FavoriteVideos
		if req.Folder == 0 || req.ReloadFolders {
			folders, err := c.favoriteFolders(ctx, 0)
			if err != nil || len(folders) == 0 {
				return page, err
			}
			for _, target := range folders {
				page.Folders = append(page.Folders, target.Folder)
			}
			selected := folders[0].ID
			for _, folder := range folders {
				if folder.ID == req.Folder {
					selected = folder.ID
					break
				}
			}
			if req.Folder != 0 && req.Folder != selected {
				req.Page = 1
			}
			req.Folder, req.ReloadFolders = selected, false
		}
		page.Folder = req.Folder
		req.Page = max(1, req.Page)
		params.Set("media_id", strconv.FormatInt(req.Folder, 10))
		params.Set("pn", strconv.Itoa(req.Page))
		params.Set("order", [...]string{"mtime", "view", "pubtime"}[req.Order])
	default:
		return page, domain.Invalid
	}
	body, err := c.scope.JSON(ctx, route, params)
	if err != nil {
		return domain.LibraryPage{}, err
	}
	data, _ := dataObject(body)
	if req.Section == domain.Favorites {
		info, _ := object(data["info"])
		for i, f := range page.Folders {
			if f.ID == req.Folder && info["intro"] != nil {
				intro, ok := folderText(info["intro"], true)
				if !ok {
					return domain.LibraryPage{}, domain.InvalidResponse
				}
				page.Folders[i].Intro = intro
			}
		}
	}
	rows, next, err := libraryRows(data, req)
	if err != nil {
		return domain.LibraryPage{}, err
	}
	page.Next = next
	seen := make(map[domain.VideoID]bool)
	invalid := false
	for _, raw := range rows {
		row, ok := object(raw)
		if !ok {
			invalid = true
			continue
		}
		if skipLibraryRow(req.Section, row) {
			continue
		}
		video, location, ok := libraryVideo(req.Section, row)
		if !ok {
			invalid = true
			continue
		}
		if seen[video.ID] {
			continue
		}
		seen[video.ID] = true
		c.registerCardImages(&video.Summary, location)
		page.Videos = append(page.Videos, video)
	}
	if invalid && len(page.Videos) == 0 {
		return domain.LibraryPage{}, domain.InvalidResponse
	}
	if err := c.check(ctx); err != nil {
		return domain.LibraryPage{}, err
	}
	if req.Section == domain.WatchLater {
		c.publishWatch(indexWatchList(data, rows), watchRevision)
	}
	return page, nil
}

// FavoriteFolders reads folder metadata independently from a selected folder's
// videos, so callers can report the two fixed routes separately.
func (c *Client) FavoriteFolders(parent context.Context) ([]domain.Folder, error) {
	if err := c.check(parent); err != nil {
		return nil, err
	}
	if !c.scope.State().Authenticated {
		return nil, domain.LoginRequired
	}
	ctx, finish := c.operation(parent)
	defer finish()
	destinations, err := c.favoriteFolders(ctx, 0)
	if err != nil {
		return nil, err
	}
	folders := make([]domain.Folder, 0, len(destinations))
	for _, destination := range destinations {
		folders = append(folders, destination.Folder)
	}
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	return folders, nil
}

func (c *Client) accountMID(ctx context.Context) (int64, error) {
	mid := c.scope.VerifiedMID()
	if mid <= 0 {
		body, err := c.scope.JSON(ctx, transport.LibraryAccount, nil)
		if err != nil {
			return 0, err
		}
		nav, _ := dataObject(body)
		mid, _ = number(nav["mid"])
		if mid <= 0 {
			return 0, domain.InvalidResponse
		}
	}
	return mid, nil
}

// Folder names and descriptions are editable plain text, not search HTML.
func folderText(raw json.RawMessage, intro bool) (string, bool) {
	value, ok := text(raw)
	if !ok {
		return "", false
	}
	if intro {
		return boundedText(value, 0, 2048, true)
	}
	return boundedText(value, 1, 256, false)
}

func (c *Client) favoriteFolders(ctx context.Context, aid int64) ([]domain.Destination, error) {
	mid, err := c.accountMID(ctx)
	if err != nil {
		return nil, err
	}
	params := url.Values{"up_mid": {strconv.FormatInt(mid, 10)}}
	if aid > 0 {
		params.Set("rid", strconv.FormatInt(aid, 10))
	}
	body, err := c.scope.JSON(ctx, transport.FavoriteFolders, params)
	if err != nil {
		return nil, err
	}
	data, _ := dataObject(body)
	rows, ok := array(data["list"])
	count, hasCount := number(data["count"])
	if !ok && hasCount && count == 0 && bytes.Equal(data["list"], []byte("null")) {
		return nil, nil
	}
	if !ok || len(rows) > 1000 {
		return nil, domain.InvalidResponse
	}
	var folders []domain.Destination
	seen := make(map[int64]bool)
	for _, raw := range rows {
		row, _ := object(raw)
		id, _ := number(row["id"])
		title, ok := folderText(row["title"], false)
		if id <= 0 || !ok || seen[id] {
			return nil, domain.InvalidResponse
		}
		seen[id] = true
		attr, known := number(row["attr"])
		// The default is listed first. Never allow deletion based on a
		// missing attribute, an unfamiliar flag or the display name alone.
		custom := len(folders) > 0 && known && (attr == 0 || attr == 1) && title != "默认收藏夹"
		if flag, exists := row["is_default"]; exists {
			custom = custom && (bytes.Equal(flag, []byte("false")) || bytes.Equal(flag, []byte("0")))
		}
		target := domain.Destination{Folder: domain.Folder{ID: id, Title: title, Custom: custom, Private: attr&1 != 0}}
		if row["intro"] != nil {
			intro, valid := folderText(row["intro"], true)
			if !valid {
				return nil, domain.InvalidResponse
			}
			target.Intro = intro
		}
		if aid > 0 {
			flag, valid := number(row["fav_state"])
			if !valid || flag < 0 || flag > 1 {
				return nil, domain.InvalidResponse
			}
			target.Saved = flag == 1
		}
		folders = append(folders, target)
	}
	return folders, c.check(ctx)
}

func libraryRows(data map[string]json.RawMessage, req domain.LibraryRequest) ([]json.RawMessage, domain.LibraryRequest, error) {
	var next domain.LibraryRequest
	key := "list"
	more, _ := boolean(data["has_more"])
	switch req.Section {
	case domain.Following:
		key = "items"
		if more {
			offset, _ := text(data["offset"])
			value, err := strconv.ParseUint(offset, 10, 64)
			if err != nil || value == 0 || offset == req.Offset {
				return nil, next, domain.InvalidResponse
			}
			next = domain.LibraryRequest{Section: req.Section, Offset: offset}
		}
	case domain.Favorites:
		key = "medias"
		info, _ := object(data["info"])
		if id, ok := number(info["id"]); ok && id != req.Folder {
			return nil, next, domain.InvalidResponse
		}
		if more {
			next = req
			next.Page++
		}
	}
	rows, ok := array(data[key])
	if !ok && bytes.Equal(data[key], []byte("null")) && !more {
		count, known := number(data["count"])
		if req.Section == domain.Favorites {
			info, _ := object(data["info"])
			count, known = number(info["media_count"])
		} else if req.Section == domain.CloudHistory && req.Keyword != "" {
			page, _ := object(data["page"])
			count, known = number(page["total"])
		}
		if known && count == 0 {
			return nil, next, nil
		}
	}
	if !ok || len(rows) > 1000 {
		return nil, next, domain.InvalidResponse
	}
	if req.Section == domain.CloudHistory && req.Keyword != "" {
		page, _ := object(data["page"])
		total, known := number(page["total"])
		if more || known && total > int64(req.Page)*20 || !known && len(rows) == 20 {
			next = req
			next.Page++
		}
	} else if req.Section == domain.CloudHistory && len(rows) > 0 {
		cursor, _ := object(data["cursor"])
		id, _ := number(cursor["max"])
		at, _ := number(cursor["view_at"])
		if id > 0 && at > 0 && (req.Max != id || req.ViewAt != at) {
			next = domain.LibraryRequest{Section: req.Section, Max: id, ViewAt: at}
		}
	}
	return rows, next, nil
}

func skipLibraryRow(section domain.LibrarySection, row map[string]json.RawMessage) bool {
	switch section {
	case domain.Following:
		kind, ok := text(row["type"])
		return ok && kind != "DYNAMIC_TYPE_AV"
	case domain.CloudHistory:
		history, _ := object(row["history"])
		kind, ok := text(history["business"])
		return ok && kind != "archive"
	case domain.Favorites:
		kind, ok := number(row["type"])
		attr, _ := number(row["attr"])
		return ok && kind != 2 || attr&1 != 0
	case domain.WatchLater:
		state, _ := number(row["state"])
		return state < 0
	}
	return false
}

func libraryVideo(section domain.LibrarySection, row map[string]json.RawMessage) (domain.LibraryVideo, cardImages, bool) {
	var video domain.LibraryVideo
	var name, face json.RawMessage
	bv, cover := row["bvid"], row["cover"]
	title := row["title"]
	seconds, _ := number(row["duration"])
	switch section {
	case domain.WatchLater:
		summary, ok := archiveSummary(row)
		owner, _ := object(row["owner"])
		avatar, _ := text(owner["face"])
		location, _ := text(row["pic"])
		video.Summary = summary
		setProgress(&video, row["cid"], row["progress"])
		return video, cardImages{cover: location, avatar: avatar}, ok
	case domain.Following:
		modules, _ := object(row["modules"])
		author, _ := object(modules["module_author"])
		dynamic, _ := object(modules["module_dynamic"])
		major, _ := object(dynamic["major"])
		archive, _ := object(major["archive"])
		name, face = author["name"], author["face"]
		video.CreatorID, _ = number(author["mid"])
		video.Published = followingPublished(author["pub_ts"])
		bv, title, cover = archive["bvid"], archive["title"], archive["cover"]
		duration, _ := durationText(archive["duration_text"])
		seconds = int64(duration / time.Second)
	case domain.CloudHistory:
		history, _ := object(row["history"])
		bv, name, face = history["bvid"], row["author_name"], row["author_face"]
		video.ArchiveID, _ = number(history["oid"])
		video.CreatorID, _ = number(row["author_mid"])
		video.PartTitle, _ = plain(history["part"], 1, 512, false, false)
		video.WatchedAt, _ = number(row["view_at"])
	case domain.Favorites:
		video.ArchiveID, _ = number(row["id"])
		upper, _ := object(row["upper"])
		name, face = upper["name"], upper["face"]
		video.CreatorID, _ = number(upper["mid"])
		if len(bv) == 0 {
			bv = row["bv_id"]
		}
		stats, _ := object(row["cnt_info"])
		video.Views, _ = number(stats["play"])
	}
	id, _ := text(bv)
	creator, ok := plain(name, 1, 256, false, false)
	label, titleOK := plain(title, 1, 512, false, false)
	if !ok || !titleOK || !validBV(id) || seconds <= 0 || seconds > 7*24*3600 {
		return video, cardImages{}, false
	}
	video.ID = domain.VideoID(id)
	video.Creator, video.Title, video.Duration = creator, label, time.Duration(seconds)*time.Second
	if section == domain.CloudHistory {
		history, _ := object(row["history"])
		setProgress(&video, history["cid"], row["progress"])
	}
	location, _ := text(cover)
	avatar, _ := text(face)
	return video, cardImages{cover: location, avatar: avatar}, true
}

// The feed sends Unix seconds as either a JSON integer or a quoted decimal.
func followingPublished(raw json.RawMessage) int64 {
	var value json.Number
	if json.Unmarshal(raw, &value) != nil {
		return 0
	}
	seconds, err := value.Int64()
	if err != nil || seconds <= 0 || seconds > 253402300799 {
		return 0
	}
	return seconds
}

func setProgress(video *domain.LibraryVideo, part, position json.RawMessage) {
	cid, _ := number(part)
	progress, ok := number(position)
	if cid > 0 {
		video.Part = domain.PartID(strconv.FormatInt(cid, 10))
	}
	if !ok {
		return
	}
	video.Completed = progress == -1 || progress >= int64(video.Duration/time.Second)
	if !video.Completed && progress > 0 && cid > 0 {
		video.Position = time.Duration(progress) * time.Second
	}
}
