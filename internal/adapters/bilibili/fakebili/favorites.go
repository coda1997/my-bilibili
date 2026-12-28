package fakebili

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const unavailableArchive = archives + 1

type folder struct {
	id, attr    int
	name, intro string
	items       []int
}

func (u *user) folder(id int) *folder {
	for _, f := range u.folders {
		if f.id == id {
			return f
		}
	}
	return nil
}

func (f *folder) info() object {
	return object{"id": f.id, "title": f.name, "intro": f.intro, "attr": f.attr, "media_count": len(f.items)}
}

func (u *user) favorites(w http.ResponseWriter, path string, q, form url.Values) {
	switch path {
	case FavoriteFolders:
		id := number(q.Get("rid"))
		if q.Get("up_mid") != strconv.Itoa(u.mid) || len(q) != 1 && (len(q) != 3 || q.Get("type") != "2" || id == 0 || id > archives) {
			break
		}
		var rows []object
		for _, f := range u.folders {
			row := f.info()
			if id != 0 {
				row["fav_state"] = 0
				if slices.Contains(f.items, id) {
					row["fav_state"] = 1
				}
			}
			rows = append(rows, row)
		}
		reply(w, 0, object{"count": len(rows), "list": rows})
		return
	case FavoriteVideos:
		f := u.folder(number(q.Get("media_id")))
		page := number(q.Get("pn"))
		if f == nil || page == 0 || q.Get("ps") != "20" || q.Get("platform") != "web" || len(q) != 5 && !(len(q) == 6 && q.Has("keyword")) {
			break
		}
		ids := slices.DeleteFunc(slices.Clone(f.items), func(id int) bool {
			return !strings.Contains(strings.ToLower(title(id)), strings.ToLower(q.Get("keyword")))
		})
		views := func(id int) int { return id*7%archives + 1000 }
		switch q.Get("order") {
		case "mtime":
		case "view":
			slices.SortStableFunc(ids, func(a, b int) int { return views(b) - views(a) })
		case "pubtime":
			slices.SortFunc(ids, func(a, b int) int { return b - a })
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		start := min(len(ids), (page-1)*pageSize)
		end := min(len(ids), start+pageSize)
		rows := []object{}
		for _, id := range ids[start:end] {
			if id == unavailableArchive {
				rows = append(rows, object{"type": 2, "id": id, "attr": 1})
				continue
			}
			rows = append(rows, object{"type": 2, "id": id, "bvid": bvid(id), "title": title(id),
				"upper": owner(), "duration": 60, "pubtime": CloudViewedAt + id, "cnt_info": object{"play": views(id)}})
		}
		reply(w, 0, object{"info": f.info(), "has_more": end < len(ids), "medias": rows})
		return
	case FolderAdd, FolderEdit:
		name, intro := form.Get("title"), form.Get("intro")
		if !form.Has("intro") || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 20 || utf8.RuneCountInString(intro) > 200 ||
			strings.ContainsFunc(name+intro, unicode.IsControl) || form.Get("privacy") != "0" && form.Get("privacy") != "1" {
			break
		}
		f := u.folder(number(form.Get("media_id")))
		if path == FolderEdit && (len(form) != 5 || f == nil || f == u.folders[0]) || path == FolderAdd && len(form) != 4 {
			break
		}
		if slices.ContainsFunc(u.folders, func(other *folder) bool { return other != f && other.name == name }) {
			reply(w, -400, nil)
			return
		}
		if path == FolderAdd {
			u.nextFolder += 10000
			f = &folder{id: u.nextFolder}
			u.folders = append(u.folders, f)
		}
		f.name, f.intro, f.attr = name, intro, number(form.Get("privacy"))
		reply(w, 0, f.info())
		return
	case FolderDelete:
		f := u.folder(number(form.Get("media_ids")))
		if len(form) != 2 || f == nil || f == u.folders[0] {
			break
		}
		u.folders = slices.DeleteFunc(u.folders, func(other *folder) bool { return other == f })
		reply(w, 0, nil)
		return
	case FavoriteClean:
		f := u.folder(number(form.Get("media_id")))
		if len(form) != 2 || f == nil {
			break
		}
		f.items = slices.DeleteFunc(f.items, func(id int) bool { return id == unavailableArchive })
		reply(w, 0, nil)
		return
	case FavoriteMove, FavoriteCopy, FavoriteRemove:
		if u.organize(path, form) {
			reply(w, 0, nil)
			return
		}
	}
	w.WriteHeader(http.StatusBadRequest)
}

func (u *user) organize(path string, form url.Values) bool {
	src := u.folder(number(form.Get("media_id")))
	var dst *folder
	if path != FavoriteRemove {
		src, dst = u.folder(number(form.Get("src_media_id"))), u.folder(number(form.Get("tar_media_id")))
		if len(form) != 5 || form.Get("mid") != strconv.Itoa(u.mid) || dst == nil || src == dst {
			return false
		}
	} else if len(form) != 3 {
		return false
	}
	if src == nil {
		return false
	}
	var ids []int
	for _, pair := range strings.Split(form.Get("resources"), ",") {
		raw, ok := strings.CutSuffix(pair, ":2")
		id := number(raw)
		if !ok || id == 0 || id > archives || !slices.Contains(src.items, id) || slices.Contains(ids, id) || len(ids) >= 100 {
			return false
		}
		ids = append(ids, id)
	}
	selected := func(id int) bool { return slices.Contains(ids, id) }
	if dst != nil {
		dst.items = append(ids, slices.DeleteFunc(dst.items, selected)...)
	}
	if path != FavoriteCopy {
		src.items = slices.DeleteFunc(src.items, selected)
	}
	return true
}
