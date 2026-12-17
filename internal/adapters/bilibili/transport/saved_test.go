package transport

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"my-bilibili/internal/adapters/bilibili/sessiondata"
	"my-bilibili/internal/catalog"
)

func savingScope(t *testing.T, c *Client) *Scope {
	t.Helper()
	material, err := sessiondata.Parse([]string{
		"SESSDATA=SYNTHETIC_ACCOUNT; Domain=bilibili.com; Path=/; Secure",
		"bili_jct=SYNTHETIC_FORM; Domain=bilibili.com; Path=/; Secure",
	}, time.Now())
	if err != nil || c.Activate(1, material) != nil {
		t.Fatal("could not activate synthetic account")
	}
	return bind(t, c)
}

func TestSaveRequiresSignedInAccountAndOneDestination(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected write")
		return nil, nil
	})
	ctx := context.Background()
	if err := bind(t, c).SetSaved(ctx, catalog.WatchLater, 21, 0, true); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	if err := c.Activate(1, testMaterial()); err != nil {
		t.Fatal(err)
	}
	s := bind(t, c)
	if err := s.SetSaved(ctx, catalog.Favorites, 21, 3, true); err != catalog.LoginRequired {
		t.Fatal("missing form token", err)
	}
	for _, err := range []error{
		s.SetSaved(ctx, catalog.CloudHistory, 21, 0, true),
		s.SetSaved(ctx, catalog.Favorites, 21, 0, true),
		s.SetSaved(ctx, catalog.WatchLater, 21, 3, false),
		s.SetSaved(ctx, catalog.WatchLater, 0, 0, false),
	} {
		if err != catalog.Invalid {
			t.Fatal(err)
		}
	}
}

func TestSaveReceiptsAndUncertainOutcomes(t *testing.T) {
	for _, tc := range []struct {
		body string
		want error
	}{
		{`{"code":0}`, nil},
		{`{"code":0,"data":null}`, nil},
		{`{"code":0,"code":0}`, catalog.InvalidResponse},
		{`{"code":0,"data":{"v_voucher":"challenge"}}`, catalog.VerificationRequired},
		{`{"code":-101}`, catalog.SessionExpired},
		{"", catalog.Network},
	} {
		calls := 0
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != http.MethodPost || req.URL.String() != "https://api.bilibili.com/x/v3/fav/resource/deal" ||
				req.ParseForm() != nil || req.PostForm.Encode() != "csrf=SYNTHETIC_FORM&del_media_ids=7&rid=123&type=2" {
				t.Fatal("wrong form or destination")
			}
			if tc.body == "" {
				return nil, errors.New(private)
			}
			return response(tc.body), nil
		})
		err := savingScope(t, c).SetSaved(context.Background(), catalog.Favorites, 123, 7, false)
		safeError(t, err)
		if calls != 1 || err != tc.want || c.State().Authenticated != (tc.want != catalog.SessionExpired) {
			t.Fatalf("calls %d, got %v, want %v", calls, err, tc.want)
		}
	}
	if _, err := decodeEnvelope([]byte(`{"code":0}`)); err != catalog.InvalidResponse {
		t.Fatal("accepted missing payload for a read")
	}
}

func TestSaveLateRejectionCannotSignOutReplacement(t *testing.T) {
	started := make(chan struct{})
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return response(`{"code":-101}`), nil
	})
	s := savingScope(t, c)
	done := make(chan error, 1)
	go func() { done <- s.SetSaved(context.Background(), catalog.WatchLater, 21, 0, true) }()
	await(t, started)
	if err := c.Activate(2, testMaterial()); err != nil {
		t.Fatal(err)
	}
	if err := await(t, done); err != catalog.Canceled || c.State().AccountEpoch != 2 {
		t.Fatal("stale change affected replacement", err)
	}
}
