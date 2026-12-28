package fakebili

import (
	"net/http"
	"net/url"
	"slices"
)

const (
	Relation = "/x/web-interface/archive/relation"
	Like     = "/x/web-interface/archive/like"
	Coin     = "/x/web-interface/coin/add"
	Triple   = "/x/web-interface/archive/like/triple"
)

type engagement struct {
	liked bool
	coins int
}

func (u *user) engage(w http.ResponseWriter, path string, q, form url.Values) {
	if u == nil {
		reply(w, -101, nil)
		return
	}
	id := number(form.Get("aid"))
	if path == Relation {
		if len(q) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		id = number(q.Get("aid"))
		if q.Has("bvid") {
			id = archiveID(q.Get("bvid"))
		}
	} else if form.Get("csrf") != u.csrf {
		reply(w, -111, nil)
		return
	}
	if id < 1 || id > archives {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	state := &u.engagement[id]
	favorite := slices.ContainsFunc(u.folders, func(f *folder) bool { return slices.Contains(f.items, id) })
	switch path {
	case Relation:
		reply(w, 0, object{"like": state.liked, "coin": state.coins, "favorite": favorite})
	case Like:
		value := form.Get("like")
		if len(form) != 3 || value != "1" && value != "2" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if state.liked == (value == "1") {
			if state.liked {
				reply(w, 65004, nil)
			} else {
				reply(w, 65006, nil)
			}
			return
		}
		state.liked = value == "1"
		reply(w, 0, nil)
	case Coin:
		count, like := number(form.Get("multiply")), form.Get("select_like")
		if len(form) != 4 || count < 1 || count > 2 || like != "0" && like != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if state.coins+count > 2 {
			reply(w, 34005, nil)
			return
		}
		state.coins += count
		state.liked = state.liked || like == "1"
		reply(w, 0, object{"like": state.liked})
	case Triple:
		if len(form) != 2 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if state.liked && state.coins == 2 && favorite {
			reply(w, 65008, nil)
			return
		}
		count := 2 - state.coins
		state.liked, state.coins = true, 2
		if !favorite {
			u.folders[0].items = slices.Insert(u.folders[0].items, 0, id)
		}
		reply(w, 0, object{"like": true, "coin": count > 0, "multiply": count, "fav": true})
	}
}
