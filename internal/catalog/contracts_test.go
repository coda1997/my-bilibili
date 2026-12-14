package catalog

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestFailureCodePreservesWrappedContentFailures(test *testing.T) {
	for _, code := range []Code{
		Invalid, Unsupported, Canceled, Timeout, Network, InvalidResponse, Unavailable, Restricted,
		LoginRequired, SessionExpired, VerificationRequired, RateLimited, ServiceUnavailable, QualityUnavailable, Closed,
	} {
		if got := FailureCode(fmt.Errorf("private detail: %w", code)); got != code {
			test.Errorf("wrapped %q became %q", code, got)
		}
	}
}

func TestFailureCodePrecedenceAndFallback(test *testing.T) {
	for _, sample := range []struct {
		err  error
		want Code
	}{
		{errors.Join(Network, context.Canceled, context.DeadlineExceeded), Timeout},
		{errors.Join(RateLimited, context.Canceled), Canceled},
		{errors.New(string(SessionExpired)), Unavailable},
		{Code("unknown"), Unavailable},
		{None, Unavailable},
		{nil, Unavailable},
	} {
		if got := FailureCode(sample.err); got != sample.want {
			test.Errorf("failure %v mapped to %q, want %q", sample.err, got, sample.want)
		}
	}
}
