package transport

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestCommentRouteGuards(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached the network")
		return nil, nil
	})
	ctx := t.Context()
	s := bind(t, c)
	if err := s.SetCommentLike(ctx, 1, 2, true); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	if _, err := s.PostComment(ctx, 1, catalog.CommentPost{Message: "guest"}); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	s = savingScope(t, c)
	for _, query := range []string{"oid=0&pn=1&sort=2", "oid=1&pn=0&sort=0", "oid=1&pn=1&sort=1", "oid=1&pn=1&sort=2&ps=21", "oid=1&pn=1&sort=2&root=3"} {
		params, _ := url.ParseQuery(query)
		if _, err := s.JSON(ctx, CommentPage, params); err != catalog.Invalid {
			t.Fatal(query, err)
		}
	}
	if _, err := s.JSON(ctx, CommentReplies, url.Values{"oid": {"1"}, "root": {"0"}, "pn": {"1"}}); err != catalog.Invalid {
		t.Fatal(err)
	}
	for _, post := range []catalog.CommentPost{{Message: "  "}, {Message: "x\x00"}, {Message: strings.Repeat("太", 1001)}, {Message: "x", ParentID: 1}, {Message: "x", RootID: -1, ParentID: 1}} {
		if _, err := s.PostComment(ctx, 1, post); err != catalog.Invalid {
			t.Fatal(err)
		}
	}
	if s.SetCommentLike(ctx, 0, 1, true) != catalog.Invalid || s.SetCommentLike(ctx, 1, -1, true) != catalog.Invalid {
		t.Fatal("invalid like target accepted")
	}
}

func TestCommentWritesAreScopedAndNeverRetried(t *testing.T) {
	var forms []string
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Host != "api.bilibili.com" || req.URL.RawQuery != "" ||
			req.Header.Get("Cookie") == "" || req.ParseForm() != nil {
			t.Fatal("incorrect comment request")
		}
		forms = append(forms, req.URL.Path+"?"+req.PostForm.Encode())
		return response(`{"code":-403,"message":"private"}`), nil
	})
	s := savingScope(t, c)
	_, err := s.PostComment(t.Context(), 9, catalog.CommentPost{RootID: 2, ParentID: 3, Message: "  a & b  "})
	if err != catalog.Restricted || s.SetCommentLike(t.Context(), 9, 3, false) != catalog.Restricted ||
		len(forms) != 2 || forms[0] != "/x/v2/reply/add?csrf=SYNTHETIC_FORM&message=a+%26+b&oid=9&parent=3&root=2&type=1" ||
		forms[1] != "/x/v2/reply/action?action=0&csrf=SYNTHETIC_FORM&oid=9&rpid=3&type=1" {
		t.Fatal("unexpected write or refusal handling", err)
	}
}
