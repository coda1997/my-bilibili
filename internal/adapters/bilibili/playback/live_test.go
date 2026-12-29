package playback_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	mediaapi "my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

func TestLiveSourceResolveQualitiesLinesAndStatusTransitions(t *testing.T) {
	server := fakebili.New(os.DirFS("../../../fixture/assets"))
	defer server.Close()
	service := transport.New(server)
	defer func() { service.Close(); <-service.Done() }()

	ctx := context.Background()
	guestScope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	guestCatalog := catalogapi.New(guestScope, server)
	defer guestCatalog.Close()

	// Short ID 3 resolves to room 23058.
	src, err := mediaapi.NewLiveSource(guestScope, guestCatalog, catalog.Entry{Kind: catalog.LiveEntry, ID: "3"})
	if err != nil {
		t.Fatal(err)
	}
	video, err := src.Detail(ctx)
	if err != nil || !video.IsLive() || video.Live.RoomID != 23058 || video.Parts[0].ID != "23058" {
		t.Fatalf("Detail(3) = (%+v, %v)", video, err)
	}
	// Default guest resolution prefers HLS line 1 and exposes guest qualities (400/150/80).
	res, err := src.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID})
	if err != nil {
		t.Fatalf("Resolve guest: %v", err)
	}
	if !res.Input.Live || res.Input.Format != playback.FormatHLS || res.Input.Headers["Referer"] != playback.PublicLiveReferer {
		t.Fatalf("unexpected guest live input: %+v", res.Input)
	}
	if len(res.Lines) < 3 || res.Line.ID != "hls-1" {
		t.Fatalf("unexpected lines: %+v active=%+v", res.Lines, res.Line)
	}
	// Switch to FLV line and 150 quality.
	flvRes, err := src.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID, Quality: "150", Line: "flv-1"})
	if err != nil {
		t.Fatalf("Resolve FLV: %v", err)
	}
	if flvRes.Input.Format != playback.FormatFLV || flvRes.Line.ID != "flv-1" || flvRes.Quality.ID != "150" || !strings.Contains(flvRes.Input.URL, "qn=150") {
		t.Fatalf("unexpected FLV resolution: %+v", flvRes)
	}

	// Simulate streamer going offline mid-broadcast -> Resolve returns LiveOfflineCode.
	server.SetLiveStatus(23058, int(catalog.LiveOffline))
	if _, err := src.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID}); err != catalog.LiveOfflineCode {
		t.Fatalf("offline Resolve = %v, want LiveOfflineCode", err)
	}
	// Round-broadcast room returns LiveRoundCode; encrypted room returns Restricted.
	server.SetLiveStatus(23058, int(catalog.LiveRound))
	if _, err := src.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID}); err != catalog.LiveRoundCode {
		t.Fatalf("round Resolve = %v, want LiveRoundCode", err)
	}
	server.SetLiveStatus(23058, int(catalog.LiveStreaming))

	encSrc, err := mediaapi.NewLiveSource(guestScope, guestCatalog, catalog.Entry{Kind: catalog.LiveEntry, ID: "10092"})
	if err != nil {
		t.Fatal(err)
	}
	encVideo, err := encSrc.Detail(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := encSrc.Resolve(ctx, app.ResolveRequest{Part: encVideo.Parts[0].ID}); err != catalog.Restricted {
		t.Fatalf("encrypted Resolve = %v, want Restricted", err)
	}

	// Sign in and verify 10000 原画 is unlocked over api.live.bilibili.com.
	gateway := accountapi.New(server)
	defer gateway.Close()
	attempt, err := gateway.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer attempt.Close()
	poll, err := attempt.Poll(ctx)
	if err != nil || poll.Status != account.PollComplete {
		t.Fatalf("Poll = (%+v, %v)", poll, err)
	}
	if err := service.Activate(1, poll.Material); err != nil {
		t.Fatal(err)
	}
	signedScope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	signedCatalog := catalogapi.New(signedScope, server)
	defer signedCatalog.Close()

	signedSrc, err := mediaapi.NewLiveSource(signedScope, signedCatalog, catalog.Entry{Kind: catalog.LiveEntry, ID: "23058"})
	if err != nil {
		t.Fatal(err)
	}
	signedVideo, err := signedSrc.Detail(ctx)
	if err != nil {
		t.Fatal(err)
	}
	signedRes, err := signedSrc.Resolve(ctx, app.ResolveRequest{Part: signedVideo.Parts[0].ID, Quality: "10000"})
	if err != nil || signedRes.Quality.ID != "10000" {
		t.Fatalf("signed Resolve 10000 = (%+v, %v)", signedRes, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestLiveSourceCapsCandidatesToSixteenInPriorityOrder(t *testing.T) {
	server := fakebili.New(os.DirFS("../../../fixture/assets"))
	defer server.Close()

	// Build a valid getRoomPlayInfo payload containing 22 unique HTTPS CDN candidates
	// (12 HLS fMP4 + 10 FLV) exceeding app's 16-line validation limit.
	var hlsURLs, flvURLs []string
	for i := 1; i <= 12; i++ {
		hlsURLs = append(hlsURLs, fmt.Sprintf(`{"host":"https://cdn-hls-%02d.example.test","extra":"?qn=150","stream_ttl":600}`, i))
	}
	for i := 1; i <= 10; i++ {
		flvURLs = append(flvURLs, fmt.Sprintf(`{"host":"https://cdn-flv-%02d.example.test","extra":"?qn=150","stream_ttl":600}`, i))
	}
	manyLinesJSON := fmt.Sprintf(`{
		"code": 0,
		"data": {
			"room_id": 23058,
			"live_status": 1,
			"playurl_info": {
				"playurl": {
					"g_qn_desc": [{"qn": 150, "desc": "高清"}],
					"stream": [
						{
							"protocol_name": "http_stream",
							"format": [{
								"format_name": "flv",
								"codec": [{
									"codec_name": "avc",
									"current_qn": 150,
									"accept_qn": [150],
									"base_url": "/live/23058.flv",
									"url_info": [%s]
								}]
							}]
						},
						{
							"protocol_name": "http_hls",
							"format": [{
								"format_name": "fmp4",
								"codec": [{
									"codec_name": "avc",
									"current_qn": 150,
									"accept_qn": [150],
									"base_url": "/live/23058.m3u8",
									"url_info": [%s]
								}]
							}]
						}
					]
				}
			}
		}
	}`, strings.Join(flvURLs, ","), strings.Join(hlsURLs, ","))

	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fakebili.LivePlayInfo {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(manyLinesJSON)),
			}, nil
		}
		return server.RoundTrip(req)
	})
	service := transport.New(rt)
	defer func() { service.Close(); <-service.Done() }()
	scope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	cat := catalogapi.New(scope, server)
	defer cat.Close()

	src, err := mediaapi.NewLiveSource(scope, cat, catalog.Entry{Kind: catalog.LiveEntry, ID: "23058"})
	if err != nil {
		t.Fatal(err)
	}
	video, err := src.Detail(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := src.Resolve(context.Background(), app.ResolveRequest{Part: video.Parts[0].ID})
	if err != nil {
		t.Fatalf("Resolve with 22 candidates failed: %v", err)
	}
	if len(res.Lines) != 16 {
		t.Fatalf("len(Lines) = %d, want 16", len(res.Lines))
	}
	// Top 12 should be HLS fMP4 (higher priority), followed by 4 FLV lines.
	if res.Line.ID != "hls-1" || res.Lines[11].ID != "hls-12" || res.Lines[12].ID != "flv-1" || res.Lines[15].ID != "flv-4" {
		t.Fatalf("unexpected priority truncation order: active=%+v lines=%+v", res.Line, res.Lines)
	}
}
