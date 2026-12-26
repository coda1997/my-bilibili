package fakebili

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

type visit struct {
	aid, page, at int
	progress      uint64
}

func (u *user) reportHistory(w http.ResponseWriter, form url.Values) {
	if form.Get("csrf") != u.csrf {
		reply(w, -111, nil)
		return
	}
	aid := number(form.Get("aid"))
	page := number(form.Get("cid")) - aid*100
	progress, err := strconv.ParseUint(form.Get("progress"), 10, 63)
	if len(form) != 5 || form.Get("platform") != "web" || aid == 0 || aid > archives || page < 1 || page > 2 || err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	i := slices.IndexFunc(u.history, func(v visit) bool { return v.aid == aid })
	copy(u.history[1:i+1], u.history[:i])
	u.history[0] = visit{aid: aid, page: page, progress: progress, at: int(time.Now().Unix())}
	reply(w, 0, nil)
}

func (u *user) cloudHistory(w http.ResponseWriter, q url.Values) {
	if q.Get("type") != "archive" || q.Get("ps") != "20" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	start := 0
	if len(q) != 2 {
		last := u.history[pageSize-1]
		if len(q) != 5 || q.Get("business") != "archive" || number(q.Get("max")) != last.aid || number(q.Get("view_at")) != last.at {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		start = pageSize
	}
	end := min(start+pageSize, len(u.history))
	var rows []object
	for _, v := range u.history[start:end] {
		part := []string{"Pink signal", "Blue signal"}[v.page-1]
		rows = append(rows, object{
			"history": object{"business": "archive", "oid": v.aid, "bvid": bvid(v.aid), "cid": v.aid*100 + v.page, "page": v.page, "part": part},
			"title":   title(v.aid), "author_name": creator, "author_mid": ownerID,
			"duration": 30, "view_at": v.at, "progress": v.progress,
		})
	}
	cursor := object{"max": 0, "view_at": 0}
	if end < len(u.history) {
		last := u.history[end-1]
		cursor = object{"max": last.aid, "view_at": last.at, "business": "archive"}
	}
	reply(w, 0, object{"list": rows, "cursor": cursor})
}
