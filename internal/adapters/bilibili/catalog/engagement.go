package catalog

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func publicCount(raw json.RawMessage) domain.Count {
	n, ok := number(raw)
	if !ok || n < 0 {
		return domain.Count{}
	}
	return domain.Count{Value: n, Known: true}
}

func (c *Client) Relation(parent context.Context, aid int64) (domain.Relation, error) {
	if err := c.check(parent); err != nil {
		return domain.Relation{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.Relation, url.Values{"aid": {strconv.FormatInt(aid, 10)}})
	if err != nil {
		return domain.Relation{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.Relation{}, err
	}
	return decodeRelation(body)
}

func decodeRelation(body []byte) (domain.Relation, error) {
	data, _ := dataObject(body)
	liked, lOK := boolean(data["like"])
	fav, fOK := boolean(data["favorite"])
	coins, cOK := number(data["coin"])
	if !lOK || !fOK || !cOK || coins < 0 || coins > 2 {
		return domain.Relation{}, domain.InvalidResponse
	}
	return domain.Relation{Liked: liked, Favorite: fav, Coins: int(coins)}, nil
}

func (c *Client) Engage(parent context.Context, aid int64, change domain.EngagementChange) (domain.TripleReceipt, error) {
	if err := c.check(parent); err != nil {
		return domain.TripleReceipt{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.Engage(ctx, aid, change)
	if err != nil {
		return domain.TripleReceipt{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.TripleReceipt{}, err
	}
	if change.Action != domain.Triple {
		return domain.TripleReceipt{}, nil
	}
	return decodeTriple(body)
}

func decodeTriple(body []byte) (domain.TripleReceipt, error) {
	data, _ := dataObject(body)
	like, lOK := boolean(data["like"])
	coin, cOK := boolean(data["coin"])
	fav, fOK := boolean(data["fav"])
	count, nOK := number(data["multiply"])
	if !lOK || !cOK || !fOK || !nOK || count < 0 || count > 2 {
		return domain.TripleReceipt{}, domain.InvalidResponse
	}
	return domain.TripleReceipt{Liked: like, Coined: coin, Favorited: fav, Coins: int(count)}, nil
}
