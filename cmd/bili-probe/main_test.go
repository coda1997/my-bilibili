package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"my-bilibili/internal/account"
)

const (
	testBV        = "BV1xx411c7mD"
	testSessdata  = "PRIVATE_SESSDATA_SENTINEL"
	testBuvid     = "PRIVATE_BUVID_SENTINEL"
	testNickname  = "PRIVATE_NICKNAME_SENTINEL"
	testWBI       = "0123456789abcdef0123456789abcdef"
	testWBISecond = "fedcba9876543210fedcba9876543210"
	testSession   = `{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"` + testSessdata + `","expires":0}]}`
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

type fakeStore struct {
	material account.Material
	err      error
}

func (s fakeStore) Load() (account.Material, error) { return s.material, s.err }
func (fakeStore) Save(account.Material) error       { panic("probe attempted a credential write") }
func (fakeStore) Delete() error                     { panic("probe attempted a credential delete") }

type delayedStore struct {
	account.Store
	delay time.Duration
}

func (s delayedStore) Load() (account.Material, error) {
	time.Sleep(s.delay)
	return s.Store.Load()
}

type fakeAPI struct {
	mu       sync.Mutex
	requests []string
	serve    func(*http.Request) (*http.Response, error)
}

func (f *fakeAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req.Method+" "+req.URL.Path)
	f.mu.Unlock()
	return f.serve(req)
}

func (f *fakeAPI) methodList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func fixtureAPI(t *testing.T, mutate func(*http.Request) (*http.Response, error)) *fakeAPI {
	t.Helper()
	api := &fakeAPI{}
	api.serve = func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Errorf("read-only probe issued %s %s", req.Method, req.URL.Path)
		}
		if req.URL.Host == "www.bilibili.com" {
			resp := response("synthetic bootstrap")
			resp.Header.Add("Set-Cookie", "buvid3="+testBuvid+"; Domain=.bilibili.com; Path=/; Secure")
			resp.Header.Add("Set-Cookie", "b_nut=PRIVATE_NUT_SENTINEL; Domain=.bilibili.com; Path=/; Secure")
			return resp, nil
		}
		if mutate != nil {
			if resp, err := mutate(req); resp != nil || err != nil {
				return resp, err
			}
		}
		switch req.URL.Path {
		case "/x/web-interface/nav":
			nav := map[string]any{
				"isLogin": false,
				"wbi_img": map[string]any{
					"img_url": "https://keys.example.test/" + testWBI + ".png",
					"sub_url": "https://keys.example.test/" + testWBISecond + ".png",
				},
			}
			if strings.Contains(req.Header.Get("Cookie"), testSessdata) {
				nav["isLogin"] = true
				nav["mid"] = int64(1234567890123)
				nav["uname"] = testNickname
				nav["face"] = "https://avatar.example.test/private.png"
			}
			return jsonResponse(envelope(nav)), nil
		case "/x/frontend/finger/spi":
			return jsonResponse(envelope(map[string]any{
				"b_3": testBuvid, "b_4": "PRIVATE_B4_SENTINEL", "b_nut": "PRIVATE_BNUT_SENTINEL",
			})), nil
		case "/x/web-interface/wbi/index/top/feed/rcmd":
			return jsonResponse(envelope(map[string]any{"item": []any{}})), nil
		case "/x/web-interface/wbi/search/type":
			return jsonResponse(envelope(map[string]any{"page": 1, "numPages": 0, "numResults": 0, "result": []any{}})), nil
		case "/x/web-interface/view":
			bvid := req.URL.Query().Get("bvid")
			if bvid == "" {
				bvid = testBV
			}
			return jsonResponse(envelope(detailData(bvid))), nil
		case "/x/player/wbi/playurl":
			return jsonResponse(envelope(mediaData())), nil
		case "/x/v2/dm/web/view":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("\x08\x00"))}, nil
		case "/x/v2/dm/web/seg.so":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		case "/x/web-interface/archive/related":
			return jsonResponse([]byte(`{"code":0,"data":[]}`)), nil
		case "/x/web-interface/archive/relation":
			if req.URL.RawQuery != "aid=1" || !strings.Contains(req.Header.Get("Cookie"), testSessdata) {
				t.Error("relation requires the selected archive and signed-in scope")
			}
			return jsonResponse([]byte(`{"code":0,"data":{"like":true,"coin":2,"favorite":true}}`)), nil
		case "/x/v2/reply":
			return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":1,"count":1,"size":20},"replies":[{
				"oid":1,"rpid":987654321,"root":0,"parent":0,"mid":1234567890123,"ctime":1770000000,
				"like":12345,"action":1,"rcount":1,"member":{"uname":"PRIVATE_AUTHOR"},"content":{"message":"PRIVATE_COMMENT"}
			}]}}`)), nil
		case "/x/v2/reply/reply":
			if req.URL.RawQuery != "oid=1&pn=1&ps=10&root=987654321&type=1" {
				t.Error("unexpected reply query")
			}
			return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":1,"count":1,"size":10},"replies":[{
				"oid":1,"rpid":987654322,"root":987654321,"parent":987654321,"mid":1234567890123,"ctime":1770000000,
				"like":0,"action":0,"rcount":0,"member":{"uname":"PRIVATE_AUTHOR"},"content":{"message":"PRIVATE_REPLY"}
			}]}}`)), nil
		case "/x/polymer/web-dynamic/v1/feed/all":
			return jsonResponse(envelope(map[string]any{"items": []any{}, "has_more": false, "offset": ""})), nil
		case "/x/web-interface/history/cursor":
			return jsonResponse(envelope(map[string]any{"list": []any{}, "cursor": map[string]any{"max": 0, "view_at": 0}})), nil
		case "/x/v2/history/toview":
			return jsonResponse(envelope(map[string]any{"list": []any{}, "count": 0})), nil
		case "/x/v3/fav/folder/created/list-all":
			return jsonResponse(envelope(map[string]any{"list": []any{map[string]any{"id": 7, "title": "Favorites"}}, "count": 1})), nil
		case "/x/v3/fav/resource/list":
			return jsonResponse(envelope(map[string]any{"medias": []any{}, "info": map[string]any{"id": 7, "media_count": 0}})), nil
		default:
			return nil, fmt.Errorf("unexpected synthetic route: %s", req.URL.Path)
		}
	}
	return api
}

func response(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func jsonResponse(body []byte) *http.Response {
	resp := response(string(body))
	resp.Header.Set("Content-Type", "application/json")
	return resp
}

func envelope(data any) []byte {
	body, _ := json.Marshal(map[string]any{"code": 0, "data": data})
	return body
}

func detailData(bvid string) map[string]any {
	return map[string]any{
		"bvid": bvid, "aid": 1, "cid": 101, "title": "Synthetic title",
		"owner": map[string]any{"name": testNickname, "mid": 1234567890123, "face": "https://avatar.example.test/private.png"},
		"desc":  "", "pic": "https://cover.example.test/private.png",
		"rights":               map[string]any{"movie": 0, "pay": 0, "ugc_pay": 0, "is_stein_gate": 0, "ugc_pay_preview": 0, "arc_pay": 0},
		"is_chargeable_season": false, "is_upower_exclusive": false, "is_upower_preview": false,
		"pages": []any{map[string]any{"cid": 101, "page": 1, "part": "First", "duration": 120}},
	}
}

func mediaData() map[string]any {
	return map[string]any{
		"quality": 80, "accept_quality": []any{80}, "accept_description": []any{"1080P"},
		"accept_format": "", "support_formats": []any{},
		"dash": map[string]any{"video": []any{map[string]any{
			"id": 80, "width": 1920, "height": 1080, "bandwidth": 5000000,
			"codecid": 7, "codecs": "avc1.640028", "mimeType": "video/mp4",
			"baseUrl": "https://media.example.test/stream?sign=PRIVATE_MEDIA_SIGN",
		}}, "audio": []any{}},
	}
}

func store() account.Store {
	return fakeStore{material: account.NewMaterial([]byte(testSession))}
}

func TestExecuteGuestAndSignedReadOnlyReports(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		t.Run(fmt.Sprintf("signed-in-%v", signedIn), func(t *testing.T) {
			api := fixtureAPI(t, nil)
			results, err := execute(context.Background(), options{signedIn: signedIn, query: defaultQuery}, dependencies{
				roundTripper: api, store: store(),
			})
			if err != nil {
				t.Fatal("probe execution failed")
			}
			found := map[string]result{}
			for _, item := range results {
				found[item.Route] = item
			}
			for _, route := range []string{"Nav", "Recommendations", "Search", "Detail", "PlayURL", "DanmakuSegment", "Related", "Comments", "CommentPage", "CommentReplies"} {
				if found[route].Status != "pass" {
					t.Errorf("%s status = %s (%s)", route, found[route].Status, found[route].Error)
				}
			}
			if !signedIn && (found["DanmakuView"].Status != "skipped" || found["DanmakuView"].Error != "login-required") {
				t.Errorf("guest DanmakuView should respect the signed-in-only transport boundary: %+v", found["DanmakuView"])
			}
			if signedIn && found["DanmakuView"].Status != "pass" {
				t.Errorf("signed-in DanmakuView status = %s (%s)", found["DanmakuView"].Status, found["DanmakuView"].Error)
			}
			for _, request := range api.methodList() {
				if !strings.HasPrefix(request, "GET ") {
					t.Fatalf("probe issued a non-read-only request: %s", request)
				}
			}
			if signedIn {
				for _, route := range []string{"Relation", "LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
					if found[route].Status != "pass" {
						t.Errorf("%s status = %s (%s)", route, found[route].Status, found[route].Error)
					}
				}
			} else {
				if slices.Contains(api.methodList(), "GET /x/web-interface/archive/relation") {
					t.Fatal("guest requested account relation")
				}
				for _, route := range []string{"Relation", "LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
					if found[route].Status != "skipped" {
						t.Errorf("%s should be skipped for guests: %+v", route, found[route])
					}
				}
			}
		})
	}
}

func TestReadOnlyTransportBlocksWritesBeforeDispatch(t *testing.T) {
	rt := readOnlyTransport{roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("write reached the network transport")
		return nil, nil
	})}
	if _, err := rt.RoundTrip(&http.Request{Method: http.MethodPost}); err == nil {
		t.Fatal("accepted POST")
	}
}

func TestSearchRefusalStillProbesPublicRecommendation(t *testing.T) {
	recommendations, err := os.ReadFile("../../internal/adapters/bilibili/fakebili/testdata/contracts/recommendations.json")
	if err != nil {
		t.Fatal(err)
	}
	var selected string
	api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/wbi/index/top/feed/rcmd":
			return jsonResponse(recommendations), nil
		case "/x/web-interface/wbi/search/type":
			return jsonResponse([]byte(`{"code":-412,"data":{}}`)), nil
		case "/x/web-interface/view":
			selected = req.URL.Query().Get("bvid")
		}
		return nil, nil
	})
	results, err := execute(t.Context(), options{query: defaultQuery}, dependencies{roundTripper: api})
	if err != nil || selected != "BV0000000001" || findResult(results, "Search").Error != "verification-required" ||
		findResult(results, "CommentPage").Status != "pass" {
		t.Fatalf("search refusal handling: %v, %v", results, err)
	}
}

func TestCommentProbeUsesBothSortsAndFollowsContinuations(t *testing.T) {
	// Both sorts and the thread still advertise a third page after page two.
	var calls []string
	api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		switch req.URL.Path {
		case "/x/v2/reply":
			signed := strings.Contains(req.Header.Get("Cookie"), testSessdata)
			calls = append(calls, fmt.Sprintf("sort=%s page=%s signed=%t", q.Get("sort"), q.Get("pn"), signed))
			if !signed {
				return jsonResponse([]byte(`{"code":0,"data":{"replies":null}}`)), nil
			}
			if q.Get("pn") == "1" {
				return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":1,"count":41},"replies":null}}`)), nil
			}
			if q.Get("sort") == "2" {
				return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":2,"count":41},"replies":null}}`)), nil
			}
			return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":2,"count":41},"replies":[
				{"oid":1,"rpid":7,"mid":1,"ctime":1,"rcount":21,"member":{"uname":"A"},"content":{"message":"B"}}]}}`)), nil
		case "/x/v2/reply/reply":
			calls = append(calls, "root="+q.Get("root")+" page="+q.Get("pn"))
			if q.Get("pn") == "1" {
				return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":1,"count":21},"replies":null}}`)), nil
			}
			return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":2,"count":21},"replies":null}}`)), nil
		}
		return nil, nil
	})
	results, err := execute(t.Context(), options{signedIn: true, query: defaultQuery}, dependencies{roundTripper: api, store: store()})
	want := []string{"sort=2 page=1 signed=false", "sort=2 page=1 signed=true", "sort=2 page=2 signed=true",
		"sort=0 page=1 signed=true", "sort=0 page=2 signed=true", "root=7 page=1", "root=7 page=2"}
	if err != nil || reportExitCode(results) != 0 || !slices.Equal(calls, want) {
		t.Fatalf("comment reads: %v, %v, %v", calls, results, err)
	}
}

func TestCommentProbeSkipReasons(t *testing.T) {
	for _, tc := range []struct{ name, data, status, reason string }{
		{"empty", `{"page":{"count":0,"num":1},"replies":null}`, "pass", "no-replies-in-sampled-pages"},
		{"wrong page", `{"page":{"count":1,"num":2},"replies":null}`, "fail", "comment-page-unavailable"},
		{"missing metadata", `{"page":{"count":1},"replies":[{"oid":1,"rpid":1,"member":{"uname":"A"},"content":{"message":"B"}}]}`, "fail", "comment-page-unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/x/v2/reply" {
					return jsonResponse([]byte(`{"code":0,"data":` + tc.data + `}`)), nil
				}
				return nil, nil
			})
			results, err := execute(t.Context(), options{query: defaultQuery}, dependencies{roundTripper: api})
			replies := findResult(results, "CommentReplies")
			if err != nil || findResult(results, "CommentPage").Status != tc.status || replies.Status != "skipped" ||
				replies.Error != tc.reason || slices.Contains(api.methodList(), "GET /x/v2/reply/reply") {
				t.Fatalf("unexpected probe results: %v, %v", results, err)
			}
		})
	}
}

func TestGuestCommentPreviewStillChecksLatestAndReplies(t *testing.T) {
	var latest bool
	api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/x/v2/reply" {
			if req.URL.Query().Get("sort") == "2" && req.URL.Query().Get("pn") == "1" {
				return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":1,"count":21},"replies":[
					{"oid":1,"rpid":987654321,"mid":1,"ctime":1,"rcount":1,"member":{"uname":"A"},"content":{"message":"B"}}]}}`)), nil
			}
			latest = req.URL.Query().Get("sort") == "0"
			return jsonResponse([]byte(`{"code":0,"data":{"page":{"num":0,"size":0,"count":0,"acount":0},"replies":null}}`)), nil
		}
		return nil, nil
	})
	results, err := execute(t.Context(), options{query: defaultQuery}, dependencies{roundTripper: api})
	got := findResult(results, "CommentPage")
	if err != nil || !latest || got.Status != "skipped" || got.Error != "login-required" ||
		findResult(results, "CommentReplies").Status != "pass" || reportExitCode(results) != 0 {
		t.Fatalf("guest boundary: %v, %v", results, err)
	}
}

func TestRunReportAndRecordedFixturesDoNotLeakPrivateData(t *testing.T) {
	dir := t.TempDir()
	api := fixtureAPI(t, nil)
	var stdout, stderr bytes.Buffer
	exit := run([]string{"-signed-in", "-json", "-record-dir", dir}, &stdout, &stderr, dependencies{
		roundTripper: api, store: store(),
	})
	if exit != 0 {
		t.Fatalf("probe exit %d: %s", exit, stderr.String())
	}
	secrets := []string{testSessdata, testBuvid, testNickname, "1234567890123", "PRIVATE_MEDIA_SIGN", "avatar.example.test",
		"PRIVATE_AUTHOR", "PRIVATE_COMMENT", "PRIVATE_REPLY", "98765432", "1770000000"}
	for _, private := range secrets {
		if strings.Contains(stdout.String(), private) {
			t.Fatalf("report leaked %q", private)
		}
	}
	var parsed report
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil || len(parsed.Results) == 0 {
		t.Fatalf("invalid JSON report: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("fixtures were not recorded: %v", err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal("cannot read fixture")
		}
		for _, private := range secrets {
			if bytes.Contains(data, []byte(private)) {
				t.Fatalf("fixture %s leaked %q", entry.Name(), private)
			}
		}
		if err := verifySanitizedFixture(data); err != nil {
			t.Fatalf("fixture %s failed safety validation: %v", entry.Name(), err)
		}
	}
}

func verifySanitizedFixture(data []byte) error {
	var fixture fixtureResponse
	if err := json.Unmarshal(data, &fixture); err != nil {
		return err
	}
	if fixture.Method != "GET" || fixture.Path == "" {
		return errors.New("missing safe request metadata")
	}
	if len(fixture.Body) != 0 {
		return verifySanitized(fixture.Body, nil)
	}
	return nil
}

func TestFailureClassificationAndDeadline(t *testing.T) {
	api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/x/web-interface/wbi/index/top/feed/rcmd" {
			return jsonResponse([]byte(`{"code":-352,"data":{}}`)), nil
		}
		return nil, nil
	})
	results, err := execute(context.Background(), options{query: defaultQuery}, dependencies{roundTripper: api})
	if err != nil {
		t.Fatal("probe execution failed")
	}
	if got := findResult(results, "Recommendations"); got.Status != "fail" || got.Error != "verification-required" {
		t.Fatalf("anti-bot response classification: %+v", got)
	}
	expired := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/x/web-interface/nav" {
			return jsonResponse([]byte(`{"code":-101,"data":{"isLogin":false}}`)), nil
		}
		return nil, nil
	})
	results, err = execute(context.Background(), options{signedIn: true, query: defaultQuery}, dependencies{
		roundTripper: expired, store: store(),
	})
	if err != nil {
		t.Fatal("expired session should produce a report")
	}
	if got := findResult(results, "Nav"); got.Status != "fail" || got.Error != "session-expired" {
		t.Fatalf("expired session classification: %+v", got)
	}

	var blocked atomic.Bool
	timeout := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/x/web-interface/nav" && blocked.CompareAndSwap(false, true) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		return nil, nil
	})
	started := time.Now()
	results, err = execute(context.Background(), options{query: defaultQuery}, dependencies{roundTripper: timeout})
	if err != nil {
		t.Fatal("timed out probe should produce a report")
	}
	if got := findResult(results, "Nav"); got.Status != "fail" || got.Error != "timeout" {
		t.Fatalf("timeout classification: %+v", got)
	}
	if time.Since(started) > 4*time.Second {
		t.Fatalf("per-route deadline exceeded: %v", time.Since(started))
	}
}

func TestProbeBudgetStartsAfterKeychainRestoreAndExhaustionFails(t *testing.T) {
	api := fixtureAPI(t, nil)
	results, err := execute(context.Background(), options{
		signedIn: true, query: defaultQuery, budget: 3 * time.Second,
	}, dependencies{
		roundTripper: api,
		store:        delayedStore{Store: store(), delay: 3100 * time.Millisecond},
	})
	if err != nil {
		t.Fatal("probe execution failed")
	}
	if got := findResult(results, "Nav"); got.Status != "pass" {
		t.Fatalf("slow Keychain restore consumed the probe budget: %+v", got)
	}
	if reportExitCode([]result{{Route: "Nav", Status: "skipped", Error: "budget-exhausted"}}) == 0 {
		t.Fatal("budget exhaustion incorrectly returned success")
	}
	if reportExitCode([]result{{Route: "Following", Status: "skipped", Error: "signed-in-not-requested"}}) != 0 {
		t.Fatal("normal guest-mode signed-in skips should remain successful")
	}
}

func TestSignedInWithoutStoredSessionReportsFailuresWithoutLibraryRequests(t *testing.T) {
	api := fixtureAPI(t, nil)
	results, err := execute(context.Background(), options{signedIn: true, query: defaultQuery}, dependencies{
		roundTripper: api, store: fakeStore{err: account.Missing},
	})
	if err != nil {
		t.Fatal("missing session should be reported")
	}
	for _, route := range []string{"Relation", "LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
		got := findResult(results, route)
		if got.Status != "fail" || got.Error != "session-missing" {
			t.Errorf("%s status = %s (%s)", route, got.Status, got.Error)
		}
	}
	for _, request := range api.methodList() {
		if strings.Contains(request, "/x/polymer/") || strings.Contains(request, "/history/") || strings.Contains(request, "/fav/") || strings.Contains(request, "/archive/relation") {
			t.Fatalf("signed-in request issued without an existing session: %s", request)
		}
	}
}

func TestFavoriteFoldersAndVideosReportIndependently(t *testing.T) {
	api := fixtureAPI(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/x/v3/fav/resource/list" {
			return jsonResponse([]byte(`{"code":-352,"data":{}}`)), nil
		}
		return nil, nil
	})
	results, err := execute(context.Background(), options{signedIn: true, query: defaultQuery}, dependencies{
		roundTripper: api, store: store(),
	})
	if err != nil {
		t.Fatal("probe execution failed")
	}
	if got := findResult(results, "FavoriteFolders"); got.Status != "pass" {
		t.Fatalf("folder route should pass independently: %+v", got)
	}
	if got := findResult(results, "FavoriteVideos"); got.Status != "fail" || got.Error != "verification-required" {
		t.Fatalf("video route failure was not reported independently: %+v", got)
	}
}

func TestRecordDirectoryRejectsNonDirectoryAndSymlink(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newResponseRecorder(file); err == nil {
		t.Fatal("regular file accepted as recording directory")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := newResponseRecorder(link); err == nil {
		t.Fatal("symlink accepted as recording directory")
	}
}

func TestRecorderNeverOverwritesConcurrentFixture(t *testing.T) {
	dir := t.TempDir()
	first, err := newResponseRecorder(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := newResponseRecorder(dir)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, recorder := range []*responseRecorder{first, second} {
		wg.Add(1)
		go func(i int, recorder *responseRecorder) {
			defer wg.Done()
			<-start
			body := []byte(fmt.Sprintf(`{"code":%d}`, i+1))
			errs <- recorder.write(fixtureResponse{Method: "GET", Path: "/test", Status: 200}, body, false, nil)
		}(i, recorder)
	}
	close(start)
	wg.Wait()
	close(errs)
	successes, failures := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("same-name fixture publication: successes=%d failures=%d", successes, failures)
	}
	data, err := os.ReadFile(filepath.Join(dir, "response-0001.json"))
	if err != nil || !(bytes.Contains(data, []byte(`"code":1`)) || bytes.Contains(data, []byte(`"code":2`))) {
		t.Fatalf("fixture was missing or overwritten with invalid content: %s (%v)", data, err)
	}
}

func TestGuestSPIRecordingSanitizesBrowserIdentifiers(t *testing.T) {
	dir := t.TempDir()
	api := fixtureAPI(t, nil)
	var stdout, stderr bytes.Buffer
	exit := run([]string{"-json", "-record-dir", dir}, &stdout, &stderr, dependencies{
		roundTripper: api,
	})
	if exit != 0 {
		t.Fatalf("guest probe exit %d: %s", exit, stderr.String())
	}
	foundSPI := false
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{testBuvid, "PRIVATE_B4_SENTINEL", "PRIVATE_BNUT_SENTINEL"} {
			if bytes.Contains(data, []byte(secret)) {
				t.Fatalf("guest SPI fixture leaked %q", secret)
			}
		}
		var fixture fixtureResponse
		if json.Unmarshal(data, &fixture) == nil && fixture.Path == "/x/frontend/finger/spi" {
			foundSPI = true
			if !bytes.Contains(fixture.Body, []byte(`"b_3":"REDACTED"`)) {
				t.Fatalf("SPI schema was not preserved with a redacted buvid: %s", fixture.Body)
			}
		}
	}
	if !foundSPI {
		t.Fatal("guest SPI response was not captured")
	}
}

func TestRunRejectsInvalidBVIDWithoutOutputLeak(t *testing.T) {
	var stdout, stderr bytes.Buffer
	exit := run([]string{"-bvid", "https://example.test/PRIVATE"}, &stdout, &stderr, dependencies{})
	if exit != 2 || stdout.Len() != 0 || strings.Contains(stderr.String(), "PRIVATE") {
		t.Fatalf("invalid bvid handling exposed input: exit=%d stdout=%q stderr=%q", exit, stdout.String(), stderr.String())
	}
}

func findResult(results []result, route string) result {
	for _, item := range results {
		if item.Route == route {
			return item
		}
	}
	return result{Route: route, Status: "missing"}
}

func TestProbeDoesNotLogRequestQueryOrCookie(t *testing.T) {
	recorder, err := newResponseRecorder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	recorder.next = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Errorf("recorded request method: %s", req.Method)
		}
		return jsonResponse(envelope(map[string]any{"mid": 1234567890, "name": testNickname})), nil
	})
	request, _ := http.NewRequest(http.MethodGet, "https://api.bilibili.com/x/test?mid=1234567890&SESSDATA="+url.QueryEscape(testSessdata), nil)
	request.AddCookie(&http.Cookie{Name: "SESSDATA", Value: testSessdata})
	response, err := recorder.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if err := recorder.Err(); err != nil {
		t.Fatal("recording failed")
	}
	data, err := os.ReadFile(filepath.Join(recorder.dir, "response-0001.json"))
	if err != nil {
		t.Fatal("recorded metadata missing")
	}
	for _, private := range []string{testSessdata, testNickname, "1234567890", "mid=1234567890"} {
		if bytes.Contains(data, []byte(private)) {
			t.Fatalf("recorded metadata leaked %q: %s", private, data)
		}
	}
}
