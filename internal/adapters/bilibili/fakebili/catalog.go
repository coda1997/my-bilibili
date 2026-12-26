package fakebili

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

//go:embed testdata/detail.json
var detail []byte

// DmWebViewReply: enabled, one segment, one comment.
const view = "\x08\x00\x22\x05\x08\x90\x1c\x10\x01\x40\x01"

// DmSegMobileReply: one white scrolling comment at 1000 ms.
const segment = "\x0a\x16\x08\x01\x10\xe8\x07\x18\x01\x20\x19\x28\xff\xff\xff\x07\x3a\x06离线"

const (
	archives = 22
	pageSize = 20
	creator  = "Fixture Studio"
	ownerID  = 9000000000000001
)

func bvid(id int) string  { return fmt.Sprintf("BV%010d", id) }
func title(id int) string { return fmt.Sprintf("Offline %d", id) }

func number(value string) int {
	n, err := strconv.ParseUint(value, 10, 31)
	if err != nil {
		return 0
	}
	return int(n)
}

func archiveID(value string) int {
	id := number(strings.TrimPrefix(value, "BV"))
	if id < 1 || id > archives || value != bvid(id) {
		return 0
	}
	return id
}

func owner() object { return object{"mid": ownerID, "name": creator} }

func summary(id int) object {
	return object{
		"aid": id, "bvid": bvid(id), "title": title(id), "owner": owner(), "duration": 60,
		"cid": id*100 + 1, "stat": object{"view": 1234, "danmaku": 1},
	}
}

func catalog(w http.ResponseWriter, path string, q url.Values, signed bool) {
	id := archiveID(q.Get("bvid"))
	switch path {
	case Recommendations:
		size := number(q.Get("ps"))
		index, err := strconv.ParseUint(q.Get("fresh_idx"), 10, 64)
		if len(q) != 5 || err != nil || index == 0 || q.Get("fresh_idx") != q.Get("fresh_idx_1h") ||
			q.Get("version") != "1" || q.Get("fresh_type") != "4" || size < 1 || size > 18 {
			break
		}
		rows := make([]object, size)
		for i := range rows {
			rows[i] = summary((int((index-1)%archives)*size+i)%archives + 1)
			rows[i]["goto"] = "av"
		}
		reply(w, 0, object{"item": rows})
		return
	case Search:
		page := number(q.Get("page"))
		if len(q) != 4 || q.Get("search_type") != "video" || q.Get("order") != "totalrank" ||
			page == 0 || strings.TrimSpace(q.Get("keyword")) == "" {
			break
		}
		rows := []object{}
		for i := (page-1)*pageSize + 1; i <= min(page*pageSize, archives); i++ {
			rows = append(rows, object{
				"type": "video", "bvid": bvid(i), "aid": i, "mid": ownerID, "author": creator,
				"title": fmt.Sprintf(`<em class="keyword">Offline</em> %d`, i), "duration": "01:00",
			})
		}
		reply(w, 0, object{"page": page, "numPages": 2, "numResults": archives, "result": rows})
		return
	case Detail:
		if q.Has("aid") {
			id = number(q.Get("aid"))
		}
		if len(q) != 1 || id == 0 || id > archives {
			break
		}
		var data object
		if err := json.Unmarshal(detail, &data); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		pages, ok := data["pages"].([]any)
		if !ok || len(pages) != 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		data["aid"], data["bvid"], data["title"], data["cid"] = id, bvid(id), title(id), id*100+1
		for i, raw := range pages {
			page, ok := raw.(object)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			page["cid"] = id*100 + i + 1
		}
		reply(w, 0, data)
		return
	case PlayURL:
		part := number(q.Get("cid")) - id*100
		_, err := strconv.ParseUint(q.Get("qn"), 10, 31)
		if len(q) != 5 || id == 0 || part < 1 || part > 2 || err != nil || q.Get("fnver") != "0" || q.Get("fnval") != "16" {
			break
		}
		video := object{
			"id": 64, "codecid": 7, "codecs": "avc1.64001f", "mimeType": "video/mp4",
			"width": 1280, "height": 720, "bandwidth": 400000,
			"baseUrl": fmt.Sprintf("https://media.invalid/part-%d.mp4", part),
		}
		reply(w, 0, object{"quality": 64, "accept_quality": []int{64}, "accept_description": []string{"720P"},
			"dash": object{"duration": 30, "video": []object{video}, "audio": nil}})
		return
	case DanmakuView, DanmakuSegment:
		cid := number(q.Get("oid"))
		if q.Get("type") != "1" || cid/100 < 1 || cid/100 > archives || cid%100 < 1 || cid%100 > 2 {
			break
		}
		body := view
		if path == DanmakuView {
			if !signed || len(q) != 2 {
				break
			}
		} else {
			if len(q) != 3 || q.Get("segment_index") != "1" {
				break
			}
			body = segment
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(body))
		return
	case Related:
		if id != 0 && len(q) == 1 {
			reply(w, 0, []object{summary(id%archives + 1)})
			return
		}
	case Comments:
		oid := number(q.Get("oid"))
		if oid > 0 && oid <= archives && len(q) == 5 && q.Get("type") == "1" && q.Get("pn") == "1" &&
			q.Get("ps") == "20" && q.Get("sort") == "2" {
			reply(w, 0, object{"replies": []object{{"oid": oid, "member": object{"uname": "Offline viewer"},
				"content": object{"message": "Blue signal"}}}})
			return
		}
	}
	w.WriteHeader(http.StatusBadRequest)
}
