package fakebili_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
)

func TestCommentPreviewLimitIsGuestOnly(t *testing.T) {
	s := server(t)
	rt := rewrite(func(req *http.Request) (*http.Response, error) {
		resp, err := s.RoundTrip(req)
		if err == nil && req.URL.Path == fakebili.Comments && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			const limited = `{"code":0,"data":{"page":{"num":0,"size":0,"count":0,"acount":0},"replies":null}}`
			resp.Body = io.NopCloser(strings.NewReader(limited))
			resp.ContentLength = int64(len(limited))
			resp.Header.Del("Content-Length")
		}
		return resp, err
	})
	_, guest := bind(t, rt, false)
	_, signed := bind(t, rt, true)
	if _, err := guest.CommentPage(t.Context(), 2, 2, catalog.Hot); err != catalog.LoginRequired {
		t.Errorf("guest: %v", err)
	}
	if _, err := signed.CommentPage(t.Context(), 2, 2, catalog.Hot); err != catalog.InvalidResponse {
		t.Errorf("signed in: %v", err)
	}
}

func TestCommentRoundTripAndAccountIsolation(t *testing.T) {
	s := server(t)
	ctx := t.Context()
	_, first := bind(t, s, true)
	_, second := bind(t, s, true)
	_, guest := bind(t, s, false)
	hot, err := guest.CommentPage(ctx, 2, 1, catalog.Hot)
	if err != nil || len(hot.Comments) != 20 || !hot.HasMore || hot.TotalCount != 23 {
		t.Fatal("hot", err)
	}
	root := hot.Comments[0]
	last, err := guest.CommentPage(ctx, 2, 2, catalog.Hot)
	if err != nil || len(last.Comments) != 3 || last.HasMore || len(root.Replies) != 2 || root.ReplyCount != 12 {
		t.Fatal("last", err)
	}
	if err := first.SetCommentLike(ctx, 2, root.ID, true); err != nil {
		t.Fatal(err)
	}
	a, err := first.CommentPage(ctx, 2, 1, catalog.Hot)
	if err != nil || !a.Comments[0].Liked || a.Comments[0].Likes != root.Likes+1 {
		t.Fatal("like", err)
	}
	b, err := second.CommentPage(ctx, 2, 1, catalog.Hot)
	if err != nil || b.Comments[0].Liked || b.Comments[0].Likes != root.Likes+1 {
		t.Fatal("cross-account action", err)
	}
	if err := first.SetCommentLike(ctx, 2, root.ID, false); err != nil {
		t.Fatal(err)
	}
	posted, err := first.PostComment(ctx, 2, catalog.CommentPost{Message: "  你好  "})
	if err != nil || posted.Message != "你好" || posted.AuthorID <= 0 {
		t.Fatal("post", err)
	}
	latest, err := guest.CommentPage(ctx, 2, 1, catalog.Latest)
	if err != nil || latest.Comments[0].ID != posted.ID {
		t.Fatal("latest", err)
	}
	reply, err := second.PostComment(ctx, 2, catalog.CommentPost{RootID: root.ID, ParentID: root.Replies[0].ID, Message: "nested"})
	if err != nil || reply.AuthorID == posted.AuthorID {
		t.Fatal("reply", err)
	}
	page, err := guest.CommentReplies(ctx, 2, root.ID, 2)
	if err != nil || page.HasMore || len(page.Comments) != 3 || page.Comments[2].ID != reply.ID {
		t.Fatal("thread page", err)
	}
}
