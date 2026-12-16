//go:build e2e

package main

import (
	"fmt"
	"net/http"

	"my-bilibili/internal/catalog"
)

func syntheticLibrary(req *http.Request) (*http.Response, error) {
	q := req.URL.Query()
	path := req.URL.Path
	if path == "/x/v3/fav/folder/created/list-all" {
		if q.Get("up_mid") != "42" {
			return nil, catalog.Invalid
		}
		return syntheticEnvelope(map[string]any{"count": 2, "list": []any{
			map[string]any{"id": 11, "title": "默认收藏夹"}, map[string]any{"id": 12, "title": "周末片单"},
		}})
	}
	first, count := 1, 8
	if q.Has("offset") || q.Has("max") || q.Get("pn") == "2" {
		first = 9
		count = 4
	}
	if path == "/x/v2/history/toview" {
		count = 24
	}
	if q.Get("media_id") == "12" {
		first = 5
		count = 6
	}
	data := map[string]any{}
	key := "list"
	rows := []any{}
	for n := first; n < first+count; n++ {
		title := fmt.Sprintf("原创测试视频 %02d", n)
		owner := map[string]any{"name": "测试 UP 主"}
		pic := fmt.Sprintf("https://i0.hdslb.com/bfs/archive/synthetic_%d.png", n)
		progress := n * 3 % 28
		if n%4 == 0 {
			progress = -1
		}
		switch path {
		case "/x/polymer/web-dynamic/v1/feed/all":
			key = "items"
			data["has_more"], data["offset"] = first == 1, "9001"
			archive := map[string]any{"bvid": syntheticBV(n), "title": title, "cover": pic, "duration_text": "00:30"}
			modules := map[string]any{"module_author": owner, "module_dynamic": map[string]any{"major": map[string]any{"archive": archive}}}
			rows = append(rows, map[string]any{"type": "DYNAMIC_TYPE_AV", "modules": modules})
		case "/x/web-interface/history/cursor":
			if first == 1 {
				data["cursor"] = map[string]any{"max": 8, "view_at": 1700000000, "business": "archive"}
			}
			history := map[string]any{"business": "archive", "bvid": syntheticBV(n), "cid": n*100 + 1}
			rows = append(rows, map[string]any{"history": history, "author_name": owner["name"], "title": title, "duration": 30, "progress": progress, "cover": pic})
		case "/x/v2/history/toview":
			rows = append(rows, map[string]any{"bvid": syntheticBV(n), "title": title, "owner": owner, "duration": 30, "pic": pic, "progress": progress, "cid": n*100 + 1})
		case "/x/v3/fav/resource/list":
			key = "medias"
			data["has_more"] = first == 1
			rows = append(rows, map[string]any{"type": 2, "bvid": syntheticBV(n), "title": title, "upper": owner, "duration": 30, "cover": pic})
		}
	}
	data[key] = rows
	return syntheticEnvelope(data)
}
