package transport

import (
	"context"
	"net/url"
	"strconv"

	"my-bilibili/internal/catalog"
)

func (s *Scope) SetFollowed(ctx context.Context, mid int64, followed bool) error {
	if ctx == nil || mid <= 0 || mid == s.VerifiedMID() {
		return catalog.Invalid
	}
	act := "2"
	if followed {
		act = "1"
	}
	return s.postForm(ctx, "/x/relation/modify", url.Values{
		"fid": {strconv.FormatInt(mid, 10)}, "act": {act}, "re_src": {"11"},
	})
}
