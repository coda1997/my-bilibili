package transport

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode"

	"my-bilibili/internal/catalog"
)

// This anonymous identity is independent of Search's browser bootstrap. It is
// memory-only, never contains b_nut, and has the same lifetime as signing keys.
type anonymousIdentity struct {
	buvid3  string
	expires time.Time
}

func (i anonymousIdentity) usable(now time.Time) bool {
	return i.buvid3 != "" && now.Before(i.expires)
}

func recommendationServiceCode(code int64) catalog.Code {
	switch code {
	case -352:
		return catalog.VerificationRequired
	case -509:
		return catalog.RateLimited
	default:
		return serviceCode(code)
	}
}

// Unlike prepare, this operation belongs entirely to its caller's attempt.
// It neither joins nor extends the independent Search/PlayURL preparation.
func (s *Scope) prepareRecommendations(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	now := s.client.now()
	s.client.mu.Lock()
	if err := s.live(); err != nil {
		s.client.mu.Unlock()
		return err
	}
	if s.session != nil {
		s.client.mu.Unlock()
		return catalog.Unsupported
	}
	needKeys, needIdentity := !s.keys.usable(now), !s.recommendationIdentity.usable(now)
	s.client.mu.Unlock()
	options := requestOptions{verificationHTML: true}
	if needKeys {
		body, _, err := s.request(ctx, "https://api.bilibili.com/x/web-interface/nav", "", jsonLimit, options)
		if err != nil {
			return err
		}
		value, err := s.acceptJSONResponse(ctx, Nav, body, true)
		if err != nil {
			return err
		}
		keys, err := signingKeys(value, s.client.now())
		if err != nil {
			return err
		}
		s.client.mu.Lock()
		err = s.checkPreparationPublication(ctx)
		if err == nil {
			s.keys = keys
		}
		s.client.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if needIdentity {
		body, _, err := s.request(ctx, "https://api.bilibili.com/x/frontend/finger/spi", "", jsonLimit, options)
		if err != nil {
			return err
		}
		value, err := s.acceptJSONResponse(ctx, Recommendations, body, true)
		if err != nil {
			return err
		}
		b3, ok := text(value.data["b_3"])
		if !ok || len(b3) == 0 || len(b3) > 1024 || strings.ContainsFunc(b3, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) || (&http.Cookie{Name: "buvid3", Value: b3}).Valid() != nil {
			return catalog.InvalidResponse
		}
		identity := anonymousIdentity{buvid3: b3, expires: s.client.now().Add(signingLifetime)}
		s.client.mu.Lock()
		err = s.checkPreparationPublication(ctx)
		if err == nil {
			s.recommendationIdentity = identity
		}
		s.client.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return s.check(ctx)
}

// The caller holds client.mu; canceled or retired attempts cannot install data.
func (s *Scope) checkPreparationPublication(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return contextCode(err)
	}
	return s.live()
}
