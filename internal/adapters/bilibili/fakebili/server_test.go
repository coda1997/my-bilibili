package fakebili_test

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	danmakuapi "my-bilibili/internal/adapters/bilibili/danmaku"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	mediaapi "my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
)

const assets = "../../../fixture/assets"

func server(t *testing.T) *fakebili.Server {
	t.Helper()
	s := fakebili.New(os.DirFS(assets))
	t.Cleanup(s.Close)
	return s
}

func bind(t *testing.T, rt http.RoundTripper, signed bool) (*transport.Scope, *catalogapi.Client) {
	t.Helper()
	scope, api, _ := bindSession(t, rt, signed)
	return scope, api
}

func bindSession(t *testing.T, rt http.RoundTripper, signed bool) (*transport.Scope, *catalogapi.Client, account.Material) {
	t.Helper()
	client := transport.New(rt)
	t.Cleanup(func() { client.Close(); <-client.Done() })
	var material account.Material
	if signed {
		gateway := accountapi.New(rt)
		defer gateway.Close()
		attempt, err := gateway.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer attempt.Close()
		result, err := attempt.Poll(t.Context())
		if err != nil || result.Status != account.PollComplete {
			t.Fatalf("poll: %v, %v", result.Status, err)
		}
		// No cached profile: folder discovery must perform LibraryAccount.
		material = result.Material
		if err := client.Activate(1, material); err != nil {
			t.Fatal(err)
		}
	}
	scope, err := client.Bind()
	if err != nil {
		t.Fatal(err)
	}
	api := catalogapi.New(scope, rt)
	t.Cleanup(api.Close)
	return scope, api, material
}

func TestBrowseAndPrepare(t *testing.T) {
	s := server(t)
	ctx := t.Context()
	for _, signed := range []bool{false, true} {
		_, api := bind(t, s, signed)
		for i, want := range []catalog.VideoID{"BV0000000001", "BV0000000013"} {
			items, err := api.Recommendations(ctx, uint64(i+1))
			if err != nil || len(items) != 12 || items[0].ID != want {
				t.Fatalf("recommendations %d signed=%t: %d items, %v", i+1, signed, len(items), err)
			}
		}
		for i, count := range []int{20, 2} {
			page, err := api.Search(ctx, "Offline 中文!", i+1)
			if err != nil || page.Number != i+1 || page.TotalPages != 2 || len(page.Videos) != count ||
				page.Videos[0].Title != []string{"Offline 1", "Offline 21"}[i] {
				t.Fatalf("search %d signed=%t: %d rows, %v", i+1, signed, len(page.Videos), err)
			}
		}
		related, err := api.Related(ctx, "BV0000000001")
		if err != nil || len(related) != 1 || related[0].ID != "BV0000000002" {
			t.Fatalf("related: %v, %v", related, err)
		}
		comments, err := api.Comments(ctx, 1)
		if err != nil || len(comments) != 1 || comments[0].Message != "Blue signal" {
			t.Fatalf("comments: %v, %v", comments, err)
		}
	}
}

func TestSearchBeforePagination(t *testing.T) {
	_, api := bind(t, server(t), false)
	for order, first := range map[catalog.SearchOrder]catalog.VideoID{
		catalog.ByViews: "BV0000000022", catalog.ByPublished: "BV0000000013",
		catalog.ByDanmaku: "BV0000000015", catalog.ByFavorites: "BV0000000009",
	} {
		p, err := api.SearchWithOptions(t.Context(), "Offline", 1, catalog.SearchOptions{Order: order})
		if err != nil || len(p.Videos) != 20 || p.Videos[0].ID != first {
			t.Fatal(order, p, err)
		}
	}
	for bucket, minutes := range []int{1, 10, 30, 60} {
		p, err := api.SearchWithOptions(t.Context(), "Offline", 1, catalog.SearchOptions{Duration: bucket + 1})
		if err != nil || len(p.Videos) == 0 || p.TotalPages != 1 {
			t.Fatal(p, err)
		}
		for _, v := range p.Videos {
			if v.Duration != time.Duration(minutes)*time.Minute {
				t.Fatal(v)
			}
		}
	}
	p, err := api.SearchWithOptions(t.Context(), "Offline", 1, catalog.SearchOptions{Category: 4, Duration: 4})
	if err != nil || len(p.Videos) != 1 || p.Videos[0].ID != "BV0000000004" {
		t.Fatal(p, err)
	}
	p, err = api.SearchWithOptions(t.Context(), "Studio", 2, catalog.SearchOptions{Creators: true, Order: catalog.ByFans})
	if err != nil || p.TotalPages != 2 || len(p.Creators) != 2 || p.Creators[0].Fans != 2000 {
		t.Fatal(p, err)
	}
}

func TestLibraryCursors(t *testing.T) {
	_, api := bind(t, server(t), true)
	for _, tc := range []struct {
		section     catalog.LibrarySection
		first, last int
		nextID      catalog.VideoID
	}{
		{catalog.Following, 1, 1, "BV0000000002"},
		{catalog.CloudHistory, 20, 2, "BV0000000021"},
		{catalog.Favorites, 20, 1, "BV0000000022"},
	} {
		page, err := api.Library(t.Context(), catalog.LibraryRequest{Section: tc.section})
		if err != nil || len(page.Videos) != tc.first || page.Next.Section != tc.section {
			t.Fatalf("section %v first page: %d rows, next %+v, %v", tc.section, len(page.Videos), page.Next, err)
		}
		last, err := api.Library(t.Context(), page.Next)
		if err != nil || len(last.Videos) != tc.last || last.Videos[0].ID != tc.nextID || last.Next.Section != 0 {
			t.Fatalf("section %v last page: %d rows, next %+v, %v", tc.section, len(last.Videos), last.Next, err)
		}
	}
}

func TestMediaAndDanmaku(t *testing.T) {
	s := server(t)
	ctx := t.Context()
	scope, api := bind(t, s, true)
	source, err := mediaapi.NewSource(scope, api, catalog.Entry{Kind: catalog.AVEntry, ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	video, err := source.Detail(ctx)
	if err != nil || len(video.Parts) != 2 {
		t.Fatalf("detail: %d parts, %v", len(video.Parts), err)
	}
	dm, err := danmakuapi.New(scope, video)
	if err != nil {
		t.Fatal(err)
	}
	for i, part := range video.Parts {
		ref := catalog.PartRef{Video: video.ID, Part: part.ID}
		meta, err := dm.Metadata(ctx, ref)
		if err != nil || !meta.Known || !meta.Available {
			t.Fatalf("view: %+v, %v", meta, err)
		}
		seg, err := dm.Segment(ctx, ref, 1)
		if err != nil || len(seg.Entries) != 1 || seg.Entries[0].Entry.Text != "离线" {
			t.Fatalf("segment: %+v, %v", seg, err)
		}
		res, err := source.Resolve(ctx, app.ResolveRequest{Part: part.ID})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.Input.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range res.Input.Headers {
			req.Header.Set(key, value)
		}
		resp, err := s.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(assets + "/" + []string{"part-1.mp4", "part-2.mp4"}[i])
		if err != nil || resp.StatusCode != 200 || !bytes.Equal(body, want) {
			t.Fatalf("part %d: fixture mismatch, HTTP %d, %v", i+1, resp.StatusCode, err)
		}
	}
}

type rewrite func(*http.Request) (*http.Response, error)

func (f rewrite) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRejectInvalidRequests(t *testing.T) {
	s := server(t)
	for _, target := range []string{"https://other.invalid/", "http://api.bilibili.com" + fakebili.Nav, "https://www.bilibili.com" + fakebili.Nav} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.RoundTrip(req); err == nil {
			t.Fatal("unexpected origin accepted")
		}
	}
	for _, field := range []string{"w_rid", "wts", "keyword", "bili_jct", "SESSDATA", "csrf"} {
		t.Run(field, func(t *testing.T) {
			rt := rewrite(func(req *http.Request) (*http.Response, error) {
				r := req.Clone(req.Context())
				switch r.URL.Path {
				case fakebili.Search:
					q := r.URL.Query()
					q.Set(field, "changed")
					r.URL.RawQuery = q.Encode()
				case fakebili.WatchAdd, fakebili.Triple:
					if field == "csrf" {
						r.Body.Close()
						body := url.Values{"aid": {"1"}, "csrf": {"changed"}}.Encode()
						r.Body, r.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
					} else {
						cookies := r.Cookies()
						r.Header.Del("Cookie")
						for _, c := range cookies {
							if c.Name != field {
								r.AddCookie(c)
							}
						}
					}
				}
				return s.RoundTrip(r)
			})
			scope, api := bind(t, rt, true)
			ctx := t.Context()
			if field == "csrf" || field == "bili_jct" || field == "SESSDATA" {
				want := catalog.SessionExpired
				if field == "csrf" {
					want = catalog.ServiceUnavailable
				}
				if err := scope.SetSaved(ctx, catalog.WatchLater, 1, 0, true); err != want {
					t.Fatalf("invalid write: got %v, want %v", err, want)
				}
				if field == "csrf" {
					if _, err := api.Engage(ctx, 1, catalog.EngagementChange{Action: catalog.Triple}); err != catalog.LoginRequired {
						t.Fatal("invalid triple token", err)
					}
					if relation, err := api.Relation(ctx, 1); err != nil || relation != (catalog.Relation{}) {
						t.Fatal("rejected triple changed relation", relation, err)
					}
					page, err := api.Library(ctx, catalog.LibraryRequest{Section: catalog.WatchLater})
					if err != nil || len(page.Videos) != 0 {
						t.Fatalf("rejected write changed list: %v", err)
					}
				}
			} else if _, err := api.Search(ctx, "Offline", 1); err != catalog.Restricted {
				t.Fatalf("invalid WBI accepted: %v", err)
			}
		})
	}
}
