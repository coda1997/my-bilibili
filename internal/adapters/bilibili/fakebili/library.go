package fakebili

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// CloudViewedAt is the synthetic second-part visit on the first archive.
const CloudViewedAt = 1700000000

type user struct {
	mid, nextFolder int
	csrf            string
	mu              sync.Mutex
	folders         []*folder
	later           []int
	progress        [archives + 1]uint64
	history         []visit
	paused          bool
	engagement      [archives + 1]engagement
	followed        [archives + 1]bool
}

func newUser(id int) *user {
	u := &user{mid: 9000000000000000 + id*100, nextFolder: 10000 + id, csrf: fmt.Sprintf("offline-csrf-%d", id)}
	f := &folder{id: u.nextFolder, name: "Offline favorites", attr: 2}
	u.folders = []*folder{f}
	for i := 1; i <= archives; i++ {
		u.history = append(u.history, visit{aid: i, page: 2, progress: 11, at: CloudViewedAt - i + 1})
	}
	// Reserve the first video for writes and seed a full page plus one.
	for i := 2; i <= archives; i++ {
		f.items = append(f.items, i)
	}
	f.items = append(f.items, unavailableArchive)
	return u
}

func (u *user) library(w http.ResponseWriter, path string, q, form url.Values) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if form != nil && form.Get("csrf") != u.csrf {
		reply(w, -111, nil)
		return
	}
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
	case HistoryShadow:
		if len(q) != 0 {
			break
		}
		reply(w, 0, u.paused)
		return
	case HistorySet:
		if len(form) != 2 || form.Get("switch") != "true" && form.Get("switch") != "false" {
			break
		}
		u.paused = form.Get("switch") == "true"
		reply(w, 0, nil)
		return
	case HistoryDelete:
		kid, ok := strings.CutPrefix(form.Get("kid"), "archive_")
		id := number(kid)
		if len(form) != 2 || !ok || id == 0 || id > archives {
			break
		}
		u.history = slices.DeleteFunc(u.history, func(v visit) bool { return v.aid == id })
		reply(w, 0, nil)
		return
	case HistoryClear:
		if len(form) != 1 {
			break
		}
		u.history = nil
		reply(w, 0, nil)
		return
	case HistorySearch:
		if len(q) != 4 || q.Get("business") != "archive" || q.Get("ps") != "20" || q.Get("keyword") == "" || number(q.Get("pn")) == 0 {
			break
		}
		u.historySearch(w, q)
		return
	case CloudHistory:
		u.cloudHistory(w, q)
		return
	case HistoryReport:
		u.reportHistory(w, form)
		return
	case WatchLater:
		if len(q) != 0 {
			break
		}
		rows := make([]object, len(u.later))
		for i, id := range u.later {
			rows[i] = summary(id)
			rows[i]["progress"] = u.progress[id]
		}
		reply(w, 0, object{"count": len(rows), "list": rows})
		return
	case WatchClear:
		if len(form) != 1 {
			break
		}
		u.later = nil
		reply(w, 0, nil)
		return
	case FavoriteFolders, FavoriteVideos, FolderAdd, FolderEdit, FolderDelete, FavoriteMove, FavoriteCopy, FavoriteRemove, FavoriteClean:
		u.favorites(w, path, q, form)
		return
	case WatchAdd, WatchDelete, FavoriteDeal:
		if path == WatchDelete && len(form) == 2 && form.Get("viewed") == "true" {
			u.later = slices.DeleteFunc(u.later, func(id int) bool { return u.progress[id] > 0 })
			reply(w, 0, nil)
			return
		}
		list, id, add := &u.later, number(form.Get("aid")), path == WatchAdd
		if path == FavoriteDeal {
			id, add = number(form.Get("rid")), form.Has("add_media_ids")
			key := "del_media_ids"
			if add {
				key = "add_media_ids"
			}
			f := u.folder(number(form.Get(key)))
			if len(form) != 4 || form.Get("type") != "2" || f == nil {
				break
			}
			list = &f.items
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
