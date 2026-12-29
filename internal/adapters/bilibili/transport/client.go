// Package transport owns fixed, scope-bound Bilibili requests.
package transport

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/sessiondata"
	"my-bilibili/internal/catalog"
)

const requestLimit = 10 * time.Second
const jsonLimit = 1 << 20
const segmentLimit = 4 << 20
const concurrencyLimit = 4
const publicReferer = "https://www.bilibili.com/"
const liveReferer = "https://live.bilibili.com/"
const publicUserAgent = "my-bilibili-p0/1"

type SessionState struct {
	Revision, AccountEpoch, ExpiredEpoch uint64
	Authenticated, Closed                bool
}

type Route uint8

const (
	Nav Route = iota + 1
	Search
	Detail
	PlayURL
	DanmakuView
	DanmakuSegment
	Recommendations
	Related
	Comments
	CommentPage
	CommentReplies
	LibraryAccount
	Following
	CloudHistory
	HistorySearch
	HistoryShadow
	WatchLater
	FavoriteFolders
	FavoriteVideos
	Relation
	CreatorInfo
	CreatorStats
	CreatorVideos
	LiveRecommend
	LiveFollowing
	LiveRoomInfo
	LiveAnchorInfo
	LivePlayInfo
)

func (r Route) library() bool { return r >= LibraryAccount && r <= Relation }

func (r Route) liveRoute() bool { return r >= LiveRecommend && r <= LivePlayInfo }

func (r Route) scopedRead() bool {
	return r.library() || r == CommentPage || r == CommentReplies || r >= CreatorInfo && r <= CreatorVideos || r == LiveFollowing
}

type Client struct {
	mu                     sync.Mutex
	roundTripper           http.RoundTripper
	slots                  chan struct{}
	current                *Scope
	revision, expiredEpoch uint64
	closed                 bool
	workers                sync.WaitGroup
	done                   chan struct{}
	now                    func() time.Time
}

// Scope is opaque and remains bound to its original account revision. All of
// its mutable fields are protected by the owning Client's mutex.
type Scope struct {
	client                        *Client
	ctx                           context.Context
	cancel                        context.CancelFunc
	revision, epoch, expiredEpoch uint64
	retired                       bool
	displayName, displayFace      string
	verifiedMID                   int64
	session                       *sessiondata.Session
	keys                          keyset
	browser                       browserState
	preparing                     *preparation
	recommendationIdentity        anonymousIdentity
}

func New(roundTripper http.RoundTripper) *Client {
	if roundTripper == nil {
		protocols := new(http.Protocols)
		protocols.SetHTTP1(true)
		roundTripper = &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: requestLimit}).DialContext, TLSHandshakeTimeout: requestLimit, DisableKeepAlives: true, Protocols: protocols}
	}
	c := &Client{roundTripper: roundTripper, slots: make(chan struct{}, concurrencyLimit), done: make(chan struct{}), now: time.Now}
	c.replace(0, nil, 0)
	return c
}

func (*Client) Format(s fmt.State, _ rune)   { _, _ = io.WriteString(s, "[private service client]") }
func (*Client) MarshalJSON() ([]byte, error) { return []byte("null"), nil }
func (Scope) Format(s fmt.State, _ rune)     { _, _ = io.WriteString(s, "[private service scope]") }
func (Scope) MarshalJSON() ([]byte, error)   { return []byte("null"), nil }

// Activate and Revoke are memory-only publisher leaf transactions. They never
// call injected transports, clocks, managers or callbacks, nor join workers.
func (c *Client) Activate(epoch uint64, material account.Material) error {
	if epoch == 0 {
		return account.Invalid
	}
	session, err := sessiondata.Decode(material, time.Now())
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return account.Closed
	}
	c.replace(epoch, session, 0)
	profile := material.Profile()
	c.current.setDisplayProfile(profile.Name, profile.Face)
	if profile.MID > 0 {
		c.current.verifiedMID = profile.MID
	}
	// Missing optional fields fall back to the regular scoped nav request.
	if keys, err := keysFromURLs(profile.ImageURL, profile.SubURL, time.Now()); err == nil {
		c.current.keys = keys
	}
	return nil
}
func (c *Client) Revoke(epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || epoch == 0 || c.current.epoch != epoch || c.current.retired {
		return
	}
	c.replace(0, nil, 0)
}

func (c *Client) replace(epoch uint64, session *sessiondata.Session, expired uint64) {
	if c.current != nil {
		c.current.retire()
	}
	c.revision++
	ctx, cancel := context.WithCancel(context.Background())
	c.current = &Scope{client: c, ctx: ctx, cancel: cancel, revision: c.revision, epoch: epoch, session: session, expiredEpoch: expired}
	c.expiredEpoch = expired
}
func (s *Scope) retire() {
	s.retired = true
	s.verifiedMID = 0
	s.displayName, s.displayFace = "", ""
	s.session = nil
	s.keys = keyset{}
	s.browser = browserState{}
	s.preparing = nil
	s.recommendationIdentity = anonymousIdentity{}
	s.cancel()
}
func (s *Scope) VerifiedMID() int64 {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.verifiedMID
}
func (c *Client) State() SessionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	state := c.current.state()
	state.ExpiredEpoch = c.expiredEpoch
	return state
}
func (s *Scope) State() SessionState {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.state()
}
func (s *Scope) state() SessionState {
	closed := s.retired || s.client.closed
	return SessionState{Revision: s.revision, AccountEpoch: s.epoch, ExpiredEpoch: s.expiredEpoch, Authenticated: s.epoch > 0 && !closed, Closed: closed}
}
func (c *Client) Bind() (*Scope, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, catalog.Closed
	}
	return c.current, nil
}
func (s *Scope) Context() context.Context { return s.ctx }

// Close cancels synchronously; Done joins scope-owned preparation and transport
// cleanup. Feature owners remain responsible for joining their request callers.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.current.retire()
	c.mu.Unlock()
	go func() {
		c.workers.Wait()
		if closer, ok := c.roundTripper.(interface{ CloseIdleConnections() }); ok {
			closer.CloseIdleConnections()
		}
		close(c.done)
	}()
}
func (c *Client) Done() <-chan struct{} { return c.done }

func (s *Scope) live() error {
	if s.client.closed {
		return catalog.Closed
	}
	if s.retired || s.client.current != s || s.ctx.Err() != nil {
		return catalog.Canceled
	}
	return nil
}
func contextCode(err error) catalog.Code {
	if err == context.DeadlineExceeded {
		return catalog.Timeout
	}
	return catalog.Canceled
}
func (s *Scope) check(ctx context.Context) error {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.checkLocked(ctx)
}

func (s *Scope) checkLocked(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return contextCode(err)
	}
	return s.live()
}

// ExpireIfNeeded checks the bound credential even when no request is due.
// The session is immutable. Sample the clock outside the publisher lock and
// recheck scope ownership before revoking it.
func (s *Scope) ExpireIfNeeded() bool {
	s.client.mu.Lock()
	session := s.session
	s.client.mu.Unlock()
	if session == nil || !session.Expired(s.client.now()) {
		return false
	}
	return s.expireSession(s.ctx) == catalog.SessionExpired
}

// Only the current scope can revoke its own session. A guest rejection has
// no account to expire, and a late response cannot retire a replacement scope.
func (s *Scope) expireSession(ctx context.Context) error {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if err := s.checkLocked(ctx); err != nil {
		return err
	}
	if s.epoch == 0 {
		return catalog.LoginRequired
	}
	s.expiredEpoch = s.epoch
	s.client.replace(0, nil, s.epoch)
	return catalog.SessionExpired
}

func (s *Scope) operation(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(parent, requestLimit)
	joined := make(chan struct{})
	stop := context.AfterFunc(s.ctx, func() { cancel(); close(joined) })
	return ctx, func() {
		cancel()
		if !stop() {
			<-joined
		}
	}
}

func (s *Scope) JSON(ctx context.Context, route Route, params url.Values) ([]byte, error) {
	return s.get(ctx, route, params, true)
}
func (s *Scope) Protobuf(ctx context.Context, route Route, params url.Values) ([]byte, error) {
	return s.get(ctx, route, params, false)
}
func (s *Scope) get(parent context.Context, route Route, params url.Values, json bool) ([]byte, error) {
	ctx, finish := s.operation(parent)
	defer finish()
	request, err := routeRequest(route, params, json)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if (route == DanmakuView || route.library() || route == LiveFollowing) && s.epoch == 0 {
		return nil, catalog.LoginRequired
	}
	if route == Recommendations {
		if err := s.prepareRecommendations(ctx); err != nil {
			return nil, err
		}
	} else {
		if err := s.prepare(ctx, request.needs); err != nil {
			return nil, err
		}
	}
	query := request.params.Encode()
	if request.needs&wbiPreparation != 0 {
		now := s.client.now()
		s.client.mu.Lock()
		if err := s.live(); err != nil {
			s.client.mu.Unlock()
			return nil, err
		}
		keys := s.keys
		s.client.mu.Unlock()
		if !keys.usable(now) {
			return nil, catalog.ServiceUnavailable
		}
		query = sign(request.params, keys.mixin, now.Unix())
	}
	options := requestOptions{browser: request.needs&browserPreparation != 0, credentials: route != Related && route != Comments, feed: route.scopedRead()}
	origin := "https://api.bilibili.com"
	if route.liveRoute() {
		origin = "https://api.live.bilibili.com"
		options.referer = liveReferer
	}
	if route == Recommendations {
		options = requestOptions{feed: true, credentials: s.epoch != 0, anonymousFeed: s.epoch == 0}
	}
	body, _, err := s.request(ctx, origin+request.path, query, request.limit, options)
	if err != nil {
		return nil, err
	}
	if json {
		if _, err := s.acceptJSON(ctx, route, body); err != nil {
			return nil, err
		}
	} else if err := s.acceptProtobuf(ctx, body); err != nil {
		return nil, err
	}
	return body, nil
}
