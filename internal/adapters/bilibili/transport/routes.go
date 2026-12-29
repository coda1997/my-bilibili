package transport

import (
	"my-bilibili/internal/catalog"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type requestSpec struct {
	path   string
	params url.Values
	needs  preparationNeed
	limit  int
}

func routeRequest(route Route, input url.Values, json bool) (requestSpec, error) {
	r := requestSpec{params: make(url.Values), limit: jsonLimit}
	if route < Nav || route > LivePlayInfo || json == (route == DanmakuView || route == DanmakuSegment) {
		return r, catalog.Invalid
	}
	for key, values := range input {
		if len(values) != 1 {
			return r, catalog.Invalid
		}
		r.params[key] = []string{values[0]}
	}
	var allowed []string
	constants := map[string]string{}
	valid := true
	switch route {
	case Nav, LibraryAccount:
		r.path = "/x/web-interface/nav"
	case CreatorInfo, CreatorStats, CreatorVideos:
		allowed = []string{"mid"}
		valid = decimal(r.params.Get("mid"), false, 63)
		switch route {
		case CreatorInfo:
			r.path, r.needs = "/x/space/wbi/acc/info", wbiPreparation
		case CreatorStats:
			r.path = "/x/relation/stat"
		case CreatorVideos:
			r.path, r.needs = "/x/space/wbi/arc/search", wbiPreparation
			allowed = append(allowed, "pn", "ps", "order")
			constants["ps"], constants["order"] = strconv.Itoa(catalog.CreatorPageSize), "pubdate"
			page, err := strconv.ParseUint(r.params.Get("pn"), 10, 8)
			valid = valid && err == nil && page > 0 && page <= catalog.CreatorMaxPages
		}
	case Search:
		r.path, r.needs = "/x/web-interface/wbi/search/type", wbiPreparation|browserPreparation
		allowed = []string{"keyword", "page", "search_type", "order", "duration", "tids", "order_sort"}
		valid = normalizeSearchParams(r.params)
	case Detail, Relation:
		r.path = "/x/web-interface/view"
		if route == Relation {
			r.path = "/x/web-interface/archive/relation"
		}
		allowed = []string{"bvid", "aid"}
		bv, aid := r.params.Get("bvid"), r.params.Get("aid")
		_, hasBV := r.params["bvid"]
		_, hasAV := r.params["aid"]
		valid = hasBV != hasAV && (hasBV && validBV(bv) || hasAV && decimal(aid, false, 63))
	case PlayURL:
		r.path, r.needs = "/x/player/wbi/playurl", wbiPreparation
		allowed = []string{"bvid", "cid", "fnver", "fnval", "qn"}
		constants["fnver"], constants["fnval"] = "0", "16"
		valid = validBV(r.params.Get("bvid")) && decimal(r.params.Get("cid"), false, 63) && decimal(r.params.Get("qn"), true, 31)
	case DanmakuView:
		r.path = "/x/v2/dm/web/view"
		allowed = []string{"type", "oid"}
		constants["type"] = "1"
		valid = decimal(r.params.Get("oid"), false, 63)
	case DanmakuSegment:
		r.path, r.limit = "/x/v2/dm/web/seg.so", segmentLimit
		allowed = []string{"type", "oid", "segment_index"}
		constants["type"] = "1"
		valid = decimal(r.params.Get("oid"), false, 63) && decimal(r.params.Get("segment_index"), false, 31)
	case Related:
		r.path = "/x/web-interface/archive/related"
		allowed = []string{"bvid"}
		valid = validBV(r.params.Get("bvid"))
	case Comments, CommentPage:
		r.path = "/x/v2/reply"
		allowed = []string{"oid", "type", "pn", "ps", "sort"}
		constants["type"], constants["ps"] = "1", strconv.Itoa(catalog.CommentPageSize)
		valid = decimal(r.params.Get("oid"), false, 63)
		if route == Comments {
			constants["pn"], constants["sort"] = "1", "2"
		} else {
			sort := r.params.Get("sort")
			valid = valid && decimal(r.params.Get("pn"), false, 31) && (sort == "0" || sort == "2")
		}
	case CommentReplies:
		r.path = "/x/v2/reply/reply"
		allowed = []string{"oid", "type", "root", "pn", "ps"}
		constants["type"], constants["ps"] = "1", strconv.Itoa(catalog.ReplyPageSize)
		valid = decimal(r.params.Get("oid"), false, 63) && decimal(r.params.Get("root"), false, 63) && decimal(r.params.Get("pn"), false, 31)
	case Following:
		r.path = "/x/polymer/web-dynamic/v1/feed/all"
		allowed = []string{"type", "offset"}
		constants["type"] = "video"
		if r.params.Has("offset") {
			valid = positiveUint64(r.params.Get("offset"))
		}
	case CloudHistory:
		r.path = "/x/web-interface/history/cursor"
		allowed = []string{"type", "ps", "max", "business", "view_at"}
		constants["type"], constants["ps"] = "archive", "20"
		if r.params.Has("max") || r.params.Has("view_at") || r.params.Has("business") {
			constants["business"] = "archive"
			valid = decimal(r.params.Get("max"), false, 63) && decimal(r.params.Get("view_at"), false, 63)
		}
	case HistoryShadow:
		r.path = "/x/v2/history/shadow"
	case HistorySearch:
		r.path = "/x/web-interface/history/search"
		allowed = []string{"keyword", "pn", "ps", "business"}
		constants["ps"], constants["business"] = "20", "archive"
		valid = queryValue(r.params.Get("keyword")) && decimal(r.params.Get("pn"), false, 31)
	case WatchLater:
		r.path, r.limit = "/x/v2/history/toview", 8<<20
	case FavoriteFolders:
		r.path = "/x/v3/fav/folder/created/list-all"
		allowed = []string{"up_mid", "rid", "type"}
		valid = decimal(r.params.Get("up_mid"), false, 63)
		if r.params.Has("rid") || r.params.Has("type") {
			valid = valid && decimal(r.params.Get("rid"), false, 63)
			constants["type"] = "2"
		}
	case FavoriteVideos:
		r.path = "/x/v3/fav/resource/list"
		allowed = []string{"media_id", "pn", "ps", "order", "platform", "keyword"}
		constants["ps"], constants["platform"] = "20", "web"
		if !r.params.Has("order") {
			r.params.Set("order", "mtime")
		}
		order := r.params.Get("order")
		valid = decimal(r.params.Get("media_id"), false, 63) && decimal(r.params.Get("pn"), false, 31) &&
			(order == "mtime" || order == "view" || order == "pubtime") && (!r.params.Has("keyword") || queryValue(r.params.Get("keyword")))
	case Recommendations:
		r.path, r.needs = "/x/web-interface/wbi/index/top/feed/rcmd", wbiPreparation
		allowed = []string{"fresh_type", "version", "ps", "fresh_idx", "fresh_idx_1h"}
		constants["fresh_type"], constants["version"] = "4", "1"
		ps, err := strconv.ParseUint(r.params.Get("ps"), 10, 8)
		valid = err == nil && decimal(r.params.Get("ps"), false, 8) && ps <= 18 &&
			positiveUint64(r.params.Get("fresh_idx")) && r.params.Get("fresh_idx_1h") == r.params.Get("fresh_idx")
	case LiveRecommend:
		r.path = "/xlive/web-interface/v1/webMain/getMoreRecList"
		allowed = []string{"platform"}
		constants["platform"] = "web"
	case LiveFollowing:
		r.path = "/xlive/web-ucenter/user/following"
		allowed = []string{"page", "page_size", "ignoreRecord", "hit_ab"}
		constants["page_size"], constants["ignoreRecord"], constants["hit_ab"] = "10", "1", "true"
		valid = decimal(r.params.Get("page"), false, 31)
	case LiveRoomInfo:
		r.path = "/room/v1/Room/get_info"
		allowed = []string{"room_id"}
		valid = decimal(r.params.Get("room_id"), false, 63)
	case LiveAnchorInfo:
		r.path = "/live_user/v1/UserInfo/get_anchor_in_room"
		allowed = []string{"roomid"}
		valid = decimal(r.params.Get("roomid"), false, 63)
	case LivePlayInfo:
		r.path = "/xlive/web-room/v2/index/getRoomPlayInfo"
		allowed = []string{"room_id", "protocol", "format", "codec", "qn", "platform", "ptype", "dolby", "panorama"}
		constants["protocol"], constants["format"], constants["codec"] = "0,1", "0,1,2", "0,1"
		constants["platform"], constants["ptype"], constants["dolby"], constants["panorama"] = "web", "8", "5", "1"
		valid = decimal(r.params.Get("room_id"), false, 63) && decimal(r.params.Get("qn"), false, 31)
	}
	if !valid {
		return r, catalog.Invalid
	}
	for key := range r.params {
		known := false
		for _, name := range allowed {
			if name == key {
				known = true
				break
			}
		}
		if !known {
			return r, catalog.Invalid
		}
	}
	for key, fixed := range constants {
		if values, ok := r.params[key]; ok && values[0] != fixed {
			return r, catalog.Invalid
		}
		r.params.Set(key, fixed)
	}
	return r, nil
}

func normalizeSearchParams(q url.Values) bool {
	if !queryValue(q.Get("keyword")) || !decimal(q.Get("page"), false, 31) {
		return false
	}
	if !q.Has("search_type") {
		q.Set("search_type", "video")
	}
	var options catalog.SearchOptions
	switch q.Get("search_type") {
	case "video":
		if q.Has("order_sort") {
			return false
		}
		if !q.Has("order") {
			q.Set("order", "totalrank")
		}
		if q.Get("order") != "totalrank" {
			options.Order = catalog.SearchOrder(q.Get("order"))
		}
		for key, dst := range map[string]*int{"duration": &options.Duration, "tids": &options.Category} {
			if q.Has(key) {
				value, err := strconv.Atoi(q.Get(key))
				if err != nil || strconv.Itoa(value) != q.Get(key) {
					return false
				}
				*dst = value
			}
		}
	case "bili_user":
		if q.Has("duration") || q.Has("tids") {
			return false
		}
		options.Creators = true
		if !q.Has("order") {
			q.Set("order", "0")
		}
		if q.Get("order") != "0" {
			options.Order = catalog.SearchOrder(q.Get("order"))
		}
		if !q.Has("order_sort") {
			q.Set("order_sort", "0")
		}
		if q.Get("order_sort") != "0" && q.Get("order_sort") != "1" {
			return false
		}
		options.Ascending = q.Get("order_sort") == "1"
	case "live_room":
		if q.Has("duration") || q.Has("tids") || q.Has("order_sort") {
			return false
		}
		options.Live = true
		if q.Has("order") {
			if q.Get("order") == "" {
				return false
			}
			options.Order = catalog.SearchOrder(q.Get("order"))
		}
		return options.Valid()
	default:
		return false
	}
	return q.Get("order") != "" && options.Valid()
}

func positiveUint64(value string) bool {
	if len(value) == 0 || len(value) > 20 {
		return false
	}
	for _, c := range []byte(value) {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && n > 0
}

func validBV(value string) bool {
	if len(value) != 12 || !strings.HasPrefix(value, "BV") {
		return false
	}
	for _, c := range []byte(value[2:]) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func decimal(value string, zero bool, bits int) bool {
	if len(value) == 0 || len(value) > 19 {
		return false
	}
	for _, c := range []byte(value) {
		if c < '0' || c > '9' {
			return false
		}
	}
	v, err := strconv.ParseUint(value, 10, bits)
	return err == nil && (zero || v > 0)
}
func queryValue(value string) bool {
	if len(value) == 0 || len(value) > 512 || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 || strings.TrimSpace(value) == "" {
		return false
	}
	for _, c := range value {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}
