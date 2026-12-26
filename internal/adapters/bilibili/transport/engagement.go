package transport

import (
	"context"
	"net/url"
	"strconv"

	"my-bilibili/internal/catalog"
)

// Engage sends exactly one change. In particular a lost coin receipt must
// never cause a second POST.
func (s *Scope) Engage(parent context.Context, aid int64, change catalog.EngagementChange) ([]byte, error) {
	if parent == nil || aid <= 0 || change.Validate() != nil {
		return nil, catalog.Invalid
	}
	if s.epoch == 0 {
		return nil, catalog.LoginRequired
	}
	form := url.Values{"aid": {strconv.FormatInt(aid, 10)}}
	var path string
	switch change.Action {
	case catalog.Like, catalog.Unlike:
		path = "/x/web-interface/archive/like"
		form.Set("like", "1")
		if change.Action == catalog.Unlike {
			form.Set("like", "2")
		}
	case catalog.Coin:
		path = "/x/web-interface/coin/add"
		form.Set("multiply", strconv.Itoa(change.Coins))
		form.Set("select_like", "0")
		if change.SelectLike {
			form.Set("select_like", "1")
		}
	case catalog.Triple:
		path = "/x/web-interface/archive/like/triple"
	}
	ctx, finish := s.operation(parent)
	defer finish()
	body, _, err := s.request(ctx, "https://api.bilibili.com"+path, "", jsonLimit, requestOptions{credentials: true, feed: true, form: form})
	if err != nil {
		return nil, err
	}
	receipt, err := s.acceptJSONResponse(ctx, saveReceipt, body, true)
	if err == catalog.ServiceUnavailable {
		switch receipt.code {
		case -104:
			err = catalog.InsufficientCoins
		case -111:
			err = catalog.LoginRequired
		case 34002:
			err = catalog.OwnVideo
		case 34003:
			err = catalog.Invalid
		case 34005:
			err = catalog.CoinLimit
		case 65004:
			err = catalog.AlreadyLiked
		case 65006:
			err = catalog.NotLiked
		case 65008:
			err = catalog.AlreadyTripled
		}
	}
	if err != nil {
		return nil, err
	}
	return body, nil
}
