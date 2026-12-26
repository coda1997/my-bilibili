package transport

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestHistoryReportRejectsInvalidOrUnboundProgress(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected history write")
		return nil, nil
	})
	ctx := t.Context()
	if err := bind(t, c).ReportHistory(ctx, 1, 101, 0); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	if err := c.Activate(1, testMaterial()); err != nil {
		t.Fatal(err)
	}
	if err := bind(t, c).ReportHistory(ctx, 1, 101, 0); err != catalog.LoginRequired {
		t.Fatal("missing CSRF", err)
	}
	s := savingScope(t, c)
	for _, err := range []error{
		s.ReportHistory(nil, 1, 101, 3),
		s.ReportHistory(ctx, 0, 101, 3),
		s.ReportHistory(ctx, 1, -1, 3),
		s.ReportHistory(ctx, 1, 101, -1),
	} {
		if err != catalog.Invalid {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.ReportHistory(canceled, 1, 101, 1); err != catalog.Canceled {
		t.Fatal(err)
	}
	c.Revoke(1)
	if err := s.ReportHistory(ctx, 1, 101, 2); err != catalog.Canceled {
		t.Fatal(err)
	}
}

func TestHistoryReportFormAndReceipts(t *testing.T) {
	for _, tc := range []struct {
		body string
		want error
	}{
		{`{"code":0}`, nil},
		{`{"code":0,"data":null}`, nil},
		{`{"code":0,"code":0}`, catalog.InvalidResponse},
		{`{"code":-101}`, catalog.SessionExpired},
		{`{"code":-412}`, catalog.VerificationRequired},
		{"", catalog.Network},
	} {
		calls := 0
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			calls++
			session, err := req.Cookie("SESSDATA")
			if err != nil || session.Value != "SYNTHETIC_ACCOUNT" || req.Method != http.MethodPost ||
				req.URL.String() != "https://api.bilibili.com/x/v2/history/report" || req.ParseForm() != nil ||
				req.PostForm.Encode() != "aid=1&cid=101&csrf=SYNTHETIC_FORM&platform=web&progress=0" {
				t.Fatal("wrong history credentials, form or destination")
			}
			if tc.body == "" {
				return nil, errors.New(private)
			}
			return response(tc.body), nil
		})
		err := savingScope(t, c).ReportHistory(t.Context(), 1, 101, 0)
		safeError(t, err)
		if err != tc.want || calls != 1 {
			t.Fatalf("got %v, want %v, calls %d", err, tc.want, calls)
		}
	}
}
