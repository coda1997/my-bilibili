//go:build e2e

package main

import (
	"fmt"
	"net/http"
	"strconv"

	"my-bilibili/internal/catalog"
)

func (s *syntheticClientRoutes) syntheticSave(req *http.Request) (*http.Response, error) {
	if s.scene != signedInRecommendations || req.URL.Host != "api.bilibili.com" || req.URL.RawQuery != "" ||
		req.Header.Get("Cookie") != syntheticClientCookie || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
		req.ParseForm() != nil || req.PostForm.Get("csrf") != syntheticToken {
		return nil, catalog.Invalid
	}
	form := req.PostForm
	var aid, folder int
	var save bool
	switch req.URL.Path {
	case "/x/v3/fav/resource/deal":
		if len(form) != 4 || form.Get("type") != "2" {
			return nil, catalog.Invalid
		}
		aid, _ = strconv.Atoi(form.Get("rid"))
		save = form.Has("add_media_ids")
		key := "del_media_ids"
		if save {
			key = "add_media_ids"
		}
		folder, _ = strconv.Atoi(form.Get(key))
		if folder != 11 && folder != 12 {
			return nil, catalog.Invalid
		}
	case "/x/v2/history/toview/add", "/x/v2/history/toview/del":
		if len(form) != 2 {
			return nil, catalog.Invalid
		}
		aid, _ = strconv.Atoi(form.Get("aid"))
		save = req.URL.Path == "/x/v2/history/toview/add"
	default:
		return nil, catalog.Invalid
	}
	if aid <= 0 || aid > s.limit() {
		return nil, catalog.Invalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.membership == nil {
		s.membership = make(map[[2]int]bool)
	}
	s.membership[[2]int{folder, aid}] = save
	return syntheticEnvelope(nil)
}

func (s *syntheticClientRoutes) containsVideo(folder, aid int) bool {
	if saved, changed := s.membership[[2]int{folder, aid}]; changed {
		return saved
	}
	switch folder {
	case 11:
		return aid <= 12
	case 12:
		return aid >= 5 && aid <= 10
	default:
		return aid <= 24
	}
}

func (s *syntheticClientRoutes) syntheticLibrary(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := req.URL.Query()
	path := req.URL.Path
	if path == "/x/v3/fav/folder/created/list-all" {
		if q.Get("up_mid") != "42" {
			return nil, catalog.Invalid
		}
		folders := []map[string]any{{"id": 11, "title": "默认收藏夹"}, {"id": 12, "title": "周末片单"}}
		if q.Has("rid") {
			aid, err := strconv.Atoi(q.Get("rid"))
			if err != nil || aid <= 0 || q.Get("type") != "2" {
				return nil, catalog.Invalid
			}
			for i, folder := range folders {
				folder["fav_state"] = 0
				if s.containsVideo(11+i, aid) {
					folder["fav_state"] = 1
				}
			}
		}
		return syntheticEnvelope(map[string]any{"count": 2, "list": folders})
	}
	first, count := 1, 8
	nextOffset := "9001"
	switch q.Get("offset") {
	case "9001":
		first, count, nextOffset = 9, 4, "9002"
	case "9002":
		first, count, nextOffset = 13, 4, ""
	}
	if q.Has("max") {
		first, count = 9, 4
	}
	var videos []int
	more := false
	if path == "/x/v2/history/toview" || path == "/x/v3/fav/resource/list" {
		folder, _ := strconv.Atoi(q.Get("media_id"))
		for n := 1; n <= s.limit(); n++ {
			if s.containsVideo(folder, n) {
				videos = append(videos, n)
			}
		}
		if folder != 0 {
			if q.Get("pn") == "2" {
				videos = videos[min(8, len(videos)):]
			}
			more = len(videos) > 8
			videos = videos[:min(8, len(videos))]
		}
	} else {
		for n := first; n < first+count; n++ {
			videos = append(videos, n)
		}
	}
	data := map[string]any{}
	key := "list"
	rows := []any{}
	for _, n := range videos {
		title := fmt.Sprintf("原创测试视频 %02d", n)
		owner := map[string]any{"name": "测试 UP 主", "face": syntheticAvatar(n)}
		pic := fmt.Sprintf("https://i0.hdslb.com/bfs/archive/synthetic_%d.png", n)
		progress := n * 3 % 28
		if n%4 == 0 {
			progress = -1
		}
		switch path {
		case "/x/polymer/web-dynamic/v1/feed/all":
			key = "items"
			data["has_more"], data["offset"] = nextOffset != "", nextOffset
			archive := map[string]any{"bvid": syntheticBV(n), "title": title, "cover": pic, "duration_text": "00:30"}
			modules := map[string]any{"module_author": owner, "module_dynamic": map[string]any{"major": map[string]any{"archive": archive}}}
			rows = append(rows, map[string]any{"type": "DYNAMIC_TYPE_AV", "modules": modules})
		case "/x/web-interface/history/cursor":
			if first == 1 {
				data["cursor"] = map[string]any{"max": 8, "view_at": 1700000000, "business": "archive"}
			}
			history := map[string]any{"business": "archive", "bvid": syntheticBV(n), "cid": n*100 + 1}
			rows = append(rows, map[string]any{"history": history, "author_name": owner["name"], "author_face": owner["face"], "title": title, "duration": 30, "progress": progress, "cover": pic})
		case "/x/v2/history/toview":
			rows = append(rows, map[string]any{"bvid": syntheticBV(n), "title": title, "owner": owner, "duration": 30, "pic": pic, "progress": progress, "cid": n*100 + 1})
		case "/x/v3/fav/resource/list":
			key = "medias"
			data["has_more"] = more
			rows = append(rows, map[string]any{"type": 2, "bvid": syntheticBV(n), "title": title, "upper": owner, "duration": 30, "cover": pic})
		}
	}
	data[key] = rows
	return syntheticEnvelope(data)
}
