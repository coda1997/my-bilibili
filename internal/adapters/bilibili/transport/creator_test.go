package transport

import (
	"net/http"
	"net/url"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestCreatorScopeAndWriteReceipt(t *testing.T) {
	for _, values := range []url.Values{
		{"mid": {"0"}, "pn": {"1"}}, {"mid": {"9"}, "pn": {"26"}},
		{"mid": {"9"}, "pn": {"1"}, "w_rid": {"extra"}},
	} {
		if _, err := routeRequest(CreatorVideos, values, true); err != catalog.Invalid {
			t.Fatal(values, err)
		}
	}
	calls := 0
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.Path != "/x/relation/modify" || req.ParseForm() != nil ||
			req.PostForm.Encode() != "act=2&csrf=SYNTHETIC_FORM&fid=9&re_src=11" {
			t.Fatal("wrong follow request")
		}
		return response(`{"code":-101}`), nil
	})
	if err := bind(t, c).SetFollowed(t.Context(), 9, true); err != catalog.LoginRequired || calls != 0 {
		t.Fatal(err, calls)
	}
	if err := savingScope(t, c).SetFollowed(t.Context(), 9, false); err != catalog.SessionExpired || calls != 1 || c.State().Authenticated {
		t.Fatal(err, calls)
	}
}
