package catalog

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	domain "my-bilibili/internal/catalog"
)

func TestInteractiveImageRegistryKeepsMultipleListsAndIsBounded(t *testing.T) {
	base, _ := testClient(t, nil, nil)
	c := NewInteractive(base.scope, nil, nil)
	defer c.Close()
	const first = "https://i0.hdslb.com/bfs/archive/first.jpg"
	id := c.rememberCover(first)
	for i := range 2500 {
		c.rememberCover(fmt.Sprintf("https://i0.hdslb.com/bfs/archive/%d.jpg", i))
	}
	if id == "" || c.rememberCover(first) != id || c.urls[id] != first {
		t.Fatal("restoring history and loading two lists displaced the home image")
	}
	for i := 2500; i < c.registryLimit; i++ {
		c.rememberCover(fmt.Sprintf("https://i0.hdslb.com/bfs/archive/%d.jpg", i))
	}
	if c.rememberCover(first) == id || len(c.coverIDs) != c.registryLimit || len(c.urls) != c.registryLimit {
		t.Fatal("eviction left a stale image handle or an unbounded index")
	}
}

func TestDetailCacheIsDetachedExpiresAndRetiresWithScope(t *testing.T) {
	requests := 0
	c, service := testClient(t, func(req *http.Request) (*http.Response, error) {
		requests++
		return response(envelope(detailData())), nil
	}, nil)
	entry := domain.Entry{Kind: domain.BVEntry, ID: "BV0000000001"}
	first, err := c.Detail(t.Context(), entry)
	if err != nil {
		t.Fatal(err)
	}
	first.Parts[0].Title = "changed"
	second, err := c.Detail(t.Context(), domain.Entry{Kind: domain.AVEntry, ID: "1", Page: 2})
	if err != nil || second.Parts[0].Title == "changed" || requests != 1 {
		t.Fatal("cache lost canonical identity or aliased the caller's parts", err, requests)
	}
	c.details[0].expires = time.Now().Add(-time.Second)
	if _, err := c.Detail(t.Context(), entry); err != nil || requests != 2 {
		t.Fatal("expired metadata reused", err, requests)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Detail(ctx, entry); err != domain.Canceled {
		t.Fatal("canceled request read cached metadata", err)
	}
	service.Close()
	if _, err := c.Detail(t.Context(), entry); err == nil {
		t.Fatal("retired scope returned metadata")
	}
}

func TestWatchLaterIndexRejectsReadsFromBeforeChange(t *testing.T) {
	c := &Client{}
	_, revision := c.watchSnapshot()
	c.invalidateWatch()
	c.publishWatch(&watchIndex{complete: true}, revision)
	if hit, _ := c.watchSnapshot(); hit != nil {
		t.Fatal("old list replaced a change")
	}
}
