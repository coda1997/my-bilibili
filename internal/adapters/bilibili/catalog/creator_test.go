package catalog

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func TestCreatorResolvesSelfWithoutCachedAccountMID(t *testing.T) {
	svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/nav":
			return response([]byte(`{"code":0,"data":{"isLogin":true,"mid":9,"wbi_img":{"img_url":"https://keys.invalid/0123456789abcdef0123456789abcdef.png","sub_url":"https://keys.invalid/fedcba9876543210fedcba9876543210.png"}}}`)), nil
		case "/x/space/wbi/acc/info":
			return response([]byte(`{"code":0,"data":{"mid":9,"name":"UP","sign":""}}`)), nil
		case "/x/relation/stat":
			return response([]byte(`{"code":0,"data":{"mid":9,"following":0,"follower":0}}`)), nil
		}
		return nil, domain.Invalid
	}))
	t.Cleanup(func() { svc.Close(); <-svc.Done() })
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0}]}`))
	if err := svc.Activate(1, material); err != nil {
		t.Fatal(err)
	}
	scope, err := svc.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, nil)
	defer c.Close()
	if p, err := c.Creator(t.Context(), 9); err != nil || !p.Self {
		t.Fatal(p, err)
	}
}

func TestCreatorRelationAndIdentity(t *testing.T) {
	info := []byte(`{"data":{"mid":9,"name":"UP","sign":"a\nb","is_followed":true}}`)
	stats := []byte(`{"data":{"mid":9,"follower":20,"following":2}}`)
	profile, _, err := decodeCreator(info, stats, 9, true)
	if err != nil || profile.Name != "UP" || !profile.Followed || profile.Sign != "a b" || profile.Followers != 20 || profile.Following != 2 {
		t.Fatal(profile, err)
	}
	guest := []byte(`{"data":{"mid":9,"name":"UP","sign":""}}`)
	if _, _, err := decodeCreator(guest, stats, 9, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := decodeCreator(guest, stats, 9, true); err != domain.InvalidResponse {
		t.Fatal("missing relation", err)
	}
	if _, _, err := decodeCreator(info, []byte(`{"data":{"mid":10,"follower":20,"following":2}}`), 9, true); err != domain.InvalidResponse {
		t.Fatal("mismatched statistics", err)
	}
}

func TestCreatorVideoPage(t *testing.T) {
	const body = `{"data":{"page":{"pn":2,"ps":20,"count":21},"list":{"vlist":[{"mid":9,"bvid":"BV0000000001","title":"A","author":"UP","length":"1:02:03","play":7,"created":123}]}}}`
	p, _, err := decodeCreatorVideos([]byte(body), 9, 2)
	if err != nil || p.TotalPages != 2 || len(p.Videos) != 1 || p.Videos[0].Duration != time.Hour+2*time.Minute+3*time.Second || p.Videos[0].Published != 123 {
		t.Fatal(p, err)
	}
	for _, invalid := range []string{`"pn":2`, `"ps":20`, `"mid":9`, `"length":"1:02:03"`, `"bvid":"BV0000000001"`} {
		if _, _, err := decodeCreatorVideos([]byte(strings.Replace(body, invalid, `"missing":0`, 1)), 9, 2); err != domain.InvalidResponse {
			t.Fatal(invalid, err)
		}
	}
}
