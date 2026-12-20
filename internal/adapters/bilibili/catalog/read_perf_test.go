package catalog

import (
	"net/http"
	"testing"
)

// Each interactive read should recover its rows with just one extra request.
func TestPerfTransientReadBudget(t *testing.T) {
	clientFor := func(t *testing.T, path string, data any) *Client {
		t.Helper()
		setup := testClient
		if path == recommendationPath {
			setup = recommendationClient
		}
		calls := 0
		fixture, _ := setup(t, func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.URL.Path != path {
				t.Fatal("unexpected retry route")
			}
			calls++
			if calls == 1 {
				r := response(nil)
				r.StatusCode = http.StatusServiceUnavailable
				return r, nil
			}
			return response(envelope(data)), nil
		}, nil)
		client := NewInteractive(fixture.scope, fixture.coverTransport, nil)
		t.Cleanup(func() {
			client.Close()
			if calls != 2 {
				t.Errorf("got %d requests, want 2", calls)
			}
		})
		return client
	}
	t.Run("recommendations", func(t *testing.T) {
		client := clientFor(t, recommendationPath, map[string]any{"item": []any{recommendationRow("BV0000000001")}})
		rows, err := client.Recommendations(t.Context(), 1)
		if err != nil || len(rows) != 1 {
			t.Fatal("missing recommendation after retry", err)
		}
	})
	t.Run("search", func(t *testing.T) {
		client := clientFor(t, "/x/web-interface/wbi/search/type", searchData())
		page, err := client.Search(t.Context(), "视频", 1)
		if err != nil || len(page.Videos) != 1 {
			t.Fatal("missing search result after retry", err)
		}
	})
	t.Run("comments", func(t *testing.T) {
		reply := map[string]any{"oid": 1, "member": map[string]any{"uname": "作者"}, "content": map[string]any{"message": "评论"}}
		client := clientFor(t, "/x/v2/reply", map[string]any{"replies": []any{reply}})
		rows, err := client.Comments(t.Context(), 1)
		if err != nil || len(rows) != 1 {
			t.Fatal("missing comment after retry", err)
		}
	})
}
