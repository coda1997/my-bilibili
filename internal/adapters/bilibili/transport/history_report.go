package transport

import (
	"context"
	"net/url"
	"strconv"

	"my-bilibili/internal/catalog"
)

func (s *Scope) ReportHistory(parent context.Context, aid, cid, seconds int64) error {
	if parent == nil || aid <= 0 || cid <= 0 || seconds < 0 {
		return catalog.Invalid
	}
	return s.postForm(parent, "/x/v2/history/report", url.Values{
		"aid":      {strconv.FormatInt(aid, 10)},
		"cid":      {strconv.FormatInt(cid, 10)},
		"progress": {strconv.FormatInt(seconds, 10)},
		"platform": {"web"},
	})
}
