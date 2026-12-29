// Package catalog converts the fixed web catalog API into plain display data.
package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

const publicReferer = "https://www.bilibili.com/"
const publicUserAgent = "my-bilibili-p0/1"

type Client struct {
	scope          *transport.Scope
	coverTransport http.RoundTripper
	ctx            context.Context
	cancel         context.CancelFunc
	mu             sync.Mutex
	closed         bool
	details        []detailEntry
	watch          *watchIndex
	watchRevision  uint64
	urls           map[string]string
	coverIDs       map[string]string
	avatarIDs      map[string]string
	registryLimit  int
	order          []string
	avatarOrder    []string
	accountAvatar  string
	sequence       uint64
	coverSlot      chan struct{}
	imageCache     *ImageCache
	retryReads     bool
	loading        map[string]*imageLoad
}

// New only creates memory-owned state. Callers own/join their API and cover
// operations; Close cancels them and retires all private cover locations.
func New(scope *transport.Scope, coverTransport http.RoundTripper) *Client {
	parent := context.Background()
	if scope != nil {
		parent = scope.Context()
	}
	ctx, cancel := context.WithCancel(parent)
	if coverTransport == nil {
		coverTransport = &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	}
	return &Client{
		scope: scope, coverTransport: coverTransport, ctx: ctx, cancel: cancel,
		urls: make(map[string]string), registryLimit: 1001,
		coverIDs: make(map[string]string), avatarIDs: make(map[string]string),
		loading: make(map[string]*imageLoad), coverSlot: make(chan struct{}, 1),
	}
}

// NewInteractive opts into one bounded retry for transient browsing failures.
// Fixed verification plans use New and retain their exact request budget.
func NewInteractive(scope *transport.Scope, coverTransport http.RoundTripper, cache *ImageCache) *Client {
	c := New(scope, coverTransport)
	// The desktop keeps a search (1000), Watch Later (1000) and additional
	// library, feed and watch pages alive together.
	c.registryLimit = 4096
	c.imageCache, c.retryReads = cache, true
	c.coverSlot = make(chan struct{}, domain.ImageWorkers)
	return c
}

func (c *Client) retryRead(ctx context.Context, err error) bool {
	if !c.retryReads || err == nil {
		return false
	}
	switch domain.FailureCode(err) {
	case domain.Network, domain.ServiceUnavailable, domain.Timeout:
		timer := time.NewTimer(150 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return c.check(ctx) == nil
		}
	}
	return false
}

func (c *Client) browseJSON(ctx context.Context, route transport.Route, params url.Values) ([]byte, error) {
	body, err := c.scope.JSON(ctx, route, params)
	if c.retryRead(ctx, err) {
		return c.scope.JSON(ctx, route, params)
	}
	return body, err
}

func (*Client) Format(s fmt.State, _ rune)   { _, _ = io.WriteString(s, "[private catalog client]") }
func (*Client) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func (c *Client) check(ctx context.Context) error {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return domain.Closed
	}
	if c.scope == nil || ctx == nil {
		return domain.Invalid
	}
	if err := ctx.Err(); err != nil {
		return contextCode(err)
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return domain.Timeout
	}
	if c.ctx.Err() != nil {
		return domain.Canceled
	}
	return nil
}

func contextCode(err error) domain.Code {
	if err == context.DeadlineExceeded {
		return domain.Timeout
	}
	return domain.Canceled
}

func (c *Client) operation(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	joined := make(chan struct{})
	stop := context.AfterFunc(c.ctx, func() { cancel(); close(joined) })
	return ctx, func() {
		cancel()
		if !stop() {
			<-joined
		}
	}
}

func (c *Client) Search(parent context.Context, query string, page int) (domain.Page, error) {
	return c.SearchWithOptions(parent, query, page, domain.SearchOptions{})
}

func (c *Client) SearchWithOptions(parent context.Context, query string, page int, options domain.SearchOptions) (domain.Page, error) {
	query, err := domain.ValidateQuery(query)
	if err != nil || page < 1 || page > 50 || !options.Valid() {
		return domain.Page{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.Page{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	params := url.Values{"keyword": {query}, "page": {strconv.Itoa(page)}}
	if options.Order != "" {
		params.Set("order", string(options.Order))
	}
	if options.Creators {
		params.Set("search_type", "bili_user")
		if options.Ascending {
			params.Set("order_sort", "1")
		}
	} else if options.Live {
		params.Set("search_type", "live_room")
	} else {
		params.Set("duration", strconv.Itoa(options.Duration))
		params.Set("tids", strconv.Itoa(options.Category))
	}
	body, err := c.browseJSON(ctx, transport.Search, params)
	if err != nil {
		return domain.Page{}, err
	}
	result, locations, err := decodeSearch(body, page, options)
	if err != nil {
		return domain.Page{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.Page{}, err
	}
	for i, location := range locations {
		if options.Creators {
			result.Creators[i].AvatarID = c.rememberAvatar(location.avatar)
			continue
		}
		if options.Live {
			result.LiveRooms[i].CoverID = c.rememberCover(location.cover)
			result.LiveRooms[i].AvatarID = c.rememberAvatar(location.avatar)
			continue
		}
		result.Videos[i].CoverID = c.rememberCover(location.cover)
		result.Videos[i].AvatarID = c.rememberAvatar(location.avatar)
	}
	if err := c.check(ctx); err != nil {
		return domain.Page{}, err
	}
	return result, nil
}

// Recommendations returns one replacement batch in upstream order. The cursor
// belongs to the calling feed lifecycle and is never retained by this adapter.
func (c *Client) Recommendations(parent context.Context, freshIdx uint64) ([]domain.Summary, error) {
	if freshIdx == 0 {
		return nil, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return nil, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	index := strconv.FormatUint(freshIdx, 10)
	body, err := c.browseJSON(ctx, transport.Recommendations, url.Values{
		"ps": {"12"}, "fresh_type": {"4"}, "version": {"1"}, "fresh_idx": {index}, "fresh_idx_1h": {index},
	})
	if err != nil {
		return nil, err
	}
	videos, locations, err := decodeRecommendations(body)
	if err != nil {
		return nil, err
	}
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	for i, location := range locations {
		c.registerCardImages(&videos[i], location)
	}
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	return videos, nil
}

func (c *Client) registerCardImages(video *domain.Summary, images cardImages) {
	if normalized, ok := archiveCoverURL(images.cover); ok {
		video.CoverID = c.registerCover(normalized)
	}
	video.AvatarID = c.rememberAvatar(images.avatar)
}

func entryParams(entry domain.Entry) (url.Values, error) {
	text, key := entry.ID, "bvid"
	if entry.Kind == domain.AVEntry {
		text, key = "av"+entry.ID, "aid"
	} else if entry.Kind != domain.BVEntry {
		return nil, domain.Invalid
	}
	parsed, err := domain.ParseEntry(text)
	if err != nil || parsed.Kind != entry.Kind || parsed.ID != entry.ID || entry.Page < 0 || entry.Page > 1000 {
		return nil, domain.Invalid
	}
	return url.Values{key: {entry.ID}}, nil
}

func (c *Client) Detail(parent context.Context, entry domain.Entry) (domain.Video, error) {
	params, err := entryParams(entry)
	if err != nil {
		return domain.Video{}, err
	}
	if err := c.check(parent); err != nil {
		return domain.Video{}, err
	}
	if c.scope.ExpireIfNeeded() {
		return domain.Video{}, domain.SessionExpired
	}
	if hit, ok := c.cachedDetail(entry); ok {
		return c.withImages(parent, hit.video, hit.images)
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.Detail, params)
	if err != nil {
		return domain.Video{}, err
	}
	video, images, err := decodeDetail(body, entry)
	if err != nil {
		return domain.Video{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.Video{}, err
	}
	c.rememberDetail(video, images)
	return c.withImages(ctx, video, images)
}

func (c *Client) withImages(ctx context.Context, video domain.Video, images cardImages) (domain.Video, error) {
	video.CoverID = c.rememberCover(images.cover)
	video.AvatarID = c.rememberAvatar(images.avatar)
	if err := c.check(ctx); err != nil {
		return domain.Video{}, err
	}
	return video, nil
}

func (c *Client) rememberCover(location string) string {
	location, ok := normalizeCoverURL(location)
	if !ok {
		return ""
	}
	return c.registerCover(location)
}

// Each route validates and normalizes its public HTTPS location before registration.
func (c *Client) registerCover(location string) string {
	return c.registerImage(location, false)
}

// A full watch-later list can have 1000 covers and as many distinct faces.
// Keep separate eviction queues so avatars cannot displace video artwork.
func (c *Client) registerImage(location string, avatar bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.ctx.Err() != nil {
		return ""
	}
	order, ids := &c.order, c.coverIDs
	if avatar {
		order, ids = &c.avatarOrder, c.avatarIDs
	}
	if id := ids[location]; id != "" {
		return id
	}
	if len(*order) == c.registryLimit {
		delete(ids, c.urls[(*order)[0]])
		if (*order)[0] != c.accountAvatar {
			delete(c.urls, (*order)[0])
		}
		*order = (*order)[1:]
	}
	id := c.accountAvatar
	if !avatar || id == "" || c.urls[id] != location {
		id = c.newImage(location)
	}
	*order = append(*order, id)
	ids[location] = id
	return id
}

func (c *Client) newImage(location string) string {
	c.sequence++
	id := "cover-" + strconv.FormatUint(c.sequence, 10)
	c.urls[id] = location
	return id
}

// MatchesScope lets a composed media source verify this adapter's actual bound
// lifetime. Revisions alone are not identities across independent clients.
// This is a memory-only query and reveals no credential or request data.
func (c *Client) MatchesScope(scope *transport.Scope) bool {
	if c == nil || scope == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scope == scope && !c.closed && c.ctx.Err() == nil
}

func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.details, c.watch = nil, nil
	c.coverIDs, c.avatarIDs, c.accountAvatar = nil, nil, ""
	c.urls, c.order, c.avatarOrder = nil, nil, nil
	c.mu.Unlock()
	c.cancel()
}
