package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"my-bilibili/internal/adapters/bilibili/sessiondata"
	"my-bilibili/internal/catalog"
)

const recommendationPath = "/x/web-interface/wbi/index/top/feed/rcmd"
const spiPath = "/x/frontend/finger/spi"
const recommendationSPI = `{"code":0,"data":{"b_3":"SYNTHETIC_FEED_IDENTITY","b_4":"IGNORED_SYNTHETIC_B4","b_nut":"IGNORED_SYNTHETIC_NUT"}}`
const recommendationOK = `{"code":0,"data":{"item":[]}}`

func recommendationParams() url.Values {
	return url.Values{"fresh_idx": {"1"}, "fresh_idx_1h": {"1"}, "ps": {"12"}}
}

func preloadRecommendationScope(c *Client, s *Scope) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	s.keys = keyset{mixin: imgKey, expires: now.Add(15 * time.Minute)}
	s.recommendationIdentity = anonymousIdentity{buvid3: "SYNTHETIC_FEED_IDENTITY", expires: now.Add(15 * time.Minute)}
}

func TestRecommendationsRouteAndUnsignedInputAllowlist(t *testing.T) {
	for _, item := range []struct{ ps, index string }{{"1", "1"}, {"18", "18446744073709551615"}} {
		params := recommendationParams()
		params.Set("ps", item.ps)
		params.Set("fresh_idx", item.index)
		params.Set("fresh_idx_1h", item.index)
		params.Set("fresh_type", "4")
		params.Set("version", "1")
		var calls atomic.Int32
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			q := req.URL.Query()
			if req.URL.Path != recommendationPath || len(q) != 7 || q.Get("ps") != item.ps || q.Get("fresh_idx") != item.index || q.Get("fresh_idx_1h") != item.index || q.Get("fresh_type") != "4" || q.Get("version") != "1" || q.Get("wts") == "" || len(q.Get("w_rid")) != 32 {
				t.Error("feed route lost its fixed parameters, unsigned uint64 index, or WBI signature")
			}
			return response(recommendationOK), nil
		})
		s := bind(t, c)
		preloadRecommendationScope(c, s)
		if _, err := s.JSON(context.Background(), Recommendations, params); err != nil || calls.Load() != 1 {
			t.Fatal("valid feed request was rejected or duplicated", err)
		}
	}
	var calls atomic.Int32
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return response(recommendationOK), nil
	})
	s := bind(t, c)
	for _, item := range []struct{ field, value string }{
		{"ps", ""}, {"ps", "0"}, {"ps", "19"}, {"ps", "256"}, {"ps", "+1"}, {"ps", "1.0"},
		{"fresh_type", "1"}, {"version", "2"}, {"fresh_idx", ""}, {"fresh_idx", "0"},
		{"fresh_idx", "-1"}, {"fresh_idx", "+1"}, {"fresh_idx", "1.0"}, {"fresh_idx", " 1"},
		{"fresh_idx", "18446744073709551616"}, {"fresh_idx", "111111111111111111111"},
		{"fresh_idx_1h", ""}, {"fresh_idx_1h", "0"}, {"fresh_idx_1h", "2"},
		{"wts", "1"}, {"w_rid", "unsigned"}, {"url", "https://synthetic.invalid/"},
		{"keyword", "synthetic"}, {"bvid", syntheticBV}, {"SESSDATA", private},
	} {
		params := recommendationParams()
		params.Set(item.field, item.value)
		if _, err := s.JSON(context.Background(), Recommendations, params); err != catalog.Invalid {
			t.Fatalf("invalid %s input accepted: %v", item.field, err)
		}
	}
	for _, field := range []string{"ps", "fresh_idx", "fresh_idx_1h", "fresh_type", "version"} {
		for _, values := range [][]string{nil, {"1", "1"}} {
			params := recommendationParams()
			params[field] = values
			if _, err := s.JSON(context.Background(), Recommendations, params); err != catalog.Invalid {
				t.Fatalf("non-single %s input accepted: %v", field, err)
			}
		}
	}
	for _, field := range []string{"ps", "fresh_idx", "fresh_idx_1h"} {
		params := recommendationParams()
		delete(params, field)
		if _, err := s.JSON(context.Background(), Recommendations, params); err != catalog.Invalid {
			t.Fatalf("missing %s accepted: %v", field, err)
		}
	}
	if _, err := s.Protobuf(context.Background(), Recommendations, recommendationParams()); err != catalog.Invalid || calls.Load() != 0 {
		t.Fatal("rejected feed input reached preparation or HTTP")
	}
}

func TestRecommendationsSignedInUsesOnlyBoundSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var paths []string
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		if got, ok := req.Context().Deadline(); !ok || !got.Equal(deadline) {
			t.Error("signed-in recommendation work outlived its caller")
		}
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "api.bilibili.com" ||
			req.Header.Get("Cookie") != "SESSDATA="+private+"%2F" || req.Header.Get("Authorization") != "" {
			t.Error("signed-in recommendations used the wrong identity or destination")
		}
		switch req.URL.Path {
		case "/x/web-interface/nav":
			return response(signedNav), nil
		case recommendationPath:
			q := req.URL.Query()
			if len(q) != 7 || q.Get("fresh_idx") != fmt.Sprint(len(paths)-1) || q.Get("fresh_idx_1h") != q.Get("fresh_idx") || len(q.Get("w_rid")) != 32 {
				t.Error("signed-in recommendations lost the batch index or signature")
			}
			return response(recommendationOK), nil
		default:
			t.Error("signed-in recommendations requested guest or browser preparation")
			return nil, catalog.Invalid
		}
	})
	if err := c.Activate(7, testMaterial()); err != nil {
		t.Fatal(err)
	}
	s := bind(t, c)
	s.browser = browserState{cookies: []browserCookie{{name: "buvid3", value: "SYNTHETIC_SEARCH"}}}
	before := s.State()
	for _, index := range []string{"1", "2"} {
		params := recommendationParams()
		params.Set("fresh_idx", index)
		params.Set("fresh_idx_1h", index)
		if body, err := s.JSON(ctx, Recommendations, params); err != nil || string(body) != recommendationOK {
			t.Fatal("signed-in discovery failed", err)
		}
	}
	if !reflect.DeepEqual(paths, []string{"/x/web-interface/nav", recommendationPath, recommendationPath}) || s.State() != before ||
		s.preparing != nil || s.recommendationIdentity != (anonymousIdentity{}) {
		t.Fatal("signed-in refresh changed identity or repeated preparation")
	}
}

func TestRecommendationsSignedInFailures(t *testing.T) {
	for _, path := range []string{"/x/web-interface/nav", recommendationPath} {
		for _, test := range []struct {
			name   string
			status int
			body   string
			want   catalog.Code
		}{
			{"unauthorized", 401, "", catalog.SessionExpired},
			{"logged out", 200, `{"code":-101}`, catalog.SessionExpired},
			{"restricted", 403, "", catalog.Restricted},
			{"rate limited", 429, "", catalog.RateLimited},
			{"verification", 200, `{"code":-352}`, catalog.VerificationRequired},
			{"challenge", 200, "<html></html>", catalog.VerificationRequired},
			{"malformed", 200, `{"code":-101,"code":0}`, catalog.InvalidResponse},
		} {
			t.Run(path+"/"+test.name, func(t *testing.T) {
				calls := 0
				c := testClient(t, func(req *http.Request) (*http.Response, error) {
					calls++
					if req.URL.Path != path || req.Header.Get("Cookie") == "" {
						t.Error("unexpected fallback or dependent request")
					}
					r := response(test.body)
					r.StatusCode = test.status
					return r, nil
				})
				if err := c.Activate(7, testMaterial()); err != nil {
					t.Fatal(err)
				}
				s := bind(t, c)
				if path == recommendationPath {
					s.keys = keyset{mixin: imgKey, expires: c.now().Add(time.Hour)}
				}
				before := c.State()
				if body, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != test.want || body != nil || calls != 1 {
					t.Fatalf("got %v after %d calls, want %v after one", err, calls, test.want)
				}
				if test.want == catalog.SessionExpired {
					if state := c.State(); state.Authenticated || state.ExpiredEpoch != 7 || !s.State().Closed || s.Context().Err() == nil {
						t.Fatal("expired feed left the authenticated scope active")
					}
				} else if c.State() != before || s.Context().Err() != nil {
					t.Fatal("non-expiry feed failure revoked a session")
				}
			})
		}
	}
}

func TestRecommendationsLocalExpiryStopsBeforeHTTP(t *testing.T) {
	now := time.Now()
	material, err := sessiondata.Parse([]string{"SESSDATA=SYNTHETIC; Domain=bilibili.com; Path=/; Max-Age=60"}, now)
	if err != nil {
		t.Fatal(err)
	}
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Error("expired account reached the service")
		return nil, catalog.Invalid
	})
	if err := c.Activate(7, material); err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return now.Add(time.Minute) }
	s := bind(t, c)
	if _, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != catalog.SessionExpired || !s.State().Closed || c.State().ExpiredEpoch != 7 {
		t.Fatal("expired local session left an active account", err)
	}
}

func TestRecommendationsLocalExpiryCannotRevokeReplacement(t *testing.T) {
	now := time.Now()
	material, err := sessiondata.Parse([]string{"SESSDATA=SYNTHETIC; Domain=bilibili.com; Path=/; Max-Age=60"}, now)
	if err != nil {
		t.Fatal(err)
	}
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Error("checking session lifetime performed HTTP")
		return nil, catalog.Invalid
	})
	if err := c.Activate(7, material); err != nil {
		t.Fatal(err)
	}
	old := bind(t, c)
	c.now = func() time.Time {
		if err := c.Activate(8, testMaterial()); err != nil {
			t.Fatal(err)
		}
		return now.Add(time.Minute)
	}
	if old.ExpireIfNeeded() || c.State().AccountEpoch != 8 || c.State().ExpiredEpoch != 0 {
		t.Fatal("late local expiry affected the replacement session")
	}
}

func TestRecommendationsLocalExpiryRejectsLateSuccess(t *testing.T) {
	for _, path := range []string{"/x/web-interface/nav", recommendationPath} {
		t.Run(path, func(t *testing.T) {
			now := time.Now()
			material, err := sessiondata.Parse([]string{
				"SESSDATA=SYNTHETIC; Domain=bilibili.com; Path=/",
				"bili_jct=SYNTHETIC; Domain=bilibili.com; Path=/; Max-Age=60",
			}, now)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			c := testClient(t, func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path != path || len(req.Cookies()) != 2 {
					t.Error("unexpected route or incomplete signed-in request")
				}
				now = now.Add(time.Minute)
				if path == recommendationPath {
					return response(recommendationOK), nil
				}
				return response(signedNav), nil
			})
			c.now = func() time.Time { return now }
			if err := c.Activate(7, material); err != nil {
				t.Fatal(err)
			}
			s := bind(t, c)
			var body []byte
			if path == recommendationPath {
				s.keys = keyset{mixin: imgKey, expires: now.Add(time.Hour)}
				body, err = s.JSON(context.Background(), Recommendations, recommendationParams())
			} else {
				// Observe preparation before the next request can detect expiry itself.
				err = s.prepareRecommendations(context.Background())
			}
			if err != catalog.SessionExpired || body != nil || calls != 1 {
				t.Fatalf("got %v after %d calls, want session expiry after one", err, calls)
			}
			if state := c.State(); state.Authenticated || state.ExpiredEpoch != 7 || !s.State().Closed || s.Context().Err() == nil {
				t.Fatal("in-flight expiry left the signed-in scope active")
			}
		})
	}
}

func TestRecommendationsCanceledResponseCannotExpireAccount(t *testing.T) {
	for _, transition := range []string{"leave", "replace"} {
		t.Run(transition, func(t *testing.T) {
			entered := make(chan struct{})
			release, open := latch()
			defer open()
			c := testClient(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/x/web-interface/nav" {
					return response(signedNav), nil
				}
				close(entered)
				<-release
				return response(`{"code":-101}`), nil
			})
			if err := c.Activate(7, testMaterial()); err != nil {
				t.Fatal(err)
			}
			scope := bind(t, c)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := scope.JSON(ctx, Recommendations, recommendationParams())
				result <- err
			}()
			await(t, entered)
			if transition == "leave" {
				cancel()
			} else if err := c.Activate(8, testMaterial()); err != nil {
				t.Fatal(err)
			}
			current := c.State()
			open()
			if err := await(t, result); err != catalog.Canceled || c.State() != current {
				t.Fatal("late feed changed the current account", err)
			}
		})
	}
}

func TestRecommendationsColdPreparationIdentityAndDeadlineIsolation(t *testing.T) {
	type contextKey struct{}
	parent, cancel := context.WithTimeout(context.WithValue(context.Background(), contextKey{}, "synthetic attempt"), time.Second)
	defer cancel()
	deadline, _ := parent.Deadline()
	var paths []string
	var bodies []*observedBody
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		got, ok := req.Context().Deadline()
		if !ok || !got.Equal(deadline) || req.Context().Value(contextKey{}) != "synthetic attempt" {
			t.Error("feed preparation or endpoint escaped its caller context")
		}
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "api.bilibili.com" || req.URL.User != nil || req.Header.Get("Referer") != publicReferer || req.Header.Get("User-Agent") != publicUserAgent || req.Header.Get("Authorization") != "" {
			t.Error("feed request left its fixed public API boundary")
		}
		result := response(recommendationOK)
		switch req.URL.Path {
		case "/x/web-interface/nav":
			result = response(anonymousNav)
		case spiPath:
			result = response(recommendationSPI)
		case recommendationPath:
			if req.Header.Get("Cookie") != "buvid3=SYNTHETIC_FEED_IDENTITY" || len(req.Cookies()) != 1 {
				t.Error("feed attached cookies other than its dedicated anonymous buvid3")
			}
		default:
			t.Error("feed started an unplanned route or browser bootstrap")
		}
		if req.URL.Path != recommendationPath && (req.Header.Get("Cookie") != "" || len(req.URL.Query()) != 0) {
			t.Error("anonymous cold preparation carried cookies or query parameters")
		}
		result.Header["Set-Cookie"] = []string{browserLine, "b_nut=IGNORED; Domain=bilibili.com; Path=/"}
		bodies = append(bodies, result.Body.(*observedBody))
		return result, nil
	})
	c.now = func() time.Time { return time.Unix(1700000000, 0) }
	s := bind(t, c)
	// An unrelated Search identity must neither supply nor absorb feed cookies.
	s.browser = browserState{cookies: []browserCookie{{name: "buvid3", value: "SYNTHETIC_SEARCH_IDENTITY"}, {name: "b_nut", value: "SYNTHETIC_SEARCH_NUT"}}}
	before := s.browser
	if _, err := s.JSON(parent, Recommendations, recommendationParams()); err != nil {
		t.Fatal("controlled cold feed failed", err)
	}
	if !reflect.DeepEqual(paths, []string{"/x/web-interface/nav", spiPath, recommendationPath}) || !reflect.DeepEqual(s.browser, before) || s.preparing != nil {
		t.Fatal("cold feed changed Search preparation or performed extra work")
	}
	if s.recommendationIdentity.buvid3 != "SYNTHETIC_FEED_IDENTITY" || !s.recommendationIdentity.expires.Equal(time.Unix(1700000900, 0)) {
		t.Fatal("anonymous feed identity was not cached for exactly 15 minutes")
	}
	for _, body := range bodies {
		if body.closed.Load() != 1 {
			t.Fatal("cold preparation body was not closed exactly once")
		}
	}
}

func TestRecommendationsIdentityTTLReusesKeysAndClearsOnRetire(t *testing.T) {
	var now atomic.Int64
	now.Store(1700000000)
	var navs, spis, feeds atomic.Int32
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/nav":
			navs.Add(1)
			return response(anonymousNav), nil
		case spiPath:
			spis.Add(1)
			return response(recommendationSPI), nil
		case recommendationPath:
			feeds.Add(1)
		default:
			t.Error("cached feed touched another route")
		}
		return response(recommendationOK), nil
	})
	c.now = func() time.Time { return time.Unix(now.Load(), 0) }
	s := bind(t, c)
	// Keys obtained by an earlier P0 call are reusable without another nav.
	s.keys = keyset{mixin: imgKey, expires: time.Unix(1700001800, 0)}
	request := func() {
		t.Helper()
		if _, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != nil {
			t.Fatal("controlled cached feed failed", err)
		}
	}
	request()
	now.Store(1700000899)
	request()
	if navs.Load() != 0 || spis.Load() != 1 || feeds.Load() != 2 {
		t.Fatal("unexpired feed identity or preloaded WBI keys were not reused")
	}
	now.Store(1700000900)
	request()
	if navs.Load() != 0 || spis.Load() != 2 || feeds.Load() != 3 {
		t.Fatal("feed identity did not expire at the 15-minute boundary independently of WBI")
	}
	now.Store(1700001800)
	request()
	if navs.Load() != 1 || spis.Load() != 3 || feeds.Load() != 4 {
		t.Fatal("expired WBI/identity were reused or preparation duplicated")
	}
	old := s
	if c.Activate(7, testMaterial()) != nil {
		t.Fatal("synthetic activation failed")
	}
	if old.keys.mixin != "" || old.recommendationIdentity != (anonymousIdentity{}) || old.preparing != nil || len(old.browser.cookies) != 0 {
		t.Fatal("retired anonymous scope retained preparation")
	}
	c.Revoke(7)
	s = bind(t, c)
	request()
	if navs.Load() != 2 || spis.Load() != 4 || feeds.Load() != 5 {
		t.Fatal("replacement anonymous scope reused retired preparation")
	}
}

func TestRecommendationsRejectInvalidSPIBeforeFeed(t *testing.T) {
	for _, value := range []any{nil, 17, "", "has space", "line\nbreak", "tab\tvalue", "semicolon;value", "quote\"value", "界", strings.Repeat("a", 1025)} {
		t.Run(fmt.Sprintf("%T-%d", value, len(fmt.Sprint(value))), func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"b_3": value}})
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			c := testClient(t, func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.URL.Path != spiPath {
					t.Error("invalid SPI reached dependent feed")
				}
				return response(string(body)), nil
			})
			s := bind(t, c)
			s.keys = keyset{mixin: imgKey, expires: time.Now().Add(time.Hour)}
			if data, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != catalog.InvalidResponse || data != nil || calls.Load() != 1 || s.recommendationIdentity != (anonymousIdentity{}) {
				t.Fatal("invalid anonymous cookie was accepted or retried", err)
			}
		})
	}
}

func TestRecommendationsAttemptCancellationRejectsLatePreparationAndFeed(t *testing.T) {
	for _, path := range []string{"/x/web-interface/nav", spiPath, recommendationPath} {
		for _, cause := range []string{"caller", "deadline", "scope"} {
			for _, lateError := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/error=%t", path, cause, lateError), func(t *testing.T) {
					release, open := latch()
					defer open()
					entered := make(chan context.Context, 1)
					var calls atomic.Int32
					var body *observedBody
					c := testClient(t, func(req *http.Request) (*http.Response, error) {
						calls.Add(1)
						if req.URL.Path == path {
							entered <- req.Context()
							<-release // Deliberately ignore cancellation until the fixture releases ownership.
							if lateError {
								return nil, errors.New(private)
							}
						}
						result := response(recommendationOK)
						switch req.URL.Path {
						case "/x/web-interface/nav":
							result = response(anonymousNav)
						case spiPath:
							result = response(recommendationSPI)
						case recommendationPath:
						default:
							t.Error("canceled feed reached an unplanned route")
						}
						if req.URL.Path == path {
							body = result.Body.(*observedBody)
						}
						return result, nil
					})
					s := bind(t, c)
					ctx, cancel := context.WithCancel(context.Background())
					if cause == "deadline" {
						cancel()
						ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
					}
					defer cancel()
					result := make(chan error, 1)
					go func() { _, err := s.JSON(ctx, Recommendations, recommendationParams()); result <- err }()
					work := await(t, entered)
					switch cause {
					case "caller":
						cancel()
					case "scope":
						if c.Activate(7, testMaterial()) != nil {
							t.Fatal("synthetic scope replacement failed")
						}
					}
					await(t, work.Done())
					select {
					case <-result:
						t.Fatal("feed caller abandoned a held attempt-bound transport")
					default:
					}
					c.mu.Lock()
					beforeKeys, beforeIdentity := s.keys, s.recommendationIdentity
					c.mu.Unlock()
					beforeCalls := calls.Load()
					open()
					want := catalog.Canceled
					if cause == "deadline" {
						want = catalog.Timeout
					}
					if err := await(t, result); err != want {
						t.Fatalf("late completion changed cancellation category: got %v want %v", err, want)
					}
					if calls.Load() != beforeCalls || s.keys != beforeKeys || s.recommendationIdentity != beforeIdentity || s.preparing != nil || len(s.browser.cookies) != 0 || len(c.slots) != 0 {
						t.Fatal("late completion published preparation, started dependent work, or leaked a slot")
					}
					if body != nil && body.closed.Load() != 1 {
						t.Fatal("late response body leaked")
					}
					if cause == "scope" {
						current := bind(t, c)
						if current.keys.mixin != "" || current.recommendationIdentity != (anonymousIdentity{}) || !s.State().Closed {
							t.Fatal("retired feed installed data into replacement scope")
						}
					}
				})
			}
		}
	}
}

func TestRecommendationsCancelDoesNotJoinOrCancelIndependentSearchPreparation(t *testing.T) {
	t.Run("guest", func(t *testing.T) { checkIndependentSearchPreparation(t, false) })
	t.Run("signed in", func(t *testing.T) { checkIndependentSearchPreparation(t, true) })
}

func checkIndependentSearchPreparation(t *testing.T, signedIn bool) {
	feedRelease, releaseFeed := latch()
	defer releaseFeed()
	searchRelease, releaseSearch := latch()
	defer releaseSearch()
	feedEntered, searchEntered := make(chan context.Context, 1), make(chan context.Context, 1)
	var navs, homes, searches, spis, feeds atomic.Int32
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/nav":
			if navs.Add(1) == 1 {
				feedEntered <- req.Context()
				<-feedRelease
			} else {
				searchEntered <- req.Context()
				<-searchRelease
			}
			if signedIn {
				return response(signedNav), nil
			}
			return response(anonymousNav), nil
		case "/":
			homes.Add(1)
			result := response("synthetic browser")
			result.Header.Set("Set-Cookie", browserLine)
			return result, nil
		case "/x/web-interface/wbi/search/type":
			searches.Add(1)
		case spiPath:
			spis.Add(1)
		case recommendationPath:
			feeds.Add(1)
		default:
			t.Error("unplanned concurrent preparation route")
		}
		return response(recommendationOK), nil
	})
	if signedIn {
		if err := c.Activate(7, testMaterial()); err != nil {
			t.Fatal(err)
		}
	}
	s := bind(t, c)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feedDone, searchDone := make(chan error, 1), make(chan error, 1)
	go func() { _, err := s.JSON(ctx, Recommendations, recommendationParams()); feedDone <- err }()
	feedWork := await(t, feedEntered)
	c.mu.Lock()
	feedStartedDetached := s.preparing != nil
	c.mu.Unlock()
	if feedStartedDetached {
		t.Fatal("feed created detached P0 preparation")
	}
	go func() { _, err := s.JSON(context.Background(), Search, searchParams()); searchDone <- err }()
	searchWork := await(t, searchEntered)
	c.mu.Lock()
	searchPreparation := s.preparing
	var searchNeeds preparationNeed
	if searchPreparation != nil {
		searchNeeds = searchPreparation.needs
	}
	c.mu.Unlock()
	if searchPreparation == nil || searchNeeds != wbiPreparation|browserPreparation {
		t.Fatal("independent Search did not own its normal preparation")
	}
	cancel()
	await(t, feedWork.Done())
	if searchWork.Err() != nil {
		t.Fatal("canceling feed canceled independent Search preparation")
	}
	// Search completes while the canceled feed's RoundTripper still owns its call.
	releaseSearch()
	if err := await(t, searchDone); err != nil {
		t.Fatal("independent Search could not finish", err)
	}
	c.mu.Lock()
	keysBefore := s.keys
	preparationUnchanged := s.preparing == searchPreparation && searchPreparation.needs == searchNeeds
	c.mu.Unlock()
	if !preparationUnchanged || !keysBefore.usable(c.now()) || len(s.browser.cookies) != 1 {
		t.Fatal("feed modified or extended Search preparation")
	}
	releaseFeed()
	if err := await(t, feedDone); err != catalog.Canceled || s.keys != keysBefore || s.recommendationIdentity != (anonymousIdentity{}) || navs.Load() != 2 || homes.Load() != 1 || searches.Load() != 1 || spis.Load() != 0 || feeds.Load() != 0 {
		t.Fatal("late feed affected Search state or continued to dependent requests", err)
	}
}

func TestRecommendationsHTTP200HTMLDetectionIsRouteScoped(t *testing.T) {
	for _, html := range []struct{ name, contentType, body string }{
		{"HTML media type", "text/html; charset=utf-8", recommendationOK},
		{"HTML mixed case", "Text/HTML; charset=UTF-8", recommendationOK},
		{"HTML body", "application/json", " \r\n\t<html>synthetic challenge</html>"},
	} {
		for _, path := range []string{"/x/web-interface/nav", spiPath, recommendationPath} {
			t.Run(html.name+path, func(t *testing.T) {
				var calls atomic.Int32
				c := testClient(t, func(req *http.Request) (*http.Response, error) {
					calls.Add(1)
					result := response(recommendationOK)
					switch req.URL.Path {
					case "/x/web-interface/nav":
						result = response(anonymousNav)
					case spiPath:
						result = response(recommendationSPI)
					}
					if req.URL.Path == path {
						result = response(html.body)
						result.Header.Set("Content-Type", html.contentType)
					}
					return result, nil
				})
				s := bind(t, c)
				wantCalls := int32(1)
				if path == spiPath {
					wantCalls = 2
				} else if path == recommendationPath {
					wantCalls = 3
				}
				if body, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != catalog.VerificationRequired || body != nil || calls.Load() != wantCalls {
					t.Fatal("HTML verification was hidden, retried, or followed by dependent requests", err)
				}
			})
		}
	}
	for _, route := range []Route{Detail, Search, PlayURL, DanmakuSegment} {
		t.Run(fmt.Sprintf("P0-%d", route), func(t *testing.T) {
			var calls atomic.Int32
			c := testClient(t, func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				result := response(" \n<html>synthetic challenge</html>")
				result.Header.Set("Content-Type", "text/html; charset=utf-8")
				return result, nil
			})
			s := bind(t, c)
			preloadRecommendationScope(c, s)
			s.browser = browserState{cookies: []browserCookie{{name: "buvid3", value: "SYNTHETIC_SEARCH"}}}
			params := detailParams()
			if route == Search {
				params = searchParams()
			} else if route == PlayURL {
				params = playParams()
			}
			var data []byte
			var err error
			if route == DanmakuSegment {
				data, err = s.Protobuf(context.Background(), route, url.Values{"oid": {"123"}, "segment_index": {"1"}})
			} else {
				data, err = s.JSON(context.Background(), route, params)
			}
			if err != catalog.InvalidResponse || data != nil || calls.Load() != 1 {
				t.Fatal("feed HTML classification changed a P0 route", err)
			}
		})
	}
}

type recommendationUnreadBody struct {
	reads, closes atomic.Int32
}

func (b *recommendationUnreadBody) Read([]byte) (int, error) {
	b.reads.Add(1)
	return 0, errors.New(private)
}

func (b *recommendationUnreadBody) Close() error {
	b.closes.Add(1)
	return nil
}

func TestRecommendationsDeclaredHTMLClosesWithoutReading(t *testing.T) {
	for _, path := range []string{"/x/web-interface/nav", spiPath, recommendationPath} {
		t.Run(path, func(t *testing.T) {
			body := new(recommendationUnreadBody)
			var calls atomic.Int32
			c := testClient(t, func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.URL.Path != path {
					t.Error("declared HTML reached a dependent route")
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: body}, nil
			})
			s := bind(t, c)
			if path != "/x/web-interface/nav" {
				s.keys = keyset{mixin: imgKey, expires: time.Now().Add(time.Hour)}
			}
			if path == recommendationPath {
				preloadRecommendationScope(c, s)
			}
			if data, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != catalog.VerificationRequired || data != nil || body.reads.Load() != 0 || body.closes.Load() != 1 || calls.Load() != 1 {
				t.Fatal("declared HTML body was read, leaked, retried, or misclassified", err)
			}
		})
	}
}

func TestRecommendationsHTMLAndRestrictionCategoriesSurviveBodyFailures(t *testing.T) {
	for _, item := range []struct {
		name        string
		reader      func() io.Reader
		status      int
		closeErr    error
		contentType string
		want        catalog.Code
	}{
		{"oversized HTML prefix", func() io.Reader { return strings.NewReader(" \n<html>" + strings.Repeat("a", contractJSONLimit)) }, 200, nil, "application/json", catalog.VerificationRequired},
		{"truncated HTML prefix", func() io.Reader { return io.MultiReader(strings.NewReader(" \n<html>"), failingReader{}) }, 200, nil, "application/json", catalog.VerificationRequired},
		{"declared HTML close failure", func() io.Reader { return failingReader{} }, 200, errors.New(private), "text/html; charset=utf-8", catalog.VerificationRequired},
		{"HTTP rate close failure", func() io.Reader { return strings.NewReader(private) }, 429, errors.New(private), "", catalog.RateLimited},
		{"HTTP restricted close failure", func() io.Reader { return strings.NewReader(private) }, 403, errors.New(private), "", catalog.Restricted},
		{"HTTP login close failure", func() io.Reader { return strings.NewReader(private) }, 401, errors.New(private), "", catalog.LoginRequired},
	} {
		for _, path := range []string{"/x/web-interface/nav", spiPath, recommendationPath} {
			t.Run(item.name+path, func(t *testing.T) {
				body := &observedBody{Reader: item.reader(), closeErr: item.closeErr}
				var calls atomic.Int32
				c := testClient(t, func(req *http.Request) (*http.Response, error) {
					calls.Add(1)
					if req.URL.Path != path {
						t.Error("failed verification/restriction reached a dependent route")
					}
					return &http.Response{StatusCode: item.status, Header: http.Header{"Content-Type": {item.contentType}}, Body: body}, nil
				})
				s := bind(t, c)
				if path != "/x/web-interface/nav" {
					s.keys = keyset{mixin: imgKey, expires: time.Now().Add(time.Hour)}
				}
				if path == recommendationPath {
					preloadRecommendationScope(c, s)
				}
				data, err := s.JSON(context.Background(), Recommendations, recommendationParams())
				if err != item.want || data != nil || body.closed.Load() != 1 || calls.Load() != 1 {
					t.Fatalf("body failure changed verification/restriction category or leaked/retried: got %v want %v", err, item.want)
				}
				safeError(t, err)
			})
		}
	}
}

func TestRecommendationsSafeFailuresDoNotRetry(t *testing.T) {
	for _, item := range []struct {
		name   string
		status int
		body   string
		trip   error
		want   catalog.Code
	}{
		{"verification 352", 200, `{"code":-352}`, nil, catalog.VerificationRequired},
		{"verification 412", 200, `{"code":-412}`, nil, catalog.VerificationRequired},
		{"rate limited 509", 200, `{"code":-509}`, nil, catalog.RateLimited},
		{"restricted", 200, `{"code":-403}`, nil, catalog.Restricted},
		{"login", 200, `{"code":-101}`, nil, catalog.LoginRequired},
		{"server 500", 200, `{"code":-500}`, nil, catalog.ServiceUnavailable},
		{"server 503", 200, `{"code":-503}`, nil, catalog.ServiceUnavailable},
		{"voucher", 200, `{"code":0,"data":{"v_voucher":"SYNTHETIC_VOUCHER"}}`, nil, catalog.VerificationRequired},
		{"HTTP rate", 429, private, nil, catalog.RateLimited},
		{"HTTP restricted", 403, private, nil, catalog.Restricted},
		{"HTTP login", 401, private, nil, catalog.LoginRequired},
		{"HTTP server", 503, private, nil, catalog.ServiceUnavailable},
		{"redirect", 302, private, nil, catalog.InvalidResponse},
		{"network", 200, "", errors.New(private), catalog.Network},
		{"malformed", 200, private, nil, catalog.InvalidResponse},
		{"duplicate code", 200, `{"code":0,"code":0,"data":{}}`, nil, catalog.InvalidResponse},
		{"oversized", 200, recommendationOK + strings.Repeat(" ", contractJSONLimit), nil, catalog.InvalidResponse},
	} {
		for _, path := range []string{"/x/web-interface/nav", spiPath, recommendationPath} {
			t.Run(item.name+path, func(t *testing.T) {
				var calls atomic.Int32
				c := testClient(t, func(req *http.Request) (*http.Response, error) {
					calls.Add(1)
					if req.URL.Path != path {
						t.Error("failed attempt reached a dependent route")
					}
					if item.trip != nil {
						return nil, item.trip
					}
					result := response(item.body)
					result.StatusCode = item.status
					result.Header.Set("Location", "https://synthetic.invalid/"+private)
					return result, nil
				})
				s := bind(t, c)
				if path != "/x/web-interface/nav" {
					s.keys = keyset{mixin: imgKey, expires: time.Now().Add(time.Hour)}
				}
				if path == recommendationPath {
					preloadRecommendationScope(c, s)
				}
				before := s.State()
				data, err := s.JSON(context.Background(), Recommendations, recommendationParams())
				// Anonymous nav's -101 is the established successful WBI-key envelope;
				// this deliberately incomplete envelope still fails key validation.
				want := item.want
				if path == "/x/web-interface/nav" && item.name == "login" {
					want = catalog.InvalidResponse
				}
				if err != want || data != nil || calls.Load() != 1 || s.State() != before {
					t.Fatalf("unsafe failure mapping, implicit retry, or account change: got %v want %v", err, want)
				}
				safeError(t, err)
			})
		}
	}
}

func TestRecommendationsJSONBoundAndSharedQueue(t *testing.T) {
	t.Run("exact JSON bound", func(t *testing.T) {
		value := recommendationOK + strings.Repeat(" ", contractJSONLimit-len(recommendationOK))
		c := testClient(t, func(*http.Request) (*http.Response, error) { return response(value), nil })
		s := bind(t, c)
		preloadRecommendationScope(c, s)
		if body, err := s.JSON(context.Background(), Recommendations, recommendationParams()); err != nil || len(body) != contractJSONLimit {
			t.Fatal("feed rejected the exact 1 MiB JSON bound", err)
		}
	})
	t.Run("shared queue includes cold preparation", func(t *testing.T) {
		release, open := latch()
		defer open()
		entered := make(chan struct{}, contractConcurrency)
		var calls atomic.Int32
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			if req.URL.Path != "/x/web-interface/view" {
				t.Error("queued feed preparation bypassed the four shared API slots")
			}
			entered <- struct{}{}
			<-release
			return response(`{"code":0,"data":{}}`), nil
		})
		s := bind(t, c)
		results := make(chan error, contractConcurrency)
		for range contractConcurrency {
			go func() { _, err := s.JSON(context.Background(), Detail, detailParams()); results <- err }()
		}
		for range contractConcurrency {
			await(t, entered)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		if _, err := s.JSON(ctx, Recommendations, recommendationParams()); err != catalog.Timeout || calls.Load() != contractConcurrency || s.keys.mixin != "" || s.recommendationIdentity != (anonymousIdentity{}) || s.preparing != nil {
			t.Fatal("cold feed queue extended its deadline, started preparation, or bypassed the shared limit", err)
		}
		open()
		for range contractConcurrency {
			if err := await(t, results); err != nil {
				t.Fatal("independent request failed after shared queue release", err)
			}
		}
		if len(c.slots) != 0 {
			t.Fatal("shared API permit leaked")
		}
	})
}
