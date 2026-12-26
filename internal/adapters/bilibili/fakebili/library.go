package fakebili

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
)

// CloudViewedAt is the synthetic second-part visit on the first archive.
const CloudViewedAt = 1700000000

type user struct {
	mid, folder int
	csrf        string
	mu          sync.Mutex
	favorites   []int
	later       []int
}

func newUser(id int) *user {
	u := &user{mid: 9000000000000000 + id*100, folder: 10000 + id, csrf: fmt.Sprintf("offline-csrf-%d", id)}
	// Reserve the first video for writes and seed a full page plus one.
	for i := 2; i <= archives; i++ {
		u.favorites = append(u.favorites, i)
	}
	return u
}

func (u *user) library(w http.ResponseWriter, path string, q, form url.Values) {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch path {
	case Following:
		if q.Get("type") != "video" {
			break
		}
		id := 1
		if len(q) != 1 {
			if len(q) != 2 || q.Get("offset") != "202" {
				break
			}
			id = 2
		}
		archive := object{"bvid": bvid(id), "title": title(id), "duration_text": "01:00"}
		modules := object{"module_author": owner(), "module_dynamic": object{"major": object{"archive": archive}}}
		reply(w, 0, object{"items": []object{{"type": "DYNAMIC_TYPE_AV", "modules": modules}},
			"offset": "202", "has_more": id == 1})
		return
	case CloudHistory:
		if q.Get("type") != "archive" || q.Get("ps") != "20" {
			break
		}
		start := 1
		if len(q) != 2 {
			if len(q) != 5 || q.Get("business") != "archive" || number(q.Get("max")) != pageSize ||
				number(q.Get("view_at")) != CloudViewedAt-pageSize+1 {
				break
			}
			start += pageSize
		}
		var rows []object
		for i := start; i < start+pageSize && i <= archives; i++ {
			rows = append(rows, object{
				"history": object{"business": "archive", "oid": i, "bvid": bvid(i), "cid": i*100 + 2, "page": 2, "part": "Blue signal"},
				"title":   title(i), "author_name": creator, "author_mid": ownerID,
				"duration": 60, "view_at": CloudViewedAt - i + 1, "progress": 11,
			})
		}
		cursor := object{"max": 0, "view_at": 0}
		if start == 1 {
			cursor = object{"max": pageSize, "view_at": CloudViewedAt - pageSize + 1, "business": "archive"}
		}
		reply(w, 0, object{"list": rows, "cursor": cursor})
		return
	case WatchLater:
		if len(q) != 0 {
			break
		}
		rows := make([]object, len(u.later))
		for i, id := range u.later {
			rows[i] = summary(id)
			rows[i]["progress"] = 0
		}
		reply(w, 0, object{"count": len(rows), "list": rows})
		return
	case FavoriteFolders:
		if q.Get("up_mid") != strconv.Itoa(u.mid) {
			break
		}
		folder := object{"id": u.folder, "title": "Offline favorites", "media_count": len(u.favorites)}
		if len(q) != 1 {
			id := number(q.Get("rid"))
			if len(q) != 3 || q.Get("type") != "2" || id == 0 || id > archives {
				break
			}
			folder["fav_state"] = 0
			if slices.Contains(u.favorites, id) {
				folder["fav_state"] = 1
			}
		}
		reply(w, 0, object{"count": 1, "list": []object{folder}})
		return
	case FavoriteVideos:
		page := number(q.Get("pn"))
		if len(q) != 5 || page == 0 || q.Get("ps") != "20" || q.Get("media_id") != strconv.Itoa(u.folder) ||
			q.Get("order") != "mtime" || q.Get("platform") != "web" {
			break
		}
		count := len(u.favorites)
		start, end := min(count, (page-1)*pageSize), min(count, page*pageSize)
		rows := []object{}
		for _, id := range u.favorites[start:end] {
			rows = append(rows, object{"type": 2, "id": id, "bvid": bvid(id), "title": title(id),
				"upper": owner(), "duration": 60, "cnt_info": object{"play": 1234}})
		}
		reply(w, 0, object{"info": object{"id": u.folder, "media_count": count}, "has_more": end < count, "medias": rows})
		return
	case WatchAdd, WatchDelete, FavoriteDeal:
		if form.Get("csrf") != u.csrf {
			reply(w, -111, nil)
			return
		}
		list, id, add := &u.later, number(form.Get("aid")), path == WatchAdd
		if path == FavoriteDeal {
			list, id, add = &u.favorites, number(form.Get("rid")), form.Has("add_media_ids")
			key := "del_media_ids"
			if add {
				key = "add_media_ids"
			}
			if len(form) != 4 || form.Get("type") != "2" || form.Get(key) != strconv.Itoa(u.folder) {
				break
			}
		} else if len(form) != 2 {
			break
		}
		if id == 0 || id > archives {
			break
		}
		if i := slices.Index(*list, id); i >= 0 {
			*list = slices.Delete(*list, i, i+1)
		}
		if add {
			*list = slices.Insert(*list, 0, id)
		}
		reply(w, 0, nil)
		return
	}
	w.WriteHeader(http.StatusBadRequest)
}
