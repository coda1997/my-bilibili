package catalog

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestPublicImagesPersistAcrossScopesAndCorruptionIsAMiss(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	body := syntheticImage(t, "png", 32, 18)
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) { calls++; return response(body), nil })
	const image = "https://i0.hdslb.com/bfs/archive/a.jpg"
	const face = "https://i0.hdslb.com/bfs/face/a.jpg"
	fetch := func() *ImageCache {
		t.Helper()
		c, private := withCover(t, rt)
		c.imageCache = NewImageCache(dir)
		id := c.SetAccountAvatar(face)
		if id != c.rememberAvatar(face) || c.SetAccountAvatar("") != "" {
			t.Fatal("creator alias lost")
		}
		for _, id := range []string{c.rememberCover(image), id, private} {
			if got, err := c.Cover(context.Background(), id); err != nil || got.Width != 32 {
				t.Fatalf("image %s: %v", id, err)
			}
		}
		c.Close()
		return c.imageCache
	}
	fetch()
	cache := fetch()
	if calls != 4 {
		t.Fatal("expected two public hits and two uncached non-CDN reads", calls)
	}
	store, name := cache.store(image + "@320w_180h_1c.jpg")
	store.save(name, []byte("bad image"))
	fetch()
	if calls != 6 {
		t.Fatal("corruption did not trigger replacement", calls)
	}
	cache.covers.ttl = 0
	if store.load(name) != nil {
		t.Fatal("stale image served")
	}
	if _, err := os.Stat(filepath.Join(store.dir, name)); !os.IsNotExist(err) {
		t.Fatal("expired entry retained")
	}
	if s, _ := cache.store(image + "?private=1@320w_180h_1c.jpg"); s != nil {
		t.Fatal("query string accepted for disk cache")
	}
}

func TestImageCacheEvictsLeastRecentlyUsedOnly(t *testing.T) {
	cache := NewImageCache(t.TempDir())
	key := func(id string) string {
		_, name := cache.store("https://i0.hdslb.com/bfs/archive/" + id + ".jpg@320w_180h_1c.jpg")
		return name
	}
	s := &cache.covers
	s.budget = 18
	s.save(key("a"), []byte{1})
	s.save(key("b"), []byte{2})
	if s.load(key("a")) == nil {
		t.Fatal("missing first image")
	}
	s.save(key("c"), []byte{3})
	if s.used > 18 || s.load(key("a")) == nil || s.load(key("b")) != nil || s.load(key("c")) == nil {
		t.Fatal("LRU eviction failed")
	}
}

func TestArtworkKeysRestoreOnlyPublicCDNObjects(t *testing.T) {
	first, id := withCover(t, nil)
	if first.ArtworkKey(id) != "" {
		t.Fatal("non-CDN image retained")
	}
	const location = "https://i1.hdslb.com/bfs/archive/cover-1.jpg"
	key := first.ArtworkKey(first.rememberCover(location))
	first.Close()
	next, _ := withCover(t, nil)
	if got := next.urls[next.RestoreArtwork(key)]; got != location {
		t.Fatal("artwork lost after restart")
	}
	for _, bad := range []string{"i3.photo.jpg", "i0.x/y.jpg", "i0.x.jpg?test", "https://i1.hdslb.com/bfs/archive/photo.jpg"} {
		if next.RestoreArtwork(bad) != "" {
			t.Fatal("invalid artwork key accepted")
		}
	}
}

func TestInteractiveImageRetryBudget(t *testing.T) {
	body := syntheticImage(t, "jpeg", 32, 18)
	for _, tc := range []struct {
		name      string
		status    int
		wantCalls int
	}{{"service", 503, 2}, {"restricted", 403, 1}, {"rate limited", 429, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c, id := withCover(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				r := response(body)
				if calls == 1 {
					r.StatusCode = tc.status
				}
				return r, nil
			}))
			c.retryReads = true
			_, err := c.Cover(context.Background(), id)
			if calls != tc.wantCalls || (err == nil) != (calls == 2) {
				t.Fatalf("unexpected recovery after %d requests: %v", calls, err)
			}
		})
	}
}
