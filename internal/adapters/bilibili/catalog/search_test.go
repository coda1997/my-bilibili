package catalog

import (
	"net/http"
	"testing"

	domain "my-bilibili/internal/catalog"
)

func TestCreatorSearch(t *testing.T) {
	row := map[string]any{
		"type": "bili_user", "mid": 9000000000000001, "uname": `<em class="keyword">Go</em> &amp; 字`,
		"upic": "//i1.hdslb.com/bfs/face/1.jpg", "usign": "简介\n第二行", "fans": 101, "videos": 12,
		"official_verify": map[string]any{"type": 0, "desc": "认证作者"},
	}
	data := map[string]any{"page": 2, "numPages": 2, "numResults": 21, "result": []any{row}}
	c, _ := testClient(t, func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		if q.Get("keyword") != "Go" || q.Get("page") != "2" || q.Get("search_type") != "bili_user" ||
			q.Get("order") != "level" || q.Get("order_sort") != "1" || q.Get("w_rid") == "" || q.Has("duration") || q.Has("tids") {
			t.Error("wrong creator search parameters")
		}
		return response(envelope(data)), nil
	}, nil)
	page, err := c.SearchWithOptions(t.Context(), " Go ", 2, domain.SearchOptions{Creators: true, Order: domain.ByLevel, Ascending: true})
	if err != nil || len(page.Creators) != 1 || len(page.Videos) != 0 {
		t.Fatal(page, err)
	}
	got := page.Creators[0]
	if got.Name != "Go & 字" || got.ID != 9000000000000001 || got.Bio != "简介 第二行" || got.Fans != 101 ||
		got.Videos != 12 || got.Certification != "认证作者" || c.urls[got.AvatarID] != "https://i1.hdslb.com/bfs/face/1.jpg@96w_96h_1c.jpg" {
		t.Fatal(got)
	}
	for key, bad := range map[string]any{"type": "video", "mid": 0, "uname": "\n", "fans": -1, "videos": "12"} {
		old := row[key]
		row[key] = bad
		if _, _, err := decodeSearch(envelope(data), 2, domain.SearchOptions{Creators: true}); err != domain.InvalidResponse {
			t.Errorf("accepted invalid %s: %v", key, err)
		}
		row[key] = old
	}
}
