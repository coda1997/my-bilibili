package fakebili

import (
	"net/http"
	"net/url"
	"strconv"
)

const (
	CreatorInfo    = "/x/space/wbi/acc/info"
	CreatorStats   = "/x/relation/stat"
	CreatorVideos  = "/x/space/wbi/arc/search"
	ModifyRelation = "/x/relation/modify"
)

func (u *user) space(w http.ResponseWriter, path string, q, form url.Values) {
	mid := strconv.FormatInt(ownerID, 10)
	if u != nil {
		u.mu.Lock()
		defer u.mu.Unlock()
	}
	if path == ModifyRelation {
		if u == nil {
			reply(w, -101, nil)
			return
		}
		if form.Get("csrf") != u.csrf {
			reply(w, -111, nil)
			return
		}
		act := form.Get("act")
		if len(form) != 4 || form.Get("fid") != mid || form.Get("re_src") != "11" || act != "1" && act != "2" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		u.followed = act == "1"
		reply(w, 0, nil)
		return
	}
	if q.Get("mid") != mid || path != CreatorVideos && len(q) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	followed := u != nil && u.followed
	switch path {
	case CreatorInfo:
		data := owner()
		data["sign"] = "离线投稿演示"
		if u != nil {
			data["is_followed"] = followed
		}
		reply(w, 0, data)
	case CreatorStats:
		fans := 123
		if followed {
			fans++
		}
		reply(w, 0, object{"mid": ownerID, "following": 12, "follower": fans})
	case CreatorVideos:
		page := number(q.Get("pn"))
		if len(q) != 4 || page < 1 || page > 25 || q.Get("order") != "pubdate" || q.Get("ps") != "20" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rows := []object{}
		for i := (page-1)*pageSize + 1; i <= min(page*pageSize, archives); i++ {
			rows = append(rows, object{"bvid": bvid(i), "mid": ownerID, "author": creator,
				"title": title(i), "length": "01:00", "play": 1234, "created": 1700000000 - i})
		}
		reply(w, 0, object{"page": object{"pn": page, "ps": pageSize, "count": archives}, "list": object{"vlist": rows}})
	}
}
