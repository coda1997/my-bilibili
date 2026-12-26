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
			return jsonResponse(envelope(map[string]any{"b_3": testBuvid})), nil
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
		case "/x/v2/reply":
			return jsonResponse(envelope(map[string]any{"replies": []any{}})), nil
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
			for _, route := range []string{"Nav", "Recommendations", "Search", "Detail", "PlayURL", "DanmakuSegment", "Related", "Comments"} {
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
				for _, route := range []string{"LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
					if found[route].Status != "pass" {
						t.Errorf("%s status = %s (%s)", route, found[route].Status, found[route].Error)
					}
				}
			} else {
				for _, route := range []string{"LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
					if found[route].Status != "skipped" {
						t.Errorf("%s should be skipped for guests: %+v", route, found[route])
					}
				}
			}
		})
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
	for _, private := range []string{testSessdata, testBuvid, testNickname, "1234567890123", "PRIVATE_MEDIA_SIGN", "avatar.example.test"} {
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
		for _, private := range []string{testSessdata, testBuvid, testNickname, "1234567890123", "PRIVATE_MEDIA_SIGN", "avatar.example.test"} {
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
	var fixture map[string]any
	if err := json.Unmarshal(data, &fixture); err != nil {
		return err
	}
	if fixture["method"] != "GET" || fixture["path"] == nil {
		return errors.New("missing safe request metadata")
	}
	return verifySanitized(data, nil)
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

func TestSignedInWithoutStoredSessionReportsFailuresWithoutLibraryRequests(t *testing.T) {
	api := fixtureAPI(t, nil)
	results, err := execute(context.Background(), options{signedIn: true, query: defaultQuery}, dependencies{
		roundTripper: api, store: fakeStore{err: account.Missing},
	})
	if err != nil {
		t.Fatal("missing session should be reported")
	}
	for _, route := range []string{"LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"} {
		got := findResult(results, route)
		if got.Status != "fail" || got.Error != "session-missing" {
			t.Errorf("%s status = %s (%s)", route, got.Status, got.Error)
		}
	}
	for _, request := range api.methodList() {
		if strings.Contains(request, "/x/polymer/") || strings.Contains(request, "/history/") || strings.Contains(request, "/fav/") {
			t.Fatalf("signed-in request issued without an existing session: %s", request)
		}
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
