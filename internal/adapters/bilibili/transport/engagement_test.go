package transport

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestEngagementGuards(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached the network")
		return nil, nil
	})
	s := bind(t, c)
	for _, q := range []url.Values{{"aid": {"1"}}, {"bvid": {"BV0000000001"}}} {
		if _, err := s.JSON(t.Context(), Relation, q); err != catalog.LoginRequired {
			t.Fatal(err)
		}
	}
	if _, err := s.Engage(t.Context(), 1, catalog.EngagementChange{Action: catalog.Triple}); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	s = savingScope(t, c)
	for _, change := range []catalog.EngagementChange{{}, {Action: catalog.Coin}, {Action: catalog.Coin, Coins: 3}, {Action: catalog.Like, SelectLike: true}, {Action: catalog.Triple, Coins: 1}} {
		if _, err := s.Engage(t.Context(), 1, change); err != catalog.Invalid {
			t.Fatal(change, err)
		}
	}
}

func TestEngagementReceipts(t *testing.T) {
	for code, want := range map[int]catalog.Code{
		-104: catalog.InsufficientCoins, -111: catalog.LoginRequired, -509: catalog.RateLimited,
		-101: catalog.SessionExpired, 34002: catalog.OwnVideo, 34005: catalog.CoinLimit,
		65004: catalog.AlreadyLiked, 65006: catalog.NotLiked, 65008: catalog.AlreadyTripled, 999: catalog.ServiceUnavailable,
	} {
		calls := 0
		c := testClient(t, func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != http.MethodPost || req.URL.String() != "https://api.bilibili.com/x/web-interface/coin/add" ||
				req.ParseForm() != nil || req.PostForm.Encode() != "aid=42&csrf=SYNTHETIC_FORM&multiply=2&select_like=1" {
				t.Fatal("wrong form or endpoint")
			}
			return response(fmt.Sprintf(`{"code":%d,"message":"private"}`, code)), nil
		})
		body, err := savingScope(t, c).Engage(t.Context(), 42, catalog.EngagementChange{Action: catalog.Coin, Coins: 2, SelectLike: true})
		if body != nil || calls != 1 || err != want || catalog.FailureCode(err) != want {
			t.Fatalf("code %d: calls %d, got %v", code, calls, err)
		}
	}
}
