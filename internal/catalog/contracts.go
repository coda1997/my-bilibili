package catalog

import (
	"context"
	"errors"
	"time"
)

type EntryKind uint8

const (
	BVEntry EntryKind = iota + 1
	AVEntry
	LiveEntry
)

// Entry is a locally parsed video or live room identity. Page zero selects the first part.
type Entry struct {
	Kind EntryKind
	ID   string
	Page int
}

type PartRef struct {
	Video VideoID
	Part  PartID
}

// Code is a safe content-operation category, never a raw service message.
type Code string

const (
	None                 Code = ""
	Invalid              Code = "invalid-input"
	Unsupported          Code = "unsupported"
	Canceled             Code = "canceled"
	Timeout              Code = "timeout"
	Network              Code = "network"
	InvalidResponse      Code = "invalid-response"
	Unavailable          Code = "unavailable"
	Restricted           Code = "restricted"
	LoginRequired        Code = "login-required"
	SessionExpired       Code = "session-expired"
	VerificationRequired Code = "verification-required"
	RateLimited          Code = "rate-limited"
	ServiceUnavailable   Code = "service-unavailable"
	QualityUnavailable   Code = "quality-unavailable"
	LiveOfflineCode      Code = "live-offline"
	LiveRoundCode        Code = "live-round"
	Closed               Code = "closed"
)

func (c Code) Error() string { return string(c) }

func FailureCode(err error) Code {
	if errors.Is(err, context.DeadlineExceeded) {
		return Timeout
	}
	if errors.Is(err, context.Canceled) {
		return Canceled
	}
	var code Code
	if errors.As(err, &code) {
		switch code {
		case Invalid, Unsupported, Canceled, Timeout, Network, InvalidResponse, Unavailable, Restricted,
			LoginRequired, SessionExpired, VerificationRequired, RateLimited, ServiceUnavailable, QualityUnavailable,
			LiveOfflineCode, LiveRoundCode, Closed,
			AlreadyLiked, NotLiked, CoinLimit, InsufficientCoins, OwnVideo, AlreadyTripled:
			return code
		}
	}
	return Unavailable
}

type Summary struct {
	CreatorID                         int64
	Views, Published, Danmaku         int64
	ID                                VideoID
	Title, Creator, CoverID, AvatarID string
	Duration                          time.Duration
}

type Page struct {
	Number, TotalPages, TotalResults int
	Videos                           []Summary
	Creators                         []Creator
	LiveRooms                        []LiveRoom
}

type SearchSource interface {
	SearchWithOptions(context.Context, string, int, SearchOptions) (Page, error)
}

// Cover owns normalized pixels without exposing a service URL to presentation.
type Cover struct {
	Width, Height int
	RGBA          []byte
}

// Image loading limits apply independently to each account scope.
const (
	ImageWorkers     = 6
	CoverCacheLimit  = 128
	AvatarCacheLimit = 512
)

// CoverSource may be called concurrently for different visible images.
type CoverSource interface {
	Cover(context.Context, string) (Cover, error)
}

type SearchPhase string

const (
	SearchInitial SearchPhase = "initial"
	SearchLoading SearchPhase = "loading"
	SearchReady   SearchPhase = "ready"
	SearchFailed  SearchPhase = "failed"
	SearchClosed  SearchPhase = "closed"
)

type SearchState struct {
	Phase                          SearchPhase
	Query                          string
	Options                        SearchOptions
	Generation                     uint64
	Results                        []Summary
	Creators                       []Creator
	LiveRooms                      []LiveRoom
	Page, TotalPages, TotalResults int
	LoadingMore, AtLimit           bool
	Error                          Code
}
