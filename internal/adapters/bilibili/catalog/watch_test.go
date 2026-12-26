package catalog

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"my-bilibili/internal/account"
	domain "my-bilibili/internal/catalog"
)

func TestWatchReadsArePublicBoundedAndScopedToTheVideo(t *testing.T) {
	var rows, replies []any
	for n := 1; n <= 25; n++ {
		row := detailData()
		row["bvid"] = fmt.Sprintf("BV%010d", n)
		row["duration"] = 90
		row["stat"] = map[string]any{"view": 12345}
		row["pubdate"] = 1712345678
		if n == 2 {
			row["pic"] = "https://i0.hdslb.com/bfs/archive/valid.png"
		}
		rows = append(rows, row, row)
		replies = append(replies, map[string]any{
			"oid": 1, "member": map[string]any{"uname": "用户"}, "content": map[string]any{"message": "好看"},
		})
	}
	_, service := testClient(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Host != "api.bilibili.com" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Error("unexpected public request or credentials")
		}
		switch req.URL.RequestURI() {
		case "/x/web-interface/archive/related?bvid=BV0000000001":
			return response(envelope(rows)), nil
		case "/x/v2/reply?oid=1&pn=1&ps=20&sort=2&type=1":
			return response(envelope(map[string]any{"replies": replies})), nil
		}
		return nil, domain.Invalid
	}, nil)
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0}]}`))
	if err := service.Activate(7, material); err != nil {
		t.Fatal(err)
	}
	scope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	thumbnail := syntheticImage(t, "jpeg", 320, 180)
	c := New(scope, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://i0.hdslb.com/bfs/archive/valid.png@320w_180h_1c.jpg" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Error("expected a public thumbnail request for the related video")
		}
		return response(thumbnail), nil
	}))
	t.Cleanup(c.Close)
	videos, err := c.Related(context.Background(), "BV0000000001")
	if err != nil || len(videos) != 12 || videos[0].ID != "BV0000000002" || videos[1].ID != "BV0000000003" ||
		videos[0].CoverID == "" || videos[1].CoverID != "" || videos[0].Views != 12345 || videos[0].Published != 1712345678 {
		t.Fatal("related rows, deduplication or cover boundary", videos, err)
	}
	cover, err := c.Cover(context.Background(), videos[0].CoverID)
	if err != nil || cover.Width != 320 || cover.Height != 180 {
		t.Fatal("related thumbnail", err)
	}
	comments, err := c.Comments(context.Background(), 1)
	if err != nil || len(comments) != 20 || !reflect.DeepEqual(comments[0], domain.Comment{Author: "用户", Message: "好看"}) {
		t.Fatal("comments", comments, err)
	}
}

func TestWatchReadsDistinguishEmptyFromInvalid(t *testing.T) {
	for _, test := range []struct {
		rows any
		want error
	}{
		{[]any{}, nil},
		{[]any{map[string]any{"oid": 1}}, domain.InvalidResponse},
		{[]any{map[string]any{"oid": 2}}, domain.InvalidResponse},
		{map[string]any{}, domain.InvalidResponse},
	} {
		c, _ := testClient(t, func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/x/v2/reply" {
				return response(envelope(map[string]any{"replies": test.rows})), nil
			}
			return response(envelope(test.rows)), nil
		}, nil)
		if _, err := c.Comments(context.Background(), 1); err != test.want {
			t.Errorf("comments for %v returned %v, want %v", test.rows, err, test.want)
		}
		if _, err := c.Related(context.Background(), "BV0000000001"); err != test.want {
			t.Errorf("related for %v returned %v, want %v", test.rows, err, test.want)
		}
	}
}
