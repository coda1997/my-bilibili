package fakebili

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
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
	if !u.paused {
		u.progress[aid] = progress
		u.history = slices.DeleteFunc(u.history, func(v visit) bool { return v.aid == aid })
		u.history = slices.Insert(u.history, 0, visit{aid: aid, page: page, progress: progress, at: int(time.Now().Unix())})
	}
	reply(w, 0, nil)
}

func (u *user) cloudHistory(w http.ResponseWriter, q url.Values) {
	if q.Get("type") != "archive" || q.Get("ps") != "20" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	start := 0
	if len(q) != 2 {
		i := slices.IndexFunc(u.history, func(v visit) bool { return v.aid == number(q.Get("max")) && v.at == number(q.Get("view_at")) })
		if len(q) != 5 || q.Get("business") != "archive" || i < 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		start = i + 1
	}
	end := min(start+pageSize, len(u.history))
	cursor := object{"max": 0, "view_at": 0}
	if end < len(u.history) {
		last := u.history[end-1]
		cursor = object{"max": last.aid, "view_at": last.at, "business": "archive"}
	}
	reply(w, 0, object{"list": visits(u.history[start:end]), "cursor": cursor})
}

func (u *user) historySearch(w http.ResponseWriter, q url.Values) {
	var matches []visit
	for _, v := range u.history {
		if strings.Contains(strings.ToLower(title(v.aid)), strings.ToLower(q.Get("keyword"))) {
			matches = append(matches, v)
		}
	}
	first := min((number(q.Get("pn"))-1)*pageSize, len(matches))
	reply(w, 0, object{"list": visits(matches[first:min(first+pageSize, len(matches))]), "page": object{"total": len(matches)}})
}

func visits(history []visit) []object {
	rows := []object{}
	for _, v := range history {
		part := []string{"Pink signal", "Blue signal"}[v.page-1]
		rows = append(rows, object{
			"history": object{"business": "archive", "oid": v.aid, "bvid": bvid(v.aid), "cid": v.aid*100 + v.page, "page": v.page, "part": part},
			"title":   title(v.aid), "author_name": creator, "author_mid": ownerID,
			"duration": 30, "view_at": v.at, "progress": v.progress,
		})
	}
	return rows
}
