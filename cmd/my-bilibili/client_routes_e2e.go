//go:build e2e

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"sync"

	"my-bilibili/internal/catalog"
)

// No fallback transport exists: every response below is original synthetic
// protocol data, including covers, with the actual adapters as consumers.
type syntheticClientRoutes struct {
	scene        string
	gate         <-chan struct{}
	cover        []byte
	avatars      [][]byte
	mu           sync.Mutex
	pageFailures int
	membership   map[[2]int]bool
}

func (s *syntheticClientRoutes) limit() int {
	if isRecommendationScene(s.scene) {
		return 2 * recommendationBatchCards
	}
	if s.scene == "browse" {
		return browseCards
	}
	return 3
}

func newSyntheticClientRoutes(scene string, gate <-chan struct{}) (*syntheticClientRoutes, error) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	for y := 0; y < 18; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(40 + x*4), G: uint8(80 + y*4), B: 160, A: 255})
		}
	}
	var data bytes.Buffer
	if png.Encode(&data, img) != nil {
		return nil, catalog.Unavailable
	}
	routes := &syntheticClientRoutes{scene: scene, gate: gate, cover: data.Bytes()}
	for _, background := range []color.RGBA{{255, 187, 72, 255}, {132, 215, 199, 255}, {239, 153, 188, 255}} {
		face := image.NewRGBA(image.Rect(0, 0, 96, 96))
		for y := -48; y < 48; y++ {
			for x := -48; x < 48; x++ {
				pixel := background
				eye := (x-16)*(x-16)+(y+7)*(y+7) <= 25 || (x+16)*(x+16)+(y+7)*(y+7) <= 25
				radius := x*x + y*y
				if eye || y > 10 && radius >= 18*18 && radius <= 23*23 {
					pixel = color.RGBA{44, 38, 62, 255}
				}
				face.SetRGBA(x+48, y+48, pixel)
			}
		}
		var avatar bytes.Buffer
		if png.Encode(&avatar, face) != nil {
			return nil, catalog.Unavailable
		}
		routes.avatars = append(routes.avatars, avatar.Bytes())
	}
	return routes, nil
}
func syntheticResponse(data []byte) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data))}
}
func syntheticJSON(value any) (*http.Response, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, catalog.InvalidResponse
	}
	return syntheticResponse(data), nil
}
func syntheticEnvelope(data any) (*http.Response, error) {
	return syntheticJSON(map[string]any{"code": 0, "data": data})
}

// The guest feed's anonymous identity is scoped to the feed request itself.
func (s *syntheticClientRoutes) matchesRecommendationAccount(req *http.Request) bool {
	switch s.scene {
	case "recommendations":
		return req.Header.Get("Cookie") == ""
	case signedInRecommendations:
		return req.Header.Get("Cookie") == syntheticClientCookie
	}
	return true
}

func (s *syntheticClientRoutes) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil || req.URL.Scheme != "https" {
		return nil, catalog.Invalid
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if req.Method == http.MethodPost {
		return s.syntheticSave(req)
	}
	if req.Method != http.MethodGet {
		return nil, catalog.Invalid
	}
	if req.URL.Host == "cover.example.test" {
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			return nil, catalog.Invalid
		}
		for number := 1; number <= s.limit(); number++ {
			if req.URL.Path == fmt.Sprintf("/%d.png", number) {
				return syntheticResponse(s.cover), nil
			}
		}
		return nil, catalog.Invalid
	}
	if req.URL.Host == "i0.hdslb.com" {
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || req.URL.RawQuery != "" {
			return nil, catalog.Invalid
		}
		for number := 1; number <= s.limit(); number++ {
			if req.URL.Path == fmt.Sprintf("/bfs/face/creator_%d.png@96w_96h_1c.jpg", number) {
				return syntheticResponse(s.avatars[(number-1)%len(s.avatars)]), nil
			}
			if req.URL.Path == fmt.Sprintf("/bfs/archive/synthetic_%d.png@320w_180h_1c.jpg", number) {
				return syntheticResponse(s.cover), nil
			}
		}
		return nil, catalog.Invalid
	}
	if req.URL.Host == "www.bilibili.com" && req.URL.Path == "/" {
		if s.scene == signedInRecommendations || req.Header.Get("Cookie") != "" {
			return nil, catalog.Invalid
		}
		r := syntheticResponse([]byte("original synthetic homepage"))
		r.Header.Add("Set-Cookie", "buvid3=SYNTHETIC_CLIENT_BROWSER; Domain=.bilibili.com; Path=/; Secure; Max-Age=3600")
		return r, nil
	}
	if req.URL.Host != "api.bilibili.com" {
		return nil, catalog.Unsupported
	}
	q := req.URL.Query()
	switch req.URL.Path {
	case "/x/web-interface/archive/relation":
		aid, err := strconv.Atoi(q.Get("aid"))
		if s.scene != signedInRecommendations || !s.matchesRecommendationAccount(req) || err != nil || aid < 1 || aid > s.limit() {
			return nil, catalog.Invalid
		}
		s.mu.Lock()
		favorite := s.containsVideo(11, aid) || s.containsVideo(12, aid)
		s.mu.Unlock()
		return syntheticEnvelope(map[string]any{"like": false, "coin": 0, "favorite": favorite})
	case "/x/v2/history/shadow":
		if (s.scene != signedInRecommendations && s.scene != "browse") || req.Header.Get("Cookie") != syntheticClientCookie || req.URL.RawQuery != "" {
			return nil, catalog.Invalid
		}
		return syntheticEnvelope(false)
	case "/x/polymer/web-dynamic/v1/feed/all", "/x/web-interface/history/cursor", "/x/v2/history/toview", "/x/v3/fav/folder/created/list-all", "/x/v3/fav/resource/list":
		browseHistory := s.scene == "browse" && req.URL.Path == "/x/web-interface/history/cursor"
		if (s.scene != signedInRecommendations && !browseHistory) || req.Header.Get("Cookie") != syntheticClientCookie {
			return nil, catalog.Invalid
		}
		return s.syntheticLibrary(req)
	case "/x/frontend/finger/spi":
		if s.scene != "recommendations" || req.Header.Get("Cookie") != "" {
			return nil, catalog.Invalid
		}
		return syntheticEnvelope(map[string]any{"b_3": "SYNTHETIC_GUEST_RECOMMENDATIONS", "b_4": "SYNTHETIC_UNUSED"})
	case "/x/web-interface/wbi/index/top/feed/rcmd":
		wantCookie := "buvid3=SYNTHETIC_GUEST_RECOMMENDATIONS"
		if s.scene == signedInRecommendations {
			wantCookie = syntheticClientCookie
		}
		if !isRecommendationScene(s.scene) || req.Header.Get("Cookie") != wantCookie || q.Get("ps") != "12" || q.Get("fresh_idx") != q.Get("fresh_idx_1h") {
			return nil, catalog.Invalid
		}
		index, err := strconv.ParseUint(q.Get("fresh_idx"), 10, 64)
		if err != nil || index == 0 {
			return nil, catalog.Invalid
		}
		first := 1
		if index > 1 {
			first += recommendationBatchCards
		}
		rows := []any{}
		for n := first; n < first+recommendationBatchCards; n++ {
			owner := map[string]any{"name": "测试 UP 主", "face": syntheticAvatar(n)}
			rows = append(rows, map[string]any{"goto": "av", "bvid": syntheticBV(n), "title": fmt.Sprintf("原创推荐视频 %02d", n), "owner": owner, "duration": 30, "pic": fmt.Sprintf("http://i0.hdslb.com/bfs/archive/synthetic_%d.png", n)})
		}
		return syntheticEnvelope(map[string]any{"item": rows})
	case "/x/web-interface/nav":
		if !s.matchesRecommendationAccount(req) {
			return nil, catalog.Invalid
		}
		if s.scene == "recommendations" {
			return syntheticJSON(map[string]any{"code": -101, "data": map[string]any{"isLogin": false, "wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}}})
		}
		return syntheticEnvelope(map[string]any{"isLogin": true, "mid": 42, "uname": "风铃", "face": syntheticAvatar(2), "wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}})
	case "/x/web-interface/wbi/search/type":
		query, page := q.Get("keyword"), q.Get("page")
		if query == "hold" && s.scene == "close-held" {
			<-s.gate
			return nil, catalog.Canceled
		}
		if query == "空结果" && page == "1" {
			return syntheticEnvelope(map[string]any{"page": 1, "numPages": 0, "numResults": 0, "result": []any{}})
		}
		if query != "测试视频" || page != "1" && page != "2" {
			return nil, catalog.Invalid
		}
		if s.scene == "search" && page == "2" {
			s.mu.Lock()
			// Exhaust one automatic read retry so the native scene still tests manual recovery.
			fail := s.pageFailures < 2
			s.pageFailures++
			s.mu.Unlock()
			if fail {
				r := syntheticResponse(nil)
				r.StatusCode = 503
				return r, nil
			}
		}
		first := 1
		if page == "2" {
			first = 2
		}
		rows := []any{}
		for n := first; n < first+2; n++ {
			rows = append(rows, map[string]any{"type": "video", "bvid": syntheticBV(n), "title": "原创测试视频" + strconv.Itoa(n), "author": "测试作者", "upic": syntheticAvatar(n), "duration": "00:30", "pic": "https://cover.example.test/" + strconv.Itoa(n) + ".png"})
		}
		return syntheticEnvelope(map[string]any{"page": first, "numPages": 2, "numResults": 3, "result": rows})
	case "/x/web-interface/archive/related":
		if req.Header.Get("Cookie") != "" {
			return nil, catalog.Invalid
		}
		rows := []any{}
		for n := 1; n <= min(s.limit(), 10); n++ {
			if q.Get("bvid") == syntheticBV(n) {
				continue
			}
			rows = append(rows, map[string]any{
				"bvid": syntheticBV(n), "title": fmt.Sprintf("原创测试视频 %02d", n),
				"owner": map[string]any{"name": "测试 UP 主"}, "duration": 30,
				"pic": fmt.Sprintf("https://i0.hdslb.com/bfs/archive/synthetic_%d.png", n),
			})
		}
		return syntheticEnvelope(rows)
	case "/x/v2/reply":
		if !s.matchesRecommendationAccount(req) {
			return nil, catalog.Invalid
		}
		oid, err := strconv.Atoi(q.Get("oid"))
		if err != nil {
			return nil, catalog.Invalid
		}
		reply := map[string]any{
			"oid": oid, "rpid": 1, "member": map[string]any{"uname": "风铃", "avatar": syntheticAvatar(2)},
			"content": map[string]any{"message": "好喜欢这一段的配乐！"},
		}
		return syntheticEnvelope(map[string]any{"replies": []any{reply}})
	case "/x/web-interface/view":
		if !s.matchesRecommendationAccount(req) {
			return nil, catalog.Invalid
		}
		n := 0
		for i := 1; i <= s.limit(); i++ {
			if q.Get("bvid") == syntheticBV(i) || q.Get("aid") == strconv.Itoa(i) {
				n = i
			}
		}
		if n == 0 {
			return nil, catalog.Invalid
		}
		duration := 30
		if s.scene == "segments" {
			duration = 720
		}
		pages := []any{map[string]any{"cid": n*100 + 1, "page": 1, "part": "第一部分", "duration": duration}}
		if n != browseCards {
			pages = append(pages, map[string]any{"cid": n*100 + 2, "page": 2, "part": "第二部分", "duration": duration})
		}
		picture := "https://cover.example.test/" + strconv.Itoa(n) + ".png"
		return syntheticEnvelope(map[string]any{"bvid": syntheticBV(n), "aid": n, "cid": n*100 + 1, "title": "原创测试视频" + strconv.Itoa(n), "owner": map[string]any{"name": "测试作者", "face": syntheticAvatar(n)}, "desc": "中文弹幕与续播验证", "pic": picture,
			"rights": map[string]any{"movie": 0, "pay": 0, "ugc_pay": 0, "is_stein_gate": 0, "ugc_pay_preview": 0, "arc_pay": 0}, "is_chargeable_season": false, "is_upower_exclusive": false, "is_upower_preview": false,
			"pages": pages})
	case "/x/player/wbi/playurl":
		if !s.matchesRecommendationAccount(req) {
			return nil, catalog.Invalid
		}
		cid, _ := strconv.Atoi(q.Get("cid"))
		if _, ok := syntheticPart(q.Get("cid"), s.limit()); !ok || q.Get("bvid") != syntheticBV(cid/100) ||
			q.Get("qn") != "64" && q.Get("qn") != "80" || q.Get("fnval") != "16" || q.Get("fnver") != "0" {
			return nil, catalog.Invalid
		}
		video := func(id, w, h, bandwidth int) map[string]any {
			return map[string]any{"id": id, "width": w, "height": h, "bandwidth": bandwidth, "codecid": 7, "codecs": "avc1.640028", "mimeType": "video/mp4", "baseUrl": "https://video.example.test/quality-" + strconv.Itoa(id) + ".m4s"}
		}
		return syntheticEnvelope(map[string]any{"quality": 80, "accept_quality": []int{80, 64}, "dash": map[string]any{"video": []any{video(80, 1920, 1080, 5000000), video(64, 1280, 720, 2000000)}, "audio": []any{map[string]any{"id": 30280, "bandwidth": 192000, "codecs": "mp4a.40.2", "mimeType": "audio/mp4", "baseUrl": "https://audio.example.test/original.m4s"}}}})
	case "/x/v2/dm/web/view":
		if _, ok := syntheticPart(q.Get("oid"), s.limit()); !ok {
			return nil, catalog.Invalid
		}
		return syntheticResponse([]byte{8, 0}), nil
	case "/x/v2/dm/web/seg.so":
		if _, ok := syntheticPart(q.Get("oid"), s.limit()); !ok {
			return nil, catalog.Invalid
		}
		index := q.Get("segment_index")
		if index != "1" && !(index == "2" && s.scene == "segments") {
			return nil, catalog.Invalid
		}
		return syntheticResponse(syntheticSegment(index == "2")), nil
	}
	return nil, catalog.Unsupported
}
func syntheticAvatar(n int) string {
	return fmt.Sprintf("http://i0.hdslb.com/bfs/face/creator_%d.png", n)
}
func syntheticBV(n int) string { return fmt.Sprintf("BV%010d", n) }
func syntheticSegment(second bool) []byte {
	times := []uint64{0, 1000, 4000, 5000, 18000}
	if second {
		times = []uint64{361000}
	}
	var data []byte
	for i, at := range times {
		id := uint64(i + 1)
		if second {
			id += 100
		}
		entry := binary.AppendUvarint([]byte{8}, id)
		entry = binary.AppendUvarint(append(entry, 16), at)
		entry = append(entry, 24, 1)
		entry = binary.AppendUvarint(append(entry, 40), 0xffffff)
		text := []byte("中文弹幕验证")
		entry = binary.AppendUvarint(append(entry, 58), uint64(len(text)))
		entry = append(entry, text...)
		data = binary.AppendUvarint(append(data, 10), uint64(len(entry)))
		data = append(data, entry...)
	}
	return data
}
