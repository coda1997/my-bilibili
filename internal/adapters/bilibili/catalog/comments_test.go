package catalog

import (
	"net/http"
	"testing"

	domain "my-bilibili/internal/catalog"
)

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
