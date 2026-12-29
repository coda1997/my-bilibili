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

type syntheticLiveRoom struct {
	roomID, shortID, uid int64
	title, uname         string
	area, parentArea     string
	online, attention    int64
	status               int
	encrypted, locked    bool
	coverIndex           int
	faceIndex            int
	liveTime             string
	description          string
}

func syntheticLiveRooms() []syntheticLiveRoom {
	rooms := []syntheticLiveRoom{
		{
			roomID: 23058, shortID: 3, uid: ownerID + 1,
			title: "哔哩哔哩音悦台 · 离线直播", uname: "3号直播间",
			area: "唱见电台", parentArea: "电台", online: 84200, attention: 225431,
			status: 1, coverIndex: 1, faceIndex: 1, liveTime: "2026-12-29 10:00:00",
			description: "<p>欢迎来到离线合成直播间，支持多清晰度与多线路切换。</p>",
		},
		{
			roomID: 10090, shortID: 0, uid: ownerID + 2,
			title: "离线主播休息中", uname: "休息主播",
			area: "主机游戏", parentArea: "单机游戏", online: 0, attention: 12000,
			status: 0, coverIndex: 2, faceIndex: 2, liveTime: "0000-00-00 00:00:00",
			description: "今晚八点准时开播。",
		},
		{
			roomID: 10091, shortID: 0, uid: ownerID + 3,
			title: "离线轮播精选", uname: "轮播频道",
			area: "视频聊天", parentArea: "娱乐", online: 1200, attention: 54000,
			status: 2, coverIndex: 3, faceIndex: 3, liveTime: "0000-00-00 00:00:00",
			description: "精彩录播轮播中。",
		},
		{
			roomID: 10092, shortID: 0, uid: ownerID + 4,
			title: "加密测试直播间", uname: "加密主播",
			area: "科技·科学", parentArea: "知识", online: 50, attention: 100,
			status: 1, encrypted: true, coverIndex: 4, faceIndex: 4, liveTime: "2026-12-29 11:00:00",
		},
	}
	areas := [][2]string{
		{"网游", "英雄联盟"}, {"单机游戏", "怀旧游戏"}, {"虚拟主播", "虚拟Singer"},
		{"知识", "编程开发"}, {"生活", "生活杂谈"}, {"电台", "音乐台"},
	}
	for i := 1; i <= 12; i++ {
		pair := areas[(i-1)%len(areas)]
		rooms = append(rooms, syntheticLiveRoom{
			roomID:      int64(10000 + i),
			uid:         int64(ownerID + 10 + i),
			title:       fmt.Sprintf("离线直播间 %d · %s", i, pair[1]),
			uname:       fmt.Sprintf("离线主播 %d", i),
			parentArea:  pair[0],
			area:        pair[1],
			online:      int64(15000 - i*900),
			attention:   int64(5000 + i*300),
			status:      1,
			coverIndex:  i,
			faceIndex:   (i-1)%archives + 1,
			liveTime:    fmt.Sprintf("2026-12-29 %02d:00:00", 8+i%12),
			description: fmt.Sprintf("离线直播间 %d 的直播公告。", i),
		})
	}
	return rooms
}

func (s *Server) findLiveRoom(queryID int64) (syntheticLiveRoom, bool) {
	for _, room := range syntheticLiveRooms() {
		if room.roomID == queryID || room.shortID > 0 && room.shortID == queryID {
			s.mu.Lock()
			if override, ok := s.liveStatus[room.roomID]; ok {
				room.status = override
			}
			s.mu.Unlock()
			return room, true
		}
	}
	return syntheticLiveRoom{}, false
}

func liveCover(index int) string {
	return fmt.Sprintf("https://i1.hdslb.com/bfs/live/new_room_cover/%d.jpg", index)
}

func liveFace(index int) string {
	return fmt.Sprintf("https://i1.hdslb.com/bfs/face/%d.jpg", index)
}

func searchLiveRooms(q url.Values) []object {
	order := q.Get("order")
	if len(q) < 3 || len(q) > 4 || order != "" && order != "online" && order != "live_time" {
		return nil
	}
	if len(q) == 4 && !q.Has("order") {
		return nil
	}
	keyword := strings.ToLower(strings.TrimSpace(q.Get("keyword")))
	rows := []object{}
	for _, room := range syntheticLiveRooms() {
		if room.encrypted {
			continue
		}
		if keyword != "" && keyword != "live" && keyword != "离线" &&
			!strings.Contains(strings.ToLower(room.title), keyword) &&
			!strings.Contains(strings.ToLower(room.uname), keyword) &&
			!strings.Contains(strings.ToLower(room.area), keyword) {
			continue
		}
		rows = append(rows, object{
			"type":        "live_room",
			"roomid":      room.roomID,
			"short_id":    room.shortID,
			"uid":         room.uid,
			"uname":       room.uname,
			"title":       fmt.Sprintf(`<em class="keyword">%s</em>`, room.title),
			"user_cover":  liveCover(room.coverIndex),
			"uface":       liveFace(room.faceIndex),
			"online":      room.online,
			"live_status": room.status,
			"live_time":   room.liveTime,
			"cate_name":   room.area,
		})
	}
	switch order {
	case "online":
		slices.SortStableFunc(rows, func(a, b object) int { return cmp.Compare(b["online"].(int64), a["online"].(int64)) })
	case "live_time":
		slices.SortStableFunc(rows, func(a, b object) int { return cmp.Compare(b["live_time"].(string), a["live_time"].(string)) })
	}
	return rows
}

func (s *Server) serveLive(w http.ResponseWriter, path string, q url.Values, u *user) {
	switch path {
	case LiveRecommend:
		if len(q) != 1 || q.Get("platform") != "web" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		list := make([]object, 0, 13)
		for _, room := range syntheticLiveRooms() {
			if room.status != 1 || room.encrypted {
				continue
			}
			s.mu.Lock()
			if override, ok := s.liveStatus[room.roomID]; ok {
				room.status = override
			}
			s.mu.Unlock()
			if room.status != 1 {
				continue
			}
			list = append(list, object{
				"roomid":              room.roomID,
				"uid":                 room.uid,
				"title":               room.title,
				"uname":               room.uname,
				"face":                liveFace(room.faceIndex),
				"cover":               liveCover(room.coverIndex),
				"online":              room.online,
				"area_v2_name":        room.area,
				"area_v2_parent_name": room.parentArea,
				"is_ad":               false,
				"watched_show": object{
					"switch":     true,
					"num":        room.online,
					"text_small": fmt.Sprintf("%d", room.online),
				},
			})
		}
		reply(w, 0, object{"recommend_room_list": list, "top_room_id": 0})
	case LiveFollowing:
		if u == nil {
			reply(w, -101, nil)
			return
		}
		page := number(q.Get("page"))
		if len(q) != 4 || page == 0 || page > 50 || q.Get("page_size") != "10" || q.Get("ignoreRecord") != "1" || q.Get("hit_ab") != "true" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		all := make([]syntheticLiveRoom, 0, 14)
		for _, room := range syntheticLiveRooms() {
			if room.encrypted {
				continue
			}
			s.mu.Lock()
			if override, ok := s.liveStatus[room.roomID]; ok {
				room.status = override
			}
			s.mu.Unlock()
			all = append(all, room)
		}
		liveCount := 0
		for _, room := range all {
			if room.status == 1 {
				liveCount++
			}
		}
		const followPageSize = 10
		totalPages := (len(all) + followPageSize - 1) / followPageSize
		start := min((page-1)*followPageSize, len(all))
		slice := all[start:min(start+followPageSize, len(all))]
		rows := make([]object, 0, len(slice))
		for _, room := range slice {
			rows = append(rows, object{
				"roomid":       room.roomID,
				"uid":          room.uid,
				"uname":        room.uname,
				"title":        room.title,
				"face":         liveFace(room.faceIndex),
				"room_cover":   liveCover(room.coverIndex),
				"live_status":  room.status,
				"area_name_v2": room.area,
				"text_small":   fmt.Sprintf("%d", room.online),
			})
		}
		reply(w, 0, object{
			"pageSize":   followPageSize,
			"totalPage":  totalPages,
			"live_count": liveCount,
			"count":      len(all),
			"list":       rows,
		})
	case LiveRoomInfo:
		id, err := strconv.ParseInt(q.Get("room_id"), 10, 64)
		if len(q) != 1 || err != nil || id <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		room, ok := s.findLiveRoom(id)
		if !ok {
			reply(w, 1, nil)
			return
		}
		reply(w, 0, object{
			"uid":              room.uid,
			"room_id":          room.roomID,
			"short_id":         room.shortID,
			"attention":        room.attention,
			"online":           room.online,
			"is_portrait":      false,
			"description":      room.description,
			"live_status":      room.status,
			"parent_area_name": room.parentArea,
			"area_name":        room.area,
			"title":            room.title,
			"user_cover":       liveCover(room.coverIndex),
			"keyframe":         liveCover(room.coverIndex),
			"live_time":        room.liveTime,
		})
	case LiveAnchorInfo:
		id, err := strconv.ParseInt(q.Get("roomid"), 10, 64)
		if len(q) != 1 || err != nil || id <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		room, ok := s.findLiveRoom(id)
		if !ok {
			reply(w, 0, object{"info": object{"uid": 0, "uname": "", "face": ""}})
			return
		}
		reply(w, 0, object{
			"info": object{
				"uid":   room.uid,
				"uname": room.uname,
				"face":  liveFace(room.faceIndex),
			},
		})
	case LivePlayInfo:
		id, err := strconv.ParseInt(q.Get("room_id"), 10, 64)
		qn, qErr := strconv.ParseInt(q.Get("qn"), 10, 31)
		if len(q) != 9 || err != nil || id <= 0 || qErr != nil || qn <= 0 ||
			q.Get("protocol") != "0,1" || q.Get("format") != "0,1,2" || q.Get("codec") != "0,1" ||
			q.Get("platform") != "web" || q.Get("ptype") != "8" || q.Get("dolby") != "5" || q.Get("panorama") != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		room, ok := s.findLiveRoom(id)
		if !ok {
			reply(w, 60004, nil)
			return
		}
		acceptQn := []int64{400, 150, 80}
		if u != nil {
			acceptQn = []int64{10000, 400, 150, 80}
		}
		currentQn := acceptQn[0]
		for _, candidate := range acceptQn {
			if candidate == qn {
				currentQn = candidate
				break
			}
		}
		if !slices.Contains(acceptQn, qn) && qn < acceptQn[len(acceptQn)-1] {
			currentQn = acceptQn[len(acceptQn)-1]
		}
		data := object{
			"room_id":      room.roomID,
			"short_id":     room.shortID,
			"uid":          room.uid,
			"is_hidden":    false,
			"is_locked":    room.locked,
			"is_portrait":  false,
			"live_status":  room.status,
			"encrypted":    room.encrypted,
			"pwd_verified": !room.encrypted,
		}
		if room.status == 1 && !room.encrypted && !room.locked {
			data["playurl_info"] = object{
				"playurl": object{
					"cid": room.roomID,
					"g_qn_desc": []object{
						{"qn": 10000, "desc": "原画"},
						{"qn": 400, "desc": "蓝光"},
						{"qn": 150, "desc": "高清"},
						{"qn": 80, "desc": "流畅"},
					},
					"stream": []object{
						{
							"protocol_name": "http_hls",
							"format": []object{
								{
									"format_name": "fmp4",
									"codec": []object{
										{
											"codec_name": "avc",
											"current_qn": currentQn,
											"accept_qn":  acceptQn,
											"base_url":   fmt.Sprintf("/live-stream/%d_%d/index.m3u8?", room.roomID, currentQn),
											"url_info": []object{
												{"host": "https://media.invalid", "extra": "line=hls1&qn=" + strconv.FormatInt(currentQn, 10), "stream_ttl": 300},
												{"host": "https://backup.media.invalid", "extra": "line=hls2&qn=" + strconv.FormatInt(currentQn, 10), "stream_ttl": 300},
											},
										},
									},
								},
							},
						},
						{
							"protocol_name": "http_stream",
							"format": []object{
								{
									"format_name": "flv",
									"codec": []object{
										{
											"codec_name": "avc",
											"current_qn": currentQn,
											"accept_qn":  acceptQn,
											"base_url":   fmt.Sprintf("/live-stream/%d_%d.flv?", room.roomID, currentQn),
											"url_info": []object{
												{"host": "https://media.invalid", "extra": "line=flv1&qn=" + strconv.FormatInt(currentQn, 10), "stream_ttl": 300},
											},
										},
									},
								},
							},
						},
					},
				},
			}
		}
		reply(w, 0, data)
	}
}
