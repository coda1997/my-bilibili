package transport

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestLibraryRejectsGuestsAndUnrecognizedParameters(t *testing.T) {
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		t.Error("unexpected network call")
		return nil, catalog.Invalid
	})
	s := bind(t, c)
	for route, values := range map[Route]url.Values{
		LibraryAccount: {}, Following: {"offset": {"12"}}, CloudHistory: {"max": {"1"}, "view_at": {"2"}}, WatchLater: {},
		FavoriteFolders: {"up_mid": {"5"}}, FavoriteVideos: {"media_id": {"7"}, "pn": {"3"}},
	} {
		if _, err := s.JSON(context.Background(), route, values); err != catalog.LoginRequired {
			t.Fatal(route, err)
		}
		values.Set("unknown", "1")
		if _, err := s.JSON(context.Background(), route, values); err != catalog.Invalid {
			t.Fatal(route, err)
		}
	}
}

func TestLibraryAccountFailureClassification(t *testing.T) {
	for _, test := range []struct {
		route  Route
		status int
		body   string
		want   catalog.Code
	}{
		{LibraryAccount, 401, "", catalog.SessionExpired},
		{WatchLater, 200, `{"code":-101}`, catalog.SessionExpired},
		{Following, 200, `{"code":-352}`, catalog.VerificationRequired},
		{CloudHistory, 200, `{"code":-509}`, catalog.RateLimited},
	} {
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.Host != "api.bilibili.com" || req.Header.Get("Cookie") == "" {
				t.Error("library request was not scoped")
			}
			r := response(test.body)
			r.StatusCode = test.status
			return r, nil
		})
		if err := c.Activate(3, testMaterial()); err != nil {
			t.Fatal(err)
		}
		s := bind(t, c)
		if _, err := s.JSON(context.Background(), test.route, nil); err != test.want || s.State().Closed != (test.want == catalog.SessionExpired) {
			t.Fatal(test.route, err, s.State())
		}
	}
}
