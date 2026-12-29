package fakebili

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func search(w http.ResponseWriter, q url.Values) {
	page := number(q.Get("page"))
	if page == 0 || page > 50 || strings.TrimSpace(q.Get("keyword")) == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var rows []object
	switch q.Get("search_type") {
	case "video":
		rows = searchVideos(q)
	case "bili_user":
		rows = searchCreators(q)
	case "live_room":
		rows = searchLiveRooms(q)
	}
	if rows == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	start := min((page-1)*pageSize, len(rows))
	reply(w, 0, object{"page": page, "numPages": (len(rows) + pageSize - 1) / pageSize,
		"numResults": len(rows), "result": rows[start:min(start+pageSize, len(rows))]})
}

func searchVideos(q url.Values) []object {
	categories := []int{1, 3, 129, 4, 36, 188, 234, 223, 160, 211, 119, 5, 181, 13, 167, 217, 155, 177, 23, 11}
	duration, category := number(q.Get("duration")), number(q.Get("tids"))
	field, ok := map[string]string{"totalrank": "", "click": "play", "pubdate": "pubdate", "dm": "video_review", "stow": "favorites"}[q.Get("order")]
	if !ok || len(q) != 6 || strconv.Itoa(duration) != q.Get("duration") || duration > 4 ||
		strconv.Itoa(category) != q.Get("tids") || category != 0 && !slices.Contains(categories, category) {
		return nil
	}
	rows := []object{}
	for i := 1; i <= archives; i++ {
		bucket, tid := (i-1)%4+1, categories[(i-1)%len(categories)]
		if duration != 0 && duration != bucket || category != 0 && category != tid {
			continue
		}
		rows = append(rows, object{
			"type": "video", "bvid": bvid(i), "aid": i, "mid": ownerID, "author": creator,
			"title":    fmt.Sprintf(`<em class="keyword">Offline</em> %d`, i),
			"duration": [...]string{"01:00", "10:00", "30:00", "60:00"}[bucket-1], "tid": tid,
			"play": i * 1000, "pubdate": 1700000000 + i*7%23, "video_review": i * 3 % 23, "favorites": i * 5 % 23,
		})
	}
	if field != "" {
		slices.SortStableFunc(rows, func(a, b object) int { return cmp.Compare(b[field].(int), a[field].(int)) })
	}
	return rows
}

func searchCreators(q url.Values) []object {
	order, direction := q.Get("order"), q.Get("order_sort")
	if len(q) != 5 || order != "0" && order != "fans" && order != "level" ||
		direction != "0" && (direction != "1" || order == "0") {
		return nil
	}
	rows := []object{}
	for i := 1; i <= archives; i++ {
		profile := studioAt(i)
		if !strings.Contains(strings.ToLower(profile.name), strings.ToLower(strings.TrimSpace(q.Get("keyword")))) {
			continue
		}
		row := object{"type": "bili_user", "mid": ownerID + i, "uname": profile.name, "usign": profile.sign,
			"upic": profile.face, "fans": profile.fans, "videos": profile.videos, "level": i % 7}
		if i == 1 {
			row["official_verify"] = object{"type": 1, "desc": "认证工作室"}
		}
		rows = append(rows, row)
	}
	if order != "0" {
		slices.SortStableFunc(rows, func(a, b object) int {
			if direction == "1" {
				a, b = b, a
			}
			return cmp.Compare(b[order].(int), a[order].(int))
		})
	}
	return rows
}
