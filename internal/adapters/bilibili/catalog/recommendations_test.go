package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

const recommendationPath = "/x/web-interface/wbi/index/top/feed/rcmd"

func recommendationRow(id string) map[string]any {
	return map[string]any{"goto": "av", "bvid": id, "title": "A &amp; 字 <b>literal</b>", "owner": map[string]any{"name": "Creator &amp; 字"}, "duration": 45, "pic": "http://I1.HDSLB.COM/bfs/archive/synthetic_1-A.jpg"}
}

func recommendationClient(t *testing.T, serve func(*http.Request) (*http.Response, error), covers http.RoundTripper) (*Client, *transport.Client) {
	t.Helper()
	service := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "api.bilibili.com" || req.Header.Get("Authorization") != "" || req.Header.Get("Referer") != publicReferer || req.Header.Get("User-Agent") != publicUserAgent {
			t.Error("recommendation request metadata changed")
		}
		cookies := req.Cookies()
		if req.URL.Path == recommendationPath {
			if len(cookies) != 1 || cookies[0].Name != "buvid3" || cookies[0].Value != "SYNTHETIC_GUEST" {
				t.Error("recommendations did not isolate anonymous cookie")
			}
		} else if len(cookies) != 0 {
			t.Error("cold preparation carried cookies")
		}
		switch req.URL.Path {
		case "/x/web-interface/nav":
			return response(envelope(map[string]any{"isLogin": false, "wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}})), nil
		case "/x/frontend/finger/spi":
			return response(envelope(map[string]any{"b_3": "SYNTHETIC_GUEST", "b_4": "SYNTHETIC_UNUSED"})), nil
		case recommendationPath:
			return serve(req)
		default:
			t.Error("recommendations used an unrelated route")
			return nil, domain.Network
		}
	}))
	scope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, covers)
	t.Cleanup(func() {
		c.Close()
		service.Close()
		select {
		case <-service.Done():
		case <-time.After(5 * time.Second):
			t.Error("recommendation transport ownership not joined")
		}
	})
	return c, service
}

func TestRecommendationsFixedRouteParametersAndPlainSummaries(t *testing.T) {
	var calls atomic.Int32
	c, _ := recommendationClient(t, func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		q := req.URL.Query()
		if len(q) != 7 || q.Get("ps") != "12" || q.Get("fresh_type") != "4" || q.Get("version") != "1" || q.Get("fresh_idx") != "18446744073709551615" || q.Get("fresh_idx_1h") != q.Get("fresh_idx") || q.Get("wts") == "" || len(q.Get("w_rid")) != 32 {
			t.Error("recommendation parameters/signature changed")
		}
		for _, values := range q {
			if len(values) != 1 {
				t.Error("multi-valued recommendation parameter")
			}
		}
		return response(envelope(map[string]any{"item": []any{recommendationRow("BV0000000001")}})), nil
	}, nil)
	rows, err := c.Recommendations(context.Background(), math.MaxUint64)
	if err != nil || len(rows) != 1 || rows[0].ID != "BV0000000001" || rows[0].Title != "A & 字 <b>literal</b>" || rows[0].Creator != "Creator & 字" || rows[0].Duration != 45*time.Second || rows[0].CoverID == "" || calls.Load() != 1 {
		t.Fatal("recommendation conversion failed", rows, err)
	}
	if strings.Contains(fmt.Sprint(rows), "hdslb.com") || strings.Contains(fmt.Sprintf("%#v", c), "hdslb.com") {
		t.Fatal("private recommendation location leaked")
	}
}

func TestRecommendationsMixedRowsDeduplicateFirstValidAndCap(t *testing.T) {
	broken := recommendationRow("BV0000000001")
	broken["title"] = "bad\n"
	first := recommendationRow("BV0000000001")
	first["title"] = "First valid"
	first["pic"] = "https://i0.hdslb.com/bfs/archive/first.png"
	duplicate := recommendationRow("BV0000000001")
	duplicate["title"] = "Later duplicate"
	items := []any{nil, 9, map[string]any{"goto": "unknown"}, map[string]any{"goto": "ad"}, broken, first, duplicate}
	for i := 2; i <= 21; i++ {
		items = append(items, recommendationRow(fmt.Sprintf("BV%010d", i)))
	}
	c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
		return response(envelope(map[string]any{"item": items})), nil
	}, nil)
	rows, err := c.Recommendations(context.Background(), 1)
	if err != nil || len(rows) != 18 || rows[0].Title != "First valid" || c.urls[rows[0].CoverID] != "https://i0.hdslb.com/bfs/archive/first.png" {
		t.Fatal("mixed recommendation filtering/cap failed", err)
	}
	for i, row := range rows {
		if string(row.ID) != fmt.Sprintf("BV%010d", i+1) {
			t.Fatal("recommendations reordered or duplicated")
		}
	}
	if len(c.urls) != 2 {
		t.Fatal("omitted recommendation registered its cover")
	}
}

func TestRecommendationsEmptySuccessAndInvalidRows(t *testing.T) {
	known := []any{}
	for _, kind := range []string{"ad", "live", "ogv", "banner", "picture", "article", "game", "vertical_av", "cheese", "special", "bangumi"} {
		known = append(known, map[string]any{"goto": kind})
	}
	for _, items := range [][]any{{}, known} {
		rows, locations, err := decodeRecommendations(envelope(map[string]any{"item": items}))
		if err != nil || rows == nil || locations == nil || len(rows) != 0 || len(locations) != 0 {
			t.Fatal("legitimate empty recommendation batch lost", err)
		}
	}
	mutations := map[string]func(map[string]any){
		"missing-kind": func(r map[string]any) { delete(r, "goto") },
		"unknown-kind": func(r map[string]any) { r["goto"] = "future" },
		"kind-type":    func(r map[string]any) { r["goto"] = 1 },
		"bv-lower":     func(r map[string]any) { r["bvid"] = "bv0000000001" },
		"bv-url":       func(r map[string]any) { r["bvid"] = "https://www.bilibili.com/video/BV0000000001" },
		"bv-spaces":    func(r map[string]any) { r["bvid"] = " BV0000000001" },
		"bv-short":     func(r map[string]any) { r["bvid"] = "BV1" },
		"bv-type":      func(r map[string]any) { r["bvid"] = 1 },
		"title-empty":  func(r map[string]any) { r["title"] = "" },
		"title-space":  func(r map[string]any) { r["title"] = "　 " },
		"title-long":   func(r map[string]any) { r["title"] = strings.Repeat("x", 513) },
		"title-control": func(r map[string]any) {
			r["title"] = "bad&#10;title"
		},
		"title-null":     func(r map[string]any) { r["title"] = nil },
		"owner-missing":  func(r map[string]any) { delete(r, "owner") },
		"owner-null":     func(r map[string]any) { r["owner"] = nil },
		"owner-name":     func(r map[string]any) { r["owner"] = map[string]any{"name": ""} },
		"owner-long":     func(r map[string]any) { r["owner"] = map[string]any{"name": strings.Repeat("x", 257)} },
		"owner-control":  func(r map[string]any) { r["owner"] = map[string]any{"name": "bad\tname"} },
		"duration-zero":  func(r map[string]any) { r["duration"] = 0 },
		"duration-neg":   func(r map[string]any) { r["duration"] = -1 },
		"duration-long":  func(r map[string]any) { r["duration"] = 7*24*3600 + 1 },
		"duration-huge":  func(r map[string]any) { r["duration"] = uint64(math.MaxUint64) },
		"duration-text":  func(r map[string]any) { r["duration"] = "45" },
		"duration-fract": func(r map[string]any) { r["duration"] = 1.5 },
		"duration-null":  func(r map[string]any) { r["duration"] = nil },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			row := recommendationRow("BV0000000001")
			mutate(row)
			for _, items := range [][]any{{row}, {map[string]any{"goto": "ad"}, row}} {
				if _, _, err := decodeRecommendations(envelope(map[string]any{"item": items})); err != domain.InvalidResponse {
					t.Fatal("broken recommendation became empty success", err)
				}
			}
			rows, _, err := decodeRecommendations(envelope(map[string]any{"item": []any{row, recommendationRow("BV0000000002")}}))
			if err != nil || len(rows) != 1 || rows[0].ID != "BV0000000002" {
				t.Fatal("broken recommendation damaged valid row", err)
			}
		})
	}
	for _, raw := range []any{nil, false, 1, "av", []any{}} {
		if _, _, err := decodeRecommendations(envelope(map[string]any{"item": []any{raw}})); err != domain.InvalidResponse {
			t.Fatal("non-object recommendation row accepted", err)
		}
	}
	boundary := recommendationRow("BV0000000001")
	boundary["title"], boundary["owner"], boundary["duration"] = strings.Repeat("x", 512), map[string]any{"name": strings.Repeat("x", 256)}, 7*24*3600
	rows, _, err := decodeRecommendations(envelope(map[string]any{"item": []any{boundary}}))
	if err != nil || len(rows) != 1 || rows[0].Duration != 7*24*time.Hour {
		t.Fatal("valid field boundary rejected", err)
	}
}

func TestRecommendationsRejectMalformedEnvelopeAndItemShape(t *testing.T) {
	for _, body := range [][]byte{
		[]byte(`{`), []byte(`null`), []byte(`[]`), []byte(`{"data":{"item":[]}}`),
		[]byte(`{"code":0,"data":null}`), []byte(`{"code":0,"data":[]}`),
		[]byte(`{"code":0,"data":{}}`), []byte(`{"code":0,"data":{"item":null}}`),
		[]byte(`{"code":0,"data":{"item":{}}}`), []byte(`{"code":0,"data":{"item":"[]"}}`),
		[]byte(`{"code":0,"data":{"item":[]},"code":0}`),
		[]byte("{\"code\":0,\"data\":{\"item\":[],\"extra\":\"bad\xff\"}}"),
	} {
		c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) { return response(body), nil }, nil)
		if _, err := c.Recommendations(context.Background(), 1); err != domain.InvalidResponse || len(c.urls) != 0 {
			t.Fatal("malformed recommendation payload accepted", err)
		}
	}
}

func TestRecommendationsCoverAllowlistNormalizesAndFetchesOnlyOnDemand(t *testing.T) {
	image := syntheticImage(t, "png", 16, 9)
	for i, input := range []string{
		"http://I0.HDSLB.COM/bfs/archive/a.jpg", "https://i1.hdslb.com/bfs/archive/Ab_9-.jpeg",
		"HTTP://I2.HdSlB.CoM/bfs/archive/a.png", "https://i0.hdslb.com/bfs/archive/" + strings.Repeat("a", 128) + ".gif",
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			var calls atomic.Int32
			want := "https://" + strings.ToLower(strings.Split(strings.Split(input, "://")[1], "/")[0]) + "/bfs/archive/" + strings.Split(input, "/bfs/archive/")[1]
			row := recommendationRow("BV0000000001")
			row["pic"] = input
			c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
				return response(envelope(map[string]any{"item": []any{row}})), nil
			}, roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.Method != http.MethodGet || req.URL.String() != want+"@320w_180h_1c.jpg" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Referer") != publicReferer || req.Header.Get("User-Agent") != publicUserAgent {
					t.Error("recommendation cover metadata/normalization changed")
				}
				return response(image), nil
			}))
			rows, err := c.Recommendations(context.Background(), 1)
			if err != nil || len(rows) != 1 || rows[0].CoverID == "" || calls.Load() != 0 {
				t.Fatal("recommendation cover fetched before visible demand", err)
			}
			if _, err := c.Cover(context.Background(), rows[0].CoverID); err != nil || calls.Load() != 1 {
				t.Fatal("visible recommendation cover not fetched", err)
			}
		})
	}
}

func TestRecommendationAvatarsAreOptionalPublicAndLoadedOnDemand(t *testing.T) {
	var items []any
	for i, face := range []any{
		"http://I2.HDSLB.COM/bfs/face/creator.png", "//i2.hdslb.com/bfs/face/creator.png",
		nil, 3, "", "https://i2.hdslb.com/bfs/archive/a.png", "https://example.test/bfs/face/a.jpg",
		"https://user@i2.hdslb.com/bfs/face/a.jpg", "https://i2.hdslb.com/bfs/face/a.jpg?x=1",
		"https://i2.hdslb.com/bfs/face/%61.jpg", "https://i2.hdslb.com/bfs/face/../a.jpg",
	} {
		row := recommendationRow(fmt.Sprintf("BV%010d", i+1))
		row["owner"] = map[string]any{"name": "Creator", "face": face}
		items = append(items, row)
	}
	image := syntheticImage(t, "jpeg", 96, 96)
	var calls atomic.Int32
	c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
		return response(envelope(map[string]any{"item": items})), nil
	}, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.Method != http.MethodGet || req.URL.String() != "https://i2.hdslb.com/bfs/face/creator.png@96w_96h_1c.jpg" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Error("unexpected public avatar request")
		}
		return response(image), nil
	}))
	rows, err := c.Recommendations(t.Context(), 1)
	if err != nil || len(rows) != len(items) || len(c.urls) != 2 || calls.Load() != 0 {
		t.Fatal("avatar registration damaged rows or fetched images eagerly", err)
	}
	id := rows[0].AvatarID
	if id == "" || id != rows[1].AvatarID || id == rows[0].CoverID || strings.Contains(id, "hdslb") {
		t.Fatal("expected an opaque, shared avatar identity distinct from the cover")
	}
	for _, row := range rows[2:] {
		if row.AvatarID != "" || row.CoverID == "" {
			t.Fatal("invalid optional avatar registered or displaced the video cover")
		}
	}
	face, err := c.Cover(t.Context(), id)
	if err != nil || face.Width != 96 || face.Height != 96 || calls.Load() != 1 {
		t.Fatal("visible creator image failed to load", err)
	}
}

func TestRecommendationsRejectedCoversRegisterNothingAndMakeZeroHTTPCalls(t *testing.T) {
	for i, input := range []any{
		nil, 1, "", "//i0.hdslb.com/bfs/archive/a.jpg", "ftp://i0.hdslb.com/bfs/archive/a.jpg",
		"https://i3.hdslb.com/bfs/archive/a.jpg", "https://i0.hdslb.com.evil.test/bfs/archive/a.jpg", "https://i0.hdslb.com./bfs/archive/a.jpg",
		"https://user@i0.hdslb.com/bfs/archive/a.jpg", "https://i0.hdslb.com:443/bfs/archive/a.jpg", "https://i0.hdslb.com:/bfs/archive/a.jpg",
		"https://i0.hdslb.com/bfs/archive/a.jpg?", "https://i0.hdslb.com/bfs/archive/a.jpg?tracking=synthetic", "https://i0.hdslb.com/bfs/archive/a.jpg#", "https://i0.hdslb.com/bfs/archive/a.jpg#synthetic",
		"https://i0.hdslb.com/bfs/archive/a%2ejpg", "https://i0.hdslb.com/bfs/archive/a%20b.jpg", "https://i0.hdslb.com/bfs/archive/%61.jpg", "https://%690.hdslb.com/bfs/archive/a.jpg",
		"https://i0.hdslb.com/bfs/archive/a.jpg\n", "https://i0.hdslb.com/bfs/archive/a b.jpg", "https://i0.hdslb.com/bfs/archive/a\u00a0b.jpg", "https://i0.hdslb.com/bfs/archive/a\x00.jpg",
		"https://i0.hdslb.com/bfs/archive/.jpg", "https://i0.hdslb.com/bfs/archive/" + strings.Repeat("a", 129) + ".jpg",
		"https://i0.hdslb.com/bfs/archive/a.webp", "https://i0.hdslb.com/bfs/archive/a.JPG", "https://i0.hdslb.com/bfs/archive/a.svg", "https://i0.hdslb.com/bfs/archive/a.jpg.png",
		"https://i0.hdslb.com/bfs/archive/../a.jpg", "https://i0.hdslb.com/bfs/archive/folder/a.jpg", "https://i0.hdslb.com/bfs/archive/字.jpg", "https://i0.hdslb.com/other/a.jpg", "https://i0.hdslb.com/bfs/archive/a.jpg/",
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			var calls atomic.Int32
			row := recommendationRow("BV0000000001")
			row["pic"] = input
			c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
				return response(envelope(map[string]any{"item": []any{row}})), nil
			}, roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				return nil, domain.Network
			}))
			rows, err := c.Recommendations(context.Background(), 1)
			if err != nil || len(rows) != 1 || rows[0].CoverID != "" || len(c.urls) != 0 {
				t.Fatal("rejected cover damaged video or registered location", err)
			}
			if _, err := c.Cover(context.Background(), rows[0].CoverID); err != domain.Unavailable || calls.Load() != 0 {
				t.Fatal("rejected recommendation cover caused HTTP", err)
			}
		})
	}
}

func TestRecommendationsPropagateSafeTransportFailures(t *testing.T) {
	for _, test := range []struct {
		status int
		code   int
		want   domain.Code
	}{
		{429, 0, domain.RateLimited}, {403, 0, domain.Restricted}, {401, 0, domain.LoginRequired}, {503, 0, domain.ServiceUnavailable},
		{200, -509, domain.RateLimited}, {200, -352, domain.VerificationRequired}, {200, -412, domain.VerificationRequired}, {200, -403, domain.Restricted}, {200, -101, domain.LoginRequired}, {200, -500, domain.ServiceUnavailable}, {200, -503, domain.ServiceUnavailable},
	} {
		t.Run(fmt.Sprintf("%d/%d", test.status, test.code), func(t *testing.T) {
			c, service := recommendationClient(t, func(*http.Request) (*http.Response, error) {
				r := response([]byte(fmt.Sprintf(`{"code":%d,"message":"PRIVATE_SYNTHETIC","data":null}`, test.code)))
				r.StatusCode = test.status
				return r, nil
			}, nil)
			before := service.State()
			rows, err := c.Recommendations(context.Background(), 1)
			if err != test.want || rows != nil || strings.Contains(fmt.Sprint(err), "PRIVATE_SYNTHETIC") || before != service.State() {
				t.Fatal("recommendation failure escaped mapping or changed account scope", err)
			}
		})
	}
	for _, body := range []string{"  <html>synthetic verification</html>", `{"code":0,"data":{"item":[]}}`} {
		c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
			r := response([]byte(body))
			r.Header.Set("Content-Type", "text/html; charset=utf-8")
			return r, nil
		}, nil)
		if _, err := c.Recommendations(context.Background(), 1); err != domain.VerificationRequired {
			t.Fatal("HTML recommendation response not stopped", err)
		}
	}
	c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
		return nil, errors.New("PRIVATE_SYNTHETIC_NETWORK")
	}, nil)
	if _, err := c.Recommendations(context.Background(), 1); err != domain.Network {
		t.Fatal("recommendation network failure escaped safe mapping", err)
	}
}

func TestRecommendationsRejectInvalidAndRetiredCallsBeforeFeed(t *testing.T) {
	var calls atomic.Int32
	c, service := recommendationClient(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return response(envelope(map[string]any{"item": []any{}})), nil
	}, nil)
	if _, err := c.Recommendations(context.Background(), 0); err != domain.Invalid {
		t.Fatal("zero recommendation index accepted", err)
	}
	if _, err := c.Recommendations(nil, 1); err != domain.Invalid {
		t.Fatal("nil recommendation context accepted", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Recommendations(ctx, 1); err != domain.Canceled {
		t.Fatal("canceled recommendation admitted", err)
	}
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if _, err := c.Recommendations(expired, 1); err != domain.Timeout {
		t.Fatal("expired recommendation admitted", err)
	}
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0}]}`))
	if err := service.Activate(7, material); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Recommendations(context.Background(), 1); err != domain.Canceled {
		t.Fatal("retired guest client used the new account", err)
	}
	c.Close()
	if _, err := c.Recommendations(context.Background(), 1); err != domain.Closed || calls.Load() != 0 {
		t.Fatal("closed/invalid recommendation performed feed I/O", err)
	}
}

func TestRecommendationsLateCloseCannotInstallCoverOrPublish(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	c, _ := recommendationClient(t, func(*http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return response(envelope(map[string]any{"item": []any{recommendationRow("BV0000000001")}})), nil
	}, nil)
	done := make(chan error, 1)
	go func() { _, err := c.Recommendations(context.Background(), 1); done <- err }()
	<-entered
	c.Close()
	close(release)
	if err := <-done; err != domain.Canceled && err != domain.Closed {
		t.Fatal("closed recommendation published late result", err)
	}
	if len(c.urls) != 0 {
		t.Fatal("closed recommendation installed cover")
	}
}

func TestRecommendationFeedOwnsCanceledColdPreparationUntilItReturns(t *testing.T) {
	for _, heldPath := range []string{"/x/web-interface/nav", "/x/frontend/finger/spi"} {
		for _, mode := range []string{"route", "close"} {
			t.Run(mode+heldPath, func(t *testing.T) {
				entered, release := make(chan context.Context, 1), make(chan struct{})
				unlock := sync.OnceFunc(func() { close(release) })
				var held atomic.Bool
				var httpCalls, navCalls, spiCalls, feedCalls, coverCalls atomic.Int32
				service := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
					httpCalls.Add(1)
					if req.URL.Scheme != "https" || req.URL.Host != "api.bilibili.com" || req.Method != http.MethodGet {
						t.Error("cold recommendation preparation left its fixed API boundary")
					}
					if req.URL.Path == heldPath && held.CompareAndSwap(false, true) {
						entered <- req.Context()
						<-release // Model an HTTP implementation that ignores cancellation.
					}
					switch req.URL.Path {
					case "/x/web-interface/nav":
						navCalls.Add(1)
						return response(envelope(map[string]any{"isLogin": false, "wbi_img": map[string]any{"img_url": "https://keys.example.test/0123456789abcdef0123456789abcdef.png", "sub_url": "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}})), nil
					case "/x/frontend/finger/spi":
						spiCalls.Add(1)
						return response(envelope(map[string]any{"b_3": "SYNTHETIC_GUEST"})), nil
					case recommendationPath:
						feedCalls.Add(1)
						if req.URL.Query().Get("fresh_idx") != "1" || req.URL.Query().Get("fresh_idx_1h") != "1" {
							t.Error("canceled first load consumed the initial cursor")
						}
						return response(envelope(map[string]any{"item": []any{recommendationRow("BV0000000001")}})), nil
					default:
						t.Error("cold recommendation used an unrelated preparation route")
						return nil, domain.Network
					}
				}))
				scope, err := service.Bind()
				if err != nil {
					t.Fatal(err)
				}
				c := New(scope, roundTripFunc(func(*http.Request) (*http.Response, error) {
					coverCalls.Add(1)
					return nil, domain.Network
				}))
				feed, err := domain.NewRecommendationFeed(c)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					unlock()
					feed.Close()
					select {
					case <-feed.Done():
					case <-time.After(5 * time.Second):
						t.Error("cold recommendation worker did not join")
					}
					c.Close()
					service.Close()
					select {
					case <-service.Done():
					case <-time.After(5 * time.Second):
						t.Error("cold recommendation transport did not join")
					}
				})
				poll := func(condition func() bool) {
					t.Helper()
					ticker := time.NewTicker(time.Millisecond)
					defer ticker.Stop()
					deadline := time.NewTimer(5 * time.Second)
					defer deadline.Stop()
					for !condition() {
						select {
						case <-ticker.C:
						case <-deadline.C:
							t.Fatal("cold recommendation condition did not complete")
						}
					}
				}
				if err := feed.Start(context.Background()); err != nil || httpCalls.Load() != 0 {
					t.Fatal("starting recommendation feed performed I/O", err)
				}
				if err := feed.EnsureLoaded(); err != nil {
					t.Fatal(err)
				}
				var requestCtx context.Context
				select {
				case requestCtx = <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("recommendation did not enter cold preparation")
				}
				before := httpCalls.Load()
				actionDone := make(chan struct{})
				go func() {
					if mode == "close" {
						feed.Close()
					} else {
						feed.LeaveRoute()
					}
					close(actionDone)
				}()
				select {
				case <-actionDone:
				case <-time.After(time.Second):
					t.Fatal("retiring recommendations blocked on held preparation")
				}
				select {
				case <-requestCtx.Done():
				case <-time.After(time.Second):
					t.Fatal("feed cancellation did not reach cold HTTP preparation")
				}
				if mode == "route" {
					for range 3 {
						if err := feed.EnsureLoaded(); err != nil {
							t.Fatal(err)
						}
						feed.Tick()
					}
				}
				select {
				case <-feed.Done():
					t.Fatal("feed released ownership before cold HTTP returned")
				default:
				}
				if metrics := feed.Metrics(); metrics.Calls != 1 || metrics.Active != 1 || metrics.Peak != 1 || httpCalls.Load() != before || feedCalls.Load() != 0 {
					t.Fatal("held obsolete preparation admitted overlapping work", metrics)
				}
				unlock()
				if mode == "close" {
					// Close must join the real source without needing another UI tick.
					select {
					case <-feed.Done():
					case <-time.After(5 * time.Second):
						t.Fatal("closed feed needed a UI tick to join cold preparation")
					}
					if state := feed.State(); state.Phase != domain.RecommendationClosed || len(state.Videos) != 0 {
						t.Fatal("closed feed published obsolete preparation", state)
					}
				} else {
					poll(func() bool { return feed.Metrics().Active == 0 })
					// Drain completion and allow any automatic readmission to become
					// observable before the next explicit EnsureLoaded call.
					quietUntil := time.Now().Add(20 * time.Millisecond)
					poll(func() bool { feed.Tick(); return !time.Now().Before(quietUntil) })
					if state := feed.State(); state.Phase != domain.RecommendationInitial || len(state.Videos) != 0 || state.Error != domain.None || feed.Metrics().Calls != 1 {
						t.Fatal("late preparation published or automatically restarted", state)
					}
				}
				c.mu.Lock()
				registered := len(c.urls)
				c.mu.Unlock()
				if registered != 0 || feedCalls.Load() != 0 || coverCalls.Load() != 0 || httpCalls.Load() != before {
					t.Fatal("canceled cold preparation continued I/O or registered covers")
				}
				if mode == "route" {
					if err := feed.EnsureLoaded(); err != nil {
						t.Fatal(err)
					}
					poll(func() bool { feed.Tick(); return feed.State().Phase == domain.RecommendationReady })
					state, metrics := feed.State(), feed.Metrics()
					wantNav, wantSPI := int32(2), int32(1)
					if heldPath == "/x/frontend/finger/spi" {
						wantNav, wantSPI = 1, 2
					}
					if len(state.Videos) != 1 || state.Videos[0].ID != "BV0000000001" || state.Videos[0].CoverID == "" || metrics.Calls != 2 || metrics.Active != 0 || metrics.Peak != 1 || feedCalls.Load() != 1 || navCalls.Load() != wantNav || spiCalls.Load() != wantSPI || coverCalls.Load() != 0 {
						t.Fatal("explicit return failed to load first batch after draining cold preparation", state, metrics)
					}
				}
			})
		}
	}
}

func TestAccountAvatarSurvivesCreatorEvictionUntilReplaced(t *testing.T) {
	c, _ := recommendationClient(t, nil, nil)
	id := c.SetAccountAvatar("//i2.hdslb.com/bfs/face/me.jpg")
	for i := range 1002 {
		c.rememberAvatar(fmt.Sprintf("//i2.hdslb.com/bfs/face/%d.jpg", i))
	}
	if id == "" || c.urls[id] == "" {
		t.Fatal("lost active account avatar")
	}
	if c.SetAccountAvatar("invalid") != "" || c.urls[id] != "" {
		t.Fatal("retained old avatar")
	}
}
