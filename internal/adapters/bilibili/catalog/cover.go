package catalog

import (
	"bytes"
	"compress/gzip"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	domain "my-bilibili/internal/catalog"
)

const (
	maxCoverBytes  = 2 * 1024 * 1024
	maxCoverSide   = 4096
	maxCoverPixels = 4096 * 2160
)

func validCoverURL(raw string) bool {
	clean := func(value string) bool {
		return utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
	}
	if raw == "" || len(raw) > 4096 || !clean(raw) || strings.ContainsAny(raw, " #") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || !clean(u.Host) || !clean(u.Path) || strings.HasSuffix(u.Host, ":") {
		return false
	}
	query, err := url.QueryUnescape(u.RawQuery)
	if err != nil || !clean(query) {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(u.Hostname())
		return err == nil && ip.Is6()
	}
	return !strings.Contains(u.Hostname(), ":")
}

// Detail and search also return HTTP or scheme-relative archive locations.
// The general HTTPS check must only see the original input.
func normalizeCoverURL(raw string) (string, bool) {
	if strings.HasPrefix(raw, "//") {
		return archiveCoverURL("https:" + raw)
	}
	if location, ok := archiveCoverURL(raw); ok {
		return location, true
	}
	return raw, validCoverURL(raw)
}

// Recommendations and scheme upgrades require a public archive object.
// Reject queries, fragments and escapes before normalizing the URL.
func archiveCoverURL(raw string) (string, bool) {
	return publicImageURL(raw, "/bfs/archive/")
}

func publicImageURL(raw, prefix string) (string, bool) {
	if strings.ContainsAny(raw, "?#%") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	host := strings.ToLower(u.Host)
	if host != "i0.hdslb.com" && host != "i1.hdslb.com" && host != "i2.hdslb.com" {
		return "", false
	}
	name, ok := strings.CutPrefix(u.Path, prefix)
	if !ok {
		return "", false
	}
	stem, ext, ok := strings.Cut(name, ".")
	if !ok || len(stem) < 1 || len(stem) > 128 || ext != "jpg" && ext != "jpeg" && ext != "png" && ext != "gif" {
		return "", false
	}
	for _, b := range []byte(stem) {
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '-') {
			return "", false
		}
	}
	return "https://" + host + u.Path, true
}

func avatarURL(location string) string {
	if strings.HasPrefix(location, "//") {
		location = "https:" + location
	}
	face, ok := publicImageURL(location, "/bfs/face/")
	if !ok {
		return ""
	}
	return face + "@96w_96h_1c.jpg"
}

func (c *Client) rememberAvatar(location string) string {
	if face := avatarURL(location); face != "" {
		return c.registerImage(face, true)
	}
	return ""
}

// Keep the current account independent of the bounded creator image queue.
func (c *Client) SetAccountAvatar(location string) string {
	face := avatarURL(location)
	c.mu.Lock()
	defer c.mu.Unlock()
	if face != "" && c.urls[c.accountAvatar] == face {
		return c.accountAvatar
	}
	if c.avatarIDs[c.urls[c.accountAvatar]] != c.accountAvatar {
		delete(c.urls, c.accountAvatar)
	}
	c.accountAvatar = ""
	if face != "" && !c.closed && c.ctx.Err() == nil {
		if id := c.avatarIDs[face]; id != "" {
			c.accountAvatar = id
			return id
		}
		c.accountAvatar = c.newImage(face)
	}
	return c.accountAvatar
}

type imageLoad struct {
	shared bool
	done   chan struct{}
	cover  domain.Cover
	err    error
}

func (c *Client) Cover(parent context.Context, id string) (domain.Cover, error) {
	if err := c.check(parent); err != nil {
		return domain.Cover{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	c.mu.Lock()
	location, exists := c.urls[id]
	c.mu.Unlock()
	if !exists {
		return domain.Cover{}, domain.Unavailable
	}
	// Original artwork can exceed the decoder's pixel budget. Only request
	// the CDN thumbnail for a validated public archive object.
	if archive, ok := archiveCoverURL(location); ok {
		location = archive + "@320w_180h_1c.jpg"
	}
	for {
		c.mu.Lock()
		active := c.loading[location]
		if active == nil {
			active = &imageLoad{done: make(chan struct{})}
			c.loading[location] = active
			c.mu.Unlock()
			active.cover, active.err = c.fetchCover(ctx, location)
			if c.retryRead(ctx, active.err) {
				active.cover, active.err = c.fetchCover(ctx, location)
			}
			if err := c.check(ctx); err != nil {
				active.cover, active.err = domain.Cover{}, err
			}
			c.mu.Lock()
			delete(c.loading, location)
			close(active.done)
			c.mu.Unlock()
			result := active.cover
			if active.shared {
				result.RGBA = slices.Clone(result.RGBA)
			}
			return result, active.err
		}
		active.shared = true
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return domain.Cover{}, contextCode(ctx.Err())
		case <-active.done:
			if err := c.check(ctx); err != nil {
				return domain.Cover{}, err
			}
			if active.err == domain.Canceled || active.err == domain.Timeout {
				continue
			}
			cover := active.cover
			cover.RGBA = slices.Clone(cover.RGBA)
			return cover, active.err
		}
	}
}

func (c *Client) fetchCover(ctx context.Context, location string) (domain.Cover, error) {
	select {
	case c.coverSlot <- struct{}{}:
	case <-ctx.Done():
		return domain.Cover{}, contextCode(ctx.Err())
	}
	defer func() { <-c.coverSlot }()
	if err := c.check(ctx); err != nil {
		return domain.Cover{}, err
	}
	store, name := c.imageCache.store(location)
	if body := store.load(name); body != nil {
		if cover, err := decodeCover(body); err == nil {
			return cover, c.check(ctx)
		}
	}
	if err := c.check(ctx); err != nil {
		return domain.Cover{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return domain.Cover{}, domain.Invalid
	}
	req.Header.Set("Referer", publicReferer)
	req.Header.Set("User-Agent", publicUserAgent)
	response, err := c.coverTransport.RoundTrip(req)
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if failure := c.check(ctx); failure != nil {
			return domain.Cover{}, failure
		}
		return domain.Cover{}, domain.Network
	}
	if response == nil || response.Body == nil {
		return domain.Cover{}, domain.InvalidResponse
	}
	body, err := coverBody(response)
	if failure := c.check(ctx); failure != nil {
		return domain.Cover{}, failure
	}
	if err != nil {
		return domain.Cover{}, err
	}
	cover, err := decodeCover(body)
	if failure := c.check(ctx); failure != nil {
		return domain.Cover{}, failure
	}
	if err == nil {
		store.save(name, body)
	}
	return cover, err
}

func coverBody(response *http.Response) (body []byte, err error) {
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil && err == nil {
			body, err = nil, domain.Network
		}
	}()
	if response.StatusCode != http.StatusOK {
		switch {
		case response.StatusCode == http.StatusTooManyRequests:
			return nil, domain.RateLimited
		case response.StatusCode >= 500:
			return nil, domain.ServiceUnavailable
		case response.StatusCode == http.StatusForbidden:
			return nil, domain.Restricted
		default:
			return nil, domain.InvalidResponse
		}
	}
	var reader io.Reader = response.Body
	switch strings.ToLower(strings.TrimSpace(response.Header.Get("Content-Encoding"))) {
	case "", "identity":
	case "gzip":
		decoded, openErr := gzip.NewReader(response.Body)
		if openErr != nil {
			return nil, domain.InvalidResponse
		}
		defer decoded.Close()
		reader = decoded
	default:
		return nil, domain.InvalidResponse
	}
	body, readErr := io.ReadAll(io.LimitReader(reader, maxCoverBytes+1))
	if readErr != nil {
		return nil, domain.Network
	}
	if len(body) > maxCoverBytes {
		return nil, domain.InvalidResponse
	}
	return body, nil
}

func decodeCover(body []byte) (domain.Cover, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width < 1 || config.Height < 1 ||
		config.Width > maxCoverSide || config.Height > maxCoverSide || config.Width*config.Height > maxCoverPixels ||
		format != "jpeg" && format != "png" && format != "gif" {
		return domain.Cover{}, domain.InvalidResponse
	}
	decoded, actual, err := image.Decode(bytes.NewReader(body))
	if err != nil || actual != format {
		return domain.Cover{}, domain.InvalidResponse
	}
	bounds := decoded.Bounds()
	// A GIF's first image can occupy only part of its declared logical screen.
	// Decode and normalize that image, retaining the pre-decode canvas bound.
	width, height := bounds.Dx(), bounds.Dy()
	if width < 1 || height < 1 || width > config.Width || height > config.Height {
		return domain.Cover{}, domain.InvalidResponse
	}
	w, h := width, height
	if w > 320 {
		h = max(1, h*320/w)
		w = 320
	}
	if h > 180 {
		w = max(1, w*180/h)
		h = 180
	}
	cover := domain.Cover{Width: w, Height: h, RGBA: make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := decoded.At(bounds.Min.X+x*width/w, bounds.Min.Y+y*height/h).RGBA()
			i := (y*w + x) * 4
			cover.RGBA[i], cover.RGBA[i+1], cover.RGBA[i+2], cover.RGBA[i+3] = byte(r>>8), byte(g>>8), byte(b>>8), byte(a>>8)
		}
	}
	return cover, nil
}

// ArtworkKey retains only the CDN shard and public archive object's name.
// A transient ID, arbitrary HTTPS URL or signed media location cannot persist.
func (c *Client) ArtworkKey(id string) string {
	c.mu.Lock()
	location := c.urls[id]
	c.mu.Unlock()
	archive, ok := archiveCoverURL(location)
	if !ok {
		return ""
	}
	host, name, ok := strings.Cut(strings.TrimPrefix(archive, "https://"), ".hdslb.com/bfs/archive/")
	if !ok {
		return ""
	}
	return host + "." + name
}

func (c *Client) RestoreArtwork(key string) string {
	shard, name, ok := strings.Cut(key, ".")
	if !ok || shard != "i0" && shard != "i1" && shard != "i2" {
		return ""
	}
	location, ok := archiveCoverURL("https://" + shard + ".hdslb.com/bfs/archive/" + name)
	if !ok {
		return ""
	}
	return c.registerCover(location)
}
