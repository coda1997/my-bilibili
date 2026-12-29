package playback

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	player "my-bilibili/internal/playback"
)

const liveMaxReuse = 5 * time.Minute

var liveQualityOrder = [...]struct {
	code  int64
	label string
}{
	{30000, "杜比"},
	{20000, "4K"},
	{10000, "原画"},
	{400, "蓝光"},
	{250, "超清"},
	{150, "高清"},
	{80, "流畅"},
}

func liveQualityCode(id app.QualityID) (int64, bool) {
	for _, q := range liveQualityOrder {
		if string(id) == strconv.FormatInt(q.code, 10) {
			return q.code, true
		}
	}
	return 0, false
}

func liveQualityFallbackLabel(code int64) string {
	for _, q := range liveQualityOrder {
		if q.code == code {
			return q.label
		}
	}
	return strconv.FormatInt(code, 10)
}

// LiveSource resolves one validated Bilibili live room through scoped live APIs.
type LiveSource struct {
	scope   *transport.Scope
	details *catalogapi.Client
	entry   catalog.Entry
	video   catalog.Video
	loaded  bool
	now     func() time.Time
}

var _ app.Source = (*LiveSource)(nil)

func NewLiveSource(scope *transport.Scope, details *catalogapi.Client, entry catalog.Entry) (*LiveSource, error) {
	if !details.MatchesScope(scope) || entry.Kind != catalog.LiveEntry {
		return nil, catalog.Invalid
	}
	parsed, err := catalog.ParseEntry("live:" + entry.ID)
	if err != nil || parsed.Kind != catalog.LiveEntry || parsed.ID != entry.ID || entry.Page != 0 {
		return nil, catalog.Invalid
	}
	return &LiveSource{scope: scope, details: details, entry: entry, now: time.Now}, nil
}

func (LiveSource) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[private live media source]")
}
func (LiveSource) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func (s *LiveSource) check(ctx context.Context) error {
	if ctx == nil {
		return catalog.Invalid
	}
	if err := ctx.Err(); err != nil {
		if err == context.DeadlineExceeded {
			return catalog.Timeout
		}
		return catalog.Canceled
	}
	if end, ok := ctx.Deadline(); ok && !time.Now().Before(end) {
		return catalog.Timeout
	}
	if !s.details.MatchesScope(s.scope) {
		return catalog.Canceled
	}
	return nil
}

func copyLiveVideo(v catalog.Video) catalog.Video {
	v.Parts = append([]catalog.Part(nil), v.Parts...)
	if v.Live != nil {
		live := *v.Live
		v.Live = &live
	}
	return v
}

// Detail always refreshes room metadata on explicit RefreshLive/RetryDetail so
// offline or round-broadcast rooms can detect when a streamer goes live.
func (s *LiveSource) Detail(parent context.Context) (catalog.Video, error) {
	if err := s.check(parent); err != nil {
		return catalog.Video{}, err
	}
	ctx, cancel := context.WithTimeout(parent, operationLimit)
	defer cancel()
	video, err := s.details.LiveRoomDetail(ctx, s.entry.ID)
	if err != nil {
		return catalog.Video{}, err
	}
	if err := s.check(ctx); err != nil {
		return catalog.Video{}, err
	}
	s.video, s.loaded = video, true
	return copyLiveVideo(video), nil
}

func (s *LiveSource) Resolve(parent context.Context, request app.ResolveRequest) (app.Resolution, error) {
	if err := s.check(parent); err != nil {
		return app.Resolution{}, err
	}
	ctx, cancel := context.WithTimeout(parent, operationLimit)
	defer cancel()
	if !s.loaded || !s.video.IsLive() || len(s.video.Parts) != 1 || s.video.Parts[0].ID != request.Part {
		return app.Resolution{}, catalog.Invalid
	}
	qn := int64(10000)
	if request.Quality != "" {
		var ok bool
		qn, ok = liveQualityCode(request.Quality)
		if !ok {
			return app.Resolution{}, catalog.QualityUnavailable
		}
	}
	body, err := s.scope.JSON(ctx, transport.LivePlayInfo, url.Values{
		"room_id":  {strconv.FormatInt(s.video.Live.RoomID, 10)},
		"protocol": {"0,1"},
		"format":   {"0,1,2"},
		"codec":    {"0,1"},
		"qn":       {strconv.FormatInt(qn, 10)},
		"platform": {"web"},
		"ptype":    {"8"},
		"dolby":    {"5"},
		"panorama": {"1"},
	})
	if err != nil {
		return app.Resolution{}, err
	}
	received := s.now()
	res, ttl, err := decodeLiveMedia(body, request.Quality, request.Line)
	if err != nil {
		return app.Resolution{}, err
	}
	if err := s.check(ctx); err != nil {
		return app.Resolution{}, err
	}
	reuse := liveMaxReuse
	if ttl > 0 && ttl < reuse {
		reuse = ttl
	}
	res.ExpiresAt = received.Add(reuse)
	res.RefreshOnRetry = true
	return res, nil
}

type liveCandidate struct {
	id         app.LineID
	label      string
	url        string
	format     player.StreamFormat
	priority   int
	currentQn  int64
	acceptQn   []int64
	ttlSeconds int64
}

func decodeLiveMedia(body []byte, requestedQuality app.QualityID, requestedLine app.LineID) (app.Resolution, time.Duration, error) {
	var root struct {
		Data struct {
			LiveStatus  *int64 `json:"live_status"`
			IsHidden    bool   `json:"is_hidden"`
			IsLocked    bool   `json:"is_locked"`
			Encrypted   bool   `json:"encrypted"`
			PwdVerified bool   `json:"pwd_verified"`
			PlayurlInfo *struct {
				Playurl *struct {
					QnDesc []struct {
						Qn   int64  `json:"qn"`
						Desc string `json:"desc"`
					} `json:"g_qn_desc"`
					Stream []struct {
						ProtocolName string `json:"protocol_name"`
						Format       []struct {
							FormatName string `json:"format_name"`
							Codec      []struct {
								CodecName string  `json:"codec_name"`
								CurrentQn int64   `json:"current_qn"`
								AcceptQn  []int64 `json:"accept_qn"`
								BaseURL   string  `json:"base_url"`
								URLInfo   []struct {
									Host      string `json:"host"`
									Extra     string `json:"extra"`
									StreamTTL int64  `json:"stream_ttl"`
								} `json:"url_info"`
							} `json:"codec"`
						} `json:"format"`
					} `json:"stream"`
				} `json:"playurl"`
			} `json:"playurl_info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &root); err != nil || root.Data.LiveStatus == nil {
		return app.Resolution{}, 0, catalog.InvalidResponse
	}
	if root.Data.IsHidden || root.Data.IsLocked || (root.Data.Encrypted && !root.Data.PwdVerified) {
		return app.Resolution{}, 0, catalog.Restricted
	}
	switch *root.Data.LiveStatus {
	case int64(catalog.LiveOffline):
		return app.Resolution{}, 0, catalog.LiveOfflineCode
	case int64(catalog.LiveRound):
		return app.Resolution{}, 0, catalog.LiveRoundCode
	case int64(catalog.LiveStreaming):
	default:
		return app.Resolution{}, 0, catalog.InvalidResponse
	}
	if root.Data.PlayurlInfo == nil || root.Data.PlayurlInfo.Playurl == nil {
		return app.Resolution{}, 0, catalog.Unavailable
	}
	pu := root.Data.PlayurlInfo.Playurl
	qnLabels := make(map[int64]string, len(pu.QnDesc))
	for _, d := range pu.QnDesc {
		if d.Qn > 0 && strings.TrimSpace(d.Desc) != "" {
			qnLabels[d.Qn] = strings.TrimSpace(d.Desc)
		}
	}

	var candidates []liveCandidate
	seenURL := make(map[string]bool)
	hlsIndex, flvIndex := 0, 0
	for _, s := range pu.Stream {
		for _, f := range s.Format {
			var streamFmt player.StreamFormat
			var basePrio int
			switch {
			case s.ProtocolName == "http_hls" && f.FormatName == "fmp4":
				streamFmt, basePrio = player.FormatHLS, 10
			case s.ProtocolName == "http_hls" && f.FormatName == "ts":
				streamFmt, basePrio = player.FormatHLS, 20
			case s.ProtocolName == "http_stream" && f.FormatName == "flv":
				streamFmt, basePrio = player.FormatFLV, 30
			default:
				continue
			}
			for _, c := range f.Codec {
				codecPrio := 5
				switch c.CodecName {
				case "avc":
					codecPrio = 0
				case "hevc":
					codecPrio = 2
				default:
					continue
				}
				if c.BaseURL == "" {
					continue
				}
				for _, u := range c.URLInfo {
					raw := u.Host + c.BaseURL + u.Extra
					if seenURL[raw] {
						continue
					}
					in := player.Input{
						URL:     raw,
						Live:    true,
						Format:  streamFmt,
						Headers: map[string]string{"Referer": player.PublicLiveReferer, "User-Agent": player.PublicUserAgent},
					}
					if err := (player.HTTPSPolicy{}).Validate(in); err != nil {
						continue
					}
					seenURL[raw] = true
					var id app.LineID
					var label string
					if streamFmt == player.FormatHLS {
						hlsIndex++
						id = app.LineID(fmt.Sprintf("hls-%d", hlsIndex))
						label = fmt.Sprintf("HLS 线路 %d", hlsIndex)
					} else {
						flvIndex++
						id = app.LineID(fmt.Sprintf("flv-%d", flvIndex))
						label = fmt.Sprintf("FLV 线路 %d", flvIndex)
					}
					candidates = append(candidates, liveCandidate{
						id:         id,
						label:      label,
						url:        raw,
						format:     streamFmt,
						priority:   basePrio + codecPrio,
						currentQn:  c.CurrentQn,
						acceptQn:   c.AcceptQn,
						ttlSeconds: u.StreamTTL,
					})
				}
			}
		}
	}
	if len(candidates) == 0 {
		return app.Resolution{}, 0, catalog.Unavailable
	}
	// Stable sort by protocol/codec preference (HLS fMP4 AVC > HLS TS AVC > FLV AVC).
	for i := 1; i < len(candidates); i++ {
		for j := i; j > 0 && candidates[j].priority < candidates[j-1].priority; j-- {
			candidates[j], candidates[j-1] = candidates[j-1], candidates[j]
		}
	}
	const maxLiveLines = 16
	if len(candidates) > maxLiveLines {
		candidates = candidates[:maxLiveLines]
	}
	// Re-number line IDs and labels cleanly in priority order.
	hlsCount, flvCount := 0, 0
	lines := make([]app.StreamLine, len(candidates))
	for i := range candidates {
		if candidates[i].format == player.FormatHLS {
			hlsCount++
			candidates[i].id = app.LineID(fmt.Sprintf("hls-%d", hlsCount))
			candidates[i].label = fmt.Sprintf("HLS 线路 %d", hlsCount)
		} else {
			flvCount++
			candidates[i].id = app.LineID(fmt.Sprintf("flv-%d", flvCount))
			candidates[i].label = fmt.Sprintf("FLV 线路 %d", flvCount)
		}
		lines[i] = app.StreamLine{ID: candidates[i].id, Label: candidates[i].label}
	}

	chosen := candidates[0]
	if requestedLine != "" {
		found := false
		for _, c := range candidates {
			if c.id == requestedLine {
				chosen = c
				found = true
				break
			}
		}
		if !found {
			// Fall back to primary line if a CDN node disappeared on refresh.
			chosen = candidates[0]
		}
	}

	qualities := buildLiveQualities(chosen.acceptQn, chosen.currentQn, qnLabels)
	if len(qualities) == 0 {
		return app.Resolution{}, 0, catalog.Unavailable
	}
	activeQuality := qualities[0]
	for _, q := range qualities {
		if string(q.ID) == strconv.FormatInt(chosen.currentQn, 10) {
			activeQuality = q
			break
		}
	}
	if requestedQuality != "" && activeQuality.ID != requestedQuality {
		// If the requested quality wasn't in accept_qn at all, report QualityUnavailable.
		allowed := false
		for _, q := range qualities {
			if q.ID == requestedQuality {
				allowed = true
				break
			}
		}
		if !allowed {
			return app.Resolution{}, 0, catalog.QualityUnavailable
		}
	}

	res := app.Resolution{
		Input: player.Input{
			URL:     chosen.url,
			Live:    true,
			Format:  chosen.format,
			Headers: map[string]string{"Referer": player.PublicLiveReferer, "User-Agent": player.PublicUserAgent},
		},
		Quality:   activeQuality,
		Qualities: qualities,
		Line:      app.StreamLine{ID: chosen.id, Label: chosen.label},
		Lines:     lines,
	}
	var ttl time.Duration
	if chosen.ttlSeconds > 0 {
		ttl = time.Duration(chosen.ttlSeconds) * time.Second
	}
	return res, ttl, nil
}

func buildLiveQualities(acceptQn []int64, currentQn int64, labels map[int64]string) []app.Quality {
	seen := make(map[int64]bool, len(acceptQn)+1)
	for _, qn := range acceptQn {
		if qn > 0 {
			seen[qn] = true
		}
	}
	if currentQn > 0 {
		seen[currentQn] = true
	}
	var out []app.Quality
	for _, known := range liveQualityOrder {
		if !seen[known.code] {
			continue
		}
		label := labels[known.code]
		if label == "" {
			label = known.label
		}
		out = append(out, app.Quality{
			ID:    app.QualityID(strconv.FormatInt(known.code, 10)),
			Label: label,
		})
	}
	if len(out) == 0 && currentQn > 0 {
		label := labels[currentQn]
		if label == "" {
			label = liveQualityFallbackLabel(currentQn)
		}
		out = append(out, app.Quality{ID: app.QualityID(strconv.FormatInt(currentQn, 10)), Label: label})
	}
	return out
}
