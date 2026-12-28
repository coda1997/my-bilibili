package fakebili_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/catalog"
)

func TestReportHistoryUpdatesOnlyBoundAccount(t *testing.T) {
	s := server(t)
	ctx := t.Context()
	_, guest := bind(t, s, false)
	if err := guest.ReportHistory(ctx, 22, 2201, 17); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	_, api := bind(t, s, true)
	_, other := bind(t, s, true)
	req := catalog.LibraryRequest{Section: catalog.CloudHistory}
	if err := api.ReportHistory(ctx, 22, 2201, 17); err != nil {
		t.Fatal(err)
	}
	page, err := api.Library(ctx, req)
	if err != nil || len(page.Videos) != 20 {
		t.Fatal(err)
	}
	first := page.Videos[0]
	if first.ID != "BV0000000022" || first.Position != 17*time.Second || first.Part != "2201" || first.WatchedAt <= fakebili.CloudViewedAt {
		t.Fatalf("reported visit missing: %+v", first)
	}
	tail, err := api.Library(ctx, page.Next)
	if err != nil || len(tail.Videos) != 2 || tail.Videos[1].ID != "BV0000000021" {
		t.Fatal("updated cursor", err)
	}
	if err := api.ReportHistory(ctx, 22, 2202, 30); err != nil {
		t.Fatal(err)
	}
	page, err = api.Library(ctx, req)
	if err != nil || !page.Videos[0].Completed || page.Videos[0].Part != "2202" {
		t.Fatal("missing completion", err)
	}
	page, err = other.Library(ctx, req)
	if err != nil || page.Videos[0].ID != "BV0000000001" {
		t.Fatal("another account changed", err)
	}
	api.Close()
	if err := api.ReportHistory(ctx, 22, 2201, 10); err != catalog.Closed {
		t.Fatal(err)
	}
}

func TestReportHistoryRejectsWrongCSRF(t *testing.T) {
	s := server(t)
	_, api := bind(t, rewrite(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fakebili.HistoryReport || req.URL.Path == fakebili.HistoryClear {
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			req.Body.Close()
			req.PostForm.Set("csrf", "mismatch")
			form := req.PostForm.Encode()
			req.Body, req.ContentLength = io.NopCloser(strings.NewReader(form)), int64(len(form))
		}
		return s.RoundTrip(req)
	}), true)
	if err := api.ReportHistory(t.Context(), 1, 101, 3); err != catalog.ServiceUnavailable {
		t.Fatal(err)
	}
	if err := api.ChangeLibrary(t.Context(), catalog.LibraryChange{Kind: catalog.ClearHistory}); err != catalog.ServiceUnavailable {
		t.Fatal("wrong CSRF allowed history cleanup", err)
	}
	page, err := api.Library(t.Context(), catalog.LibraryRequest{Section: catalog.CloudHistory})
	if err != nil || len(page.Videos) == 0 || page.Videos[0].Part != "102" {
		t.Fatal("invalid CSRF changed history", err)
	}
}

func TestReportHistoryRejectsMismatchedCookies(t *testing.T) {
	s := server(t)
	_, api := bind(t, rewrite(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fakebili.HistoryReport {
			req.Header.Del("Cookie")
		}
		return s.RoundTrip(req)
	}), true)
	if err := api.ReportHistory(t.Context(), 1, 101, 3); err != catalog.SessionExpired {
		t.Fatal(err)
	}
}
