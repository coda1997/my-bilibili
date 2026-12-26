package fakebili

import (
	"fmt"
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

type studio struct {
	name, sign, face string
	fans, videos     int
}

func studioAt(index int) studio {
	if index == 0 {
		return studio{name: creator, sign: "离线投稿演示", fans: 123, videos: archives}
	}
	return studio{
		name: fmt.Sprintf("Offline Studio %02d", index), sign: "离线创作者",
		face: fmt.Sprintf("//i1.hdslb.com/bfs/face/%d.jpg", index), fans: index * 1000, videos: index,
	}
}

func (u *user) space(w http.ResponseWriter, path string, q, form url.Values) {
	raw := q.Get("mid")
	if path == ModifyRelation {
		raw = form.Get("fid")
	}
	mid, err := strconv.Atoi(raw)
	if err != nil || mid < ownerID || mid > ownerID+archives || strconv.Itoa(mid) != raw {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	index := mid - ownerID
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
		if len(form) != 4 || form.Get("re_src") != "11" || act != "1" && act != "2" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		u.followed[index] = act == "1"
		reply(w, 0, nil)
		return
	}
	if path != CreatorVideos && len(q) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	profile := studioAt(index)
	followed := u != nil && u.followed[index]
	switch path {
	case CreatorInfo:
		data := object{"mid": mid, "name": profile.name, "sign": profile.sign, "face": profile.face}
		if u != nil {
			data["is_followed"] = followed
		}
		reply(w, 0, data)
	case CreatorStats:
		fans := profile.fans
		if followed {
			fans++
		}
		reply(w, 0, object{"mid": mid, "following": 12, "follower": fans})
	case CreatorVideos:
		page := number(q.Get("pn"))
		if len(q) != 4 || page < 1 || page > 25 || q.Get("order") != "pubdate" || q.Get("ps") != "20" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rows := []object{}
		for i := (page-1)*pageSize + 1; i <= min(page*pageSize, profile.videos); i++ {
			rows = append(rows, object{"bvid": bvid(i), "mid": mid, "author": profile.name,
				"title": title(i), "length": "01:00", "play": 1234, "created": 1700000000 - i})
		}
		reply(w, 0, object{"page": object{"pn": page, "ps": pageSize, "count": profile.videos}, "list": object{"vlist": rows}})
	}
}
