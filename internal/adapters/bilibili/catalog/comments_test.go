package catalog

import (
	"net/http"
	"testing"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func TestPostCommentInvalidReceiptIsNotRetried(t *testing.T) {
	row := func(id, root, parent int) map[string]any {
		return map[string]any{"oid": 9, "rpid": id, "root": root, "parent": parent,
			"member": map[string]any{"uname": "Reader"}, "content": map[string]any{"message": "reply"}}
	}
	for _, tc := range []struct {
		name string
		data map[string]any
	}{
		{"missing", map[string]any{"rpid": 13}},
		{"malformed", map[string]any{"reply": "bad"}},
		{"zero ID", map[string]any{"reply": row(0, 11, 12)}},
		{"wrong root", map[string]any{"reply": row(13, 10, 12)}},
		{"wrong parent", map[string]any{"reply": row(13, 11, 11)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.Path != "/x/v2/reply/add" {
					t.Fatal("unexpected request")
				}
				posts++
				return response(envelope(tc.data)), nil
			}))
			t.Cleanup(func() { svc.Close(); <-svc.Done() })
			material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0},{"name":"bili_jct","value":"SYNTHETIC_FORM","expires":0}]}`))
			if err := svc.Activate(1, material); err != nil {
				t.Fatal(err)
			}
			scope, err := svc.Bind()
			if err != nil {
				t.Fatal(err)
			}
			c := New(scope, nil)
			t.Cleanup(c.Close)
			post := domain.CommentPost{RootID: 11, ParentID: 12, Message: "reply"}
			got, err := c.PostComment(t.Context(), 9, post)
			if err != domain.InvalidResponse || got.ID != 0 || posts != 1 {
				t.Fatalf("got ID %d, error %v, %d POSTs", got.ID, err, posts)
			}
		})
	}
}

func TestCommentPageAndThreadValidation(t *testing.T) {
	child := map[string]any{"oid": 9, "rpid": 12, "root": 11, "parent": 11, "member": map[string]any{"uname": "B"}, "content": map[string]any{"message": "reply"}}
	row := map[string]any{"oid": 9, "rpid": 11, "mid": 5, "ctime": 123, "rcount": 13, "action": 1, "like": 7,
		"member": map[string]any{"uname": "A"}, "content": map[string]any{"message": "a &amp;\nb"}, "replies": []any{child}}
	c, _ := testClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.RequestURI() {
		case "/x/v2/reply?oid=9&pn=2&ps=20&sort=0&type=1":
			return response(envelope(map[string]any{"page": map[string]any{"num": 2, "count": 45}, "replies": []any{row}})), nil
		case "/x/v2/reply/reply?oid=9&pn=1&ps=10&root=11&type=1":
			return response(envelope(map[string]any{"page": map[string]any{"count": 13}, "replies": []any{child}})), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	}, nil)
	page, err := c.CommentPage(t.Context(), 9, 2, domain.Latest)
	if err != nil || !page.HasMore || page.TotalCount != 45 || page.Page != 2 || len(page.Comments) != 1 {
		t.Fatal(page, err)
	}
	r := page.Comments[0]
	if r.ID != 11 || r.AuthorID != 5 || r.Message != "a & b" || r.Published != 123 || r.ReplyCount != 13 || r.Likes != 7 || !r.Liked || len(r.Replies) != 1 || r.Replies[0].ID != 12 {
		t.Fatal(r)
	}
	if replies, err := c.CommentReplies(t.Context(), 9, 11, 1); err != nil || !replies.HasMore || replies.Comments[0].ParentID != 11 {
		t.Fatal(replies, err)
	}
	for _, bad := range []map[string]any{{"root": 4}, {"rpid": 0}, {"oid": 1}, {"like": -1}, {"content": map[string]any{"message": "a\x00"}}} {
		for key, value := range bad {
			old := child[key]
			child[key] = value
			if _, err := c.CommentReplies(t.Context(), 9, 11, 1); err != domain.InvalidResponse {
				t.Fatal("accepted invalid child", key, err)
			}
			child[key] = old
		}
	}
}

func TestGuestCommentPreviewBoundary(t *testing.T) {
	data := map[string]any{"page": map[string]any{"num": 0, "count": 0, "size": 0, "acount": 0}, "replies": nil}
	c, _ := testClient(t, func(*http.Request) (*http.Response, error) {
		return response(envelope(data)), nil
	}, nil)
	ctx := t.Context()
	if _, err := c.CommentPage(ctx, 9, 2, domain.Hot); err != domain.LoginRequired {
		t.Errorf("guest continuation: %v", err)
	}
	if _, err := c.CommentPage(ctx, 9, 1, domain.Latest); err != domain.LoginRequired {
		t.Errorf("guest latest: %v", err)
	}
	if _, err := c.CommentPage(ctx, 9, 1, domain.Hot); err != domain.InvalidResponse {
		t.Errorf("unexpected hot first page accepted: %v", err)
	}
	if _, err := c.CommentReplies(ctx, 9, 1, 2); err != domain.InvalidResponse {
		t.Errorf("unexpected thread page accepted: %v", err)
	}
	data["replies"] = []any{}
	if _, err := c.CommentPage(ctx, 9, 2, domain.Hot); err != domain.InvalidResponse {
		t.Errorf("unrecognized page accepted: %v", err)
	}
}
