// Package fakebili serves synthetic Bilibili contracts over loopback for offline tests.
package fakebili

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Nav, library account lookup and WBI preparation share one wire endpoint.
const (
	Nav             = "/x/web-interface/nav"
	Fingerprint     = "/x/frontend/finger/spi"
	Browser         = "/"
	Generate        = "/x/passport-login/web/qrcode/generate"
	Poll            = "/x/passport-login/web/qrcode/poll"
	Recommendations = "/x/web-interface/wbi/index/top/feed/rcmd"
	Search          = "/x/web-interface/wbi/search/type"
	Detail          = "/x/web-interface/view"
	PlayURL         = "/x/player/wbi/playurl"
	DanmakuView     = "/x/v2/dm/web/view"
	DanmakuSegment  = "/x/v2/dm/web/seg.so"
	Related         = "/x/web-interface/archive/related"
	Comments        = "/x/v2/reply"
	CommentReplies  = Comments + "/reply"
	CommentLike     = Comments + "/action"
	CommentAdd      = Comments + "/add"
	Following       = "/x/polymer/web-dynamic/v1/feed/all"
	CloudHistory    = "/x/web-interface/history/cursor"
	HistorySearch   = "/x/web-interface/history/search"
	HistoryShadow   = "/x/v2/history/shadow"
	HistorySet      = HistoryShadow + "/set"
	HistoryDelete   = "/x/v2/history/delete"
	HistoryClear    = "/x/v2/history/clear"
	HistoryReport   = "/x/v2/history/report"
	WatchLater      = "/x/v2/history/toview"
	WatchAdd        = WatchLater + "/add"
	WatchDelete     = WatchLater + "/del"
	WatchClear      = WatchLater + "/clear"
	FavoriteFolders = "/x/v3/fav/folder/created/list-all"
	FavoriteVideos  = "/x/v3/fav/resource/list"
	FavoriteDeal    = "/x/v3/fav/resource/deal"
	FolderAdd       = "/x/v3/fav/folder/add"
	FolderEdit      = "/x/v3/fav/folder/edit"
	FolderDelete    = "/x/v3/fav/folder/del"
	FavoriteMove    = "/x/v3/fav/resource/move"
	FavoriteCopy    = "/x/v3/fav/resource/copy"
	FavoriteRemove  = "/x/v3/fav/resource/batch-del"
	FavoriteClean   = "/x/v3/fav/resource/clean"
	LiveRecommend   = "/xlive/web-interface/v1/webMain/getMoreRecList"
	LiveFollowing   = "/xlive/web-ucenter/user/following"
	LiveRoomInfo    = "/room/v1/Room/get_info"
	LiveAnchorInfo  = "/live_user/v1/UserInfo/get_anchor_in_room"
	LivePlayInfo    = "/xlive/web-room/v2/index/getRoomPlayInfo"
)

// Fault applies to requests entering a path until replaced with Fault{}.
// Started and Canceled are optional notifications; use buffered channels.
type Fault struct {
	Status, Code      int
	Malformed         bool
	Delay             time.Duration
	Started, Canceled chan<- struct{}
	Block             <-chan struct{}
}

type Server struct {
	http   *httptest.Server
	assets fs.FS
	stop   chan struct{}

	mu          sync.Mutex
	faults      map[string]Fault
	attempts    map[string]int
	accounts    map[string]*user
	comments    map[int][]*comment
	liveStatus  map[int64]int
	nextComment int
	next        int
}

// New takes the repository's internal/fixture/assets filesystem. Each QR
// challenge signs in a distinct synthetic account on its first poll.
func New(assets fs.FS) *Server {
	s := &Server{
		assets: assets, stop: make(chan struct{}), faults: make(map[string]Fault),
		attempts: make(map[string]int), accounts: make(map[string]*user),
		comments: make(map[int][]*comment), liveStatus: make(map[int64]int),
	}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func (s *Server) Close() {
	close(s.stop)
	s.http.Close()
}

func (s *Server) SetFault(path string, fault Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults[path] = fault
}

func (s *Server) SetLiveStatus(roomID int64, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveStatus[roomID] = status
}

func host(path string) string {
	if id, ok := strings.CutPrefix(path, "/bfs/face/"); ok {
		if n := number(strings.TrimSuffix(id, ".jpg@96w_96h_1c.jpg")); n > 0 && n <= archives && id == strconv.Itoa(n)+".jpg@96w_96h_1c.jpg" {
			return "i1.hdslb.com"
		}
	}
	if id, ok := strings.CutPrefix(path, "/bfs/live/new_room_cover/"); ok {
		if n := number(strings.TrimSuffix(id, ".jpg@320w_180h_1c.jpg")); n > 0 && n <= 100 && id == strconv.Itoa(n)+".jpg@320w_180h_1c.jpg" {
			return "i1.hdslb.com"
		}
	}
	switch path {
	case Browser:
		return "www.bilibili.com"
	case Generate, Poll:
		return "passport.bilibili.com"
	case LiveRecommend, LiveFollowing, LiveRoomInfo, LiveAnchorInfo, LivePlayInfo:
		return "api.live.bilibili.com"
	case "/part-1.mp4", "/part-2.mp4":
		return "media.invalid"
	default:
		if strings.HasPrefix(path, "/live-stream/") {
			return "media.invalid"
		}
		return "api.bilibili.com"
	}
}

// RoundTrip never delegates to the default transport or resolves the source host.
func (s *Server) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if u.Scheme != "https" || u.Host != host(u.Path) || u.User != nil || u.Opaque != "" || u.RawPath != "" ||
		req.Host != "" && req.Host != u.Host {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("fakebili: unexpected origin")
	}
	local := req.Clone(req.Context())
	local.Host = u.Host
	local.URL.Scheme, local.URL.Host = "http", s.http.Listener.Addr().String()
	return s.http.Client().Transport.RoundTrip(local)
}

type object = map[string]any

func reply(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(object{"code": code, "message": strconv.Itoa(code), "data": data})
}

func notify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (s *Server) intercepted(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	f := s.faults[r.URL.Path]
	s.mu.Unlock()
	notify(f.Started)
	var delay <-chan time.Time
	if f.Delay > 0 {
		timer := time.NewTimer(f.Delay)
		defer timer.Stop()
		delay = timer.C
	}
	for delay != nil || f.Block != nil {
		select {
		case <-r.Context().Done():
			notify(f.Canceled)
			return true
		case <-s.stop:
			return true
		case <-delay:
			delay = nil
		case <-f.Block:
			f.Block = nil
		}
	}
	switch {
	case f.Status != 0:
		w.WriteHeader(f.Status)
	case f.Code != 0:
		reply(w, f.Code, nil)
	case f.Malformed:
		_, _ = w.Write([]byte(`{"code":`))
	default:
		return false
	}
	return true
}

func validSignature(q url.Values) bool {
	// Independent known mixin for the two synthetic nav image names.
	const mixin = "1022a87ffdaf532cb45ee953dce8c96d"
	ts, err := strconv.ParseInt(q.Get("wts"), 10, 64)
	now := time.Now().Unix()
	if err != nil || ts < now-300 || ts > now+300 || strings.ContainsAny(q.Get("keyword"), "!'()*") {
		return false
	}
	got := q.Get("w_rid")
	q.Del("w_rid")
	sum := md5.Sum([]byte(strings.ReplaceAll(q.Encode(), "+", "%20") + mixin))
	q.Del("wts")
	return got == hex.EncodeToString(sum[:])
}

func single(values url.Values) bool {
	for _, v := range values {
		if len(v) != 1 || v[0] == "" {
			return false
		}
	}
	return true
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	method := http.MethodGet
	switch path {
	case FavoriteDeal, WatchAdd, WatchDelete, WatchClear, HistoryReport, Like, Coin, Triple, CommentLike, CommentAdd, ModifyRelation,
		HistorySet, HistoryDelete, HistoryClear, FolderAdd, FolderEdit, FolderDelete, FavoriteMove, FavoriteCopy, FavoriteRemove, FavoriteClean:
		method = http.MethodPost
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if r.Host != host(path) || r.Method != method || err != nil || !single(q) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if r.Host == "media.invalid" || r.Host == "i1.hdslb.com" {
		if len(q) != 0 || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !s.intercepted(w, r) {
			asset := path[1:]
			if r.Host == "i1.hdslb.com" {
				asset = "cover.png"
			}
			http.ServeFileFS(w, r, s.assets, asset)
		}
		return
	}
	expectedReferer := "https://www.bilibili.com/"
	if r.Host == "api.live.bilibili.com" {
		expectedReferer = "https://live.bilibili.com/"
	}
	if r.Referer() != expectedReferer || r.UserAgent() == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if path == Search || path == PlayURL || path == Recommendations || path == CreatorInfo || path == CreatorVideos {
		if !validSignature(q) {
			reply(w, -403, nil)
			return
		}
	}
	if method == http.MethodPost {
		if len(q) != 0 || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
			r.Header.Get("Origin") != "https://www.bilibili.com" || r.ParseForm() != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for key, values := range r.PostForm {
			if len(values) != 1 || values[0] == "" && !(key == "intro" && (path == FolderAdd || path == FolderEdit)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
	}
	if s.intercepted(w, r) {
		return
	}
	u, code := s.authenticate(r)
	if code != 0 {
		reply(w, code, nil)
		return
	}
	switch path {
	case Browser, Fingerprint, Generate, Poll, Nav:
		s.prepare(w, path, q, u)
	case Relation, Like, Coin, Triple:
		u.engage(w, path, q, r.PostForm)
	case CreatorInfo, CreatorStats, CreatorVideos, ModifyRelation:
		u.space(w, path, q, r.PostForm)
	case Comments, CommentReplies, CommentLike, CommentAdd:
		s.serveComments(w, path, q, r.PostForm, u)
	case LiveRecommend, LiveFollowing, LiveRoomInfo, LiveAnchorInfo, LivePlayInfo:
		s.serveLive(w, path, q, u)
	case Following, CloudHistory, HistoryReport, WatchLater, FavoriteFolders, FavoriteVideos, WatchAdd, WatchDelete, WatchClear, FavoriteDeal,
		HistorySearch, HistoryShadow, HistorySet, HistoryDelete, HistoryClear, FolderAdd, FolderEdit, FolderDelete, FavoriteMove, FavoriteCopy, FavoriteRemove, FavoriteClean:
		if u == nil {
			reply(w, -101, nil)
			return
		}
		u.library(w, path, q, r.PostForm)
	default:
		catalog(w, path, q, u != nil)
	}
}

func (s *Server) authenticate(r *http.Request) (*user, int) {
	path := r.URL.Path
	cookies := make(map[string]string)
	for _, c := range r.Cookies() {
		if _, duplicate := cookies[c.Name]; duplicate {
			return nil, -101
		}
		cookies[c.Name] = c.Value
	}
	s.mu.Lock()
	u := s.accounts[cookies["SESSDATA"]]
	s.mu.Unlock()
	if u != nil {
		if cookies["bili_jct"] != u.csrf || cookies["DedeUserID"] != strconv.Itoa(u.mid) {
			return nil, -101
		}
		delete(cookies, "SESSDATA")
		delete(cookies, "DedeUserID")
		delete(cookies, "bili_jct")
	}
	switch {
	case path == Search:
		if cookies["buvid3"] != "offline-browser" || cookies["b_nut"] != "1700000000" {
			return nil, -352
		}
		delete(cookies, "buvid3")
		delete(cookies, "b_nut")
	case path == Recommendations && u == nil:
		if cookies["buvid3"] != "offline-feed" {
			return nil, -352
		}
		delete(cookies, "buvid3")
	}
	if len(cookies) != 0 || u != nil && (path == Related || path == Fingerprint || r.Host != "api.bilibili.com" && r.Host != "api.live.bilibili.com") {
		return nil, -101
	}
	return u, 0
}

func (s *Server) prepare(w http.ResponseWriter, path string, q url.Values, u *user) {
	if path != Poll && len(q) != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	const attrs = "; Domain=bilibili.com; Path=/; Secure"
	switch path {
	case Generate:
		s.mu.Lock()
		s.next++
		key := fmt.Sprintf("%032x", s.next)
		s.attempts[key] = s.next
		s.mu.Unlock()
		reply(w, 0, object{"qrcode_key": key, "url": "https://passport.bilibili.com/fixture?qrcode_key=" + key})
	case Poll:
		key := q.Get("qrcode_key")
		s.mu.Lock()
		id := s.attempts[key]
		if len(q) != 1 || id == 0 {
			s.mu.Unlock()
			reply(w, 0, object{"code": 86038})
			return
		}
		delete(s.attempts, key)
		session := fmt.Sprintf("offline-session-%d", id)
		u = newUser(id)
		s.accounts[session] = u
		s.mu.Unlock()
		w.Header().Add("Set-Cookie", "SESSDATA="+session+attrs+"; HttpOnly")
		w.Header().Add("Set-Cookie", "bili_jct="+u.csrf+attrs)
		w.Header().Add("Set-Cookie", "DedeUserID="+strconv.Itoa(u.mid)+attrs)
		reply(w, 0, object{"code": 0})
	case Browser:
		w.Header().Add("Set-Cookie", "buvid3=offline-browser"+attrs)
		w.Header().Add("Set-Cookie", "b_nut=1700000000"+attrs)
		w.WriteHeader(http.StatusOK)
	case Fingerprint:
		reply(w, 0, object{"b_3": "offline-feed"})
	case Nav:
		data := object{"isLogin": u != nil, "wbi_img": object{
			"img_url": "https://keys.invalid/0123456789abcdef0123456789abcdef.png",
			"sub_url": "https://keys.invalid/fedcba9876543210fedcba9876543210.png",
		}}
		if u == nil {
			reply(w, -101, data)
			return
		}
		data["mid"], data["uname"] = u.mid, fmt.Sprintf("Offline %d", u.mid)
		reply(w, 0, data)
	}
}
