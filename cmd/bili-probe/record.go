package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxRecordedBody = 9 << 20

type responseRecorder struct {
	dir   string
	next  http.RoundTripper
	mu    sync.Mutex
	count uint64
	err   error
}

type fixtureResponse struct {
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Status      int             `json:"status"`
	ContentType string          `json:"content_type,omitempty"`
	Body        json.RawMessage `json:"body,omitempty"`
	Omitted     string          `json:"body_omitted,omitempty"`
}

type capturedBody struct {
	io.ReadCloser
	recorder *responseRecorder
	request  fixtureResponse
	secrets  []string
	data     bytes.Buffer
	oversize bool
	once     sync.Once
}

func newResponseRecorder(path string) (*responseRecorder, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("invalid recording directory")
	}
	return &responseRecorder{dir: path}, nil
}

func (r *responseRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return resp, err
	}
	path := req.URL.Path
	if path == "" {
		path = "/"
	}
	body := &capturedBody{
		ReadCloser: resp.Body,
		recorder:   r,
		request: fixtureResponse{
			Method: req.Method, Path: path, Status: resp.StatusCode,
			ContentType: safeContentType(resp.Header.Get("Content-Type")),
		},
	}
	for _, cookie := range req.Cookies() {
		body.secrets = append(body.secrets, cookie.Value)
	}
	resp.Body = body
	return resp, nil
}

func safeContentType(value string) string {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		return ""
	}
	switch strings.ToLower(mediaType) {
	case "application/json", "application/octet-stream", "text/html", "text/plain":
		return strings.ToLower(mediaType)
	default:
		return "other"
	}
}

func (b *capturedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		remaining := maxRecordedBody - b.data.Len()
		if n > remaining {
			if remaining > 0 {
				_, _ = b.data.Write(p[:remaining])
			}
			b.oversize = true
		} else {
			_, _ = b.data.Write(p[:n])
		}
	}
	return n, err
}

func (b *capturedBody) Close() error {
	closeErr := b.ReadCloser.Close()
	b.once.Do(func() {
		if err := b.recorder.write(b.request, b.data.Bytes(), b.oversize, b.secrets); err != nil {
			b.recorder.fail(err)
		}
	})
	return closeErr
}

func (r *responseRecorder) write(entry fixtureResponse, body []byte, oversize bool, secrets []string) error {
	switch {
	case oversize:
		entry.Omitted = "response-too-large"
	default:
		candidate := body
		if !json.Valid(candidate) {
			if decoded, err := ungzip(body); err == nil && json.Valid(decoded) {
				candidate = decoded
			}
		}
		if json.Valid(candidate) {
			sanitized, banned, err := sanitizeJSONForResponse(candidate, entry.Path, secrets)
			if err != nil {
				entry.Omitted = "invalid-json"
			} else {
				if err := verifySanitizedForResponse(sanitized, banned, entry.Path); err != nil {
					return err
				}
				entry.Body = sanitized
			}
		} else if strings.Contains(strings.ToLower(entry.ContentType), "json") {
			entry.Omitted = "invalid-json"
		} else {
			entry.Omitted = "non-json"
		}
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	name := filepath.Join(r.dir, fmt.Sprintf("response-%04d.json", r.count))
	if _, err := os.Lstat(name); err == nil {
		return fmt.Errorf("fixture already exists")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("fixture path unavailable")
	}
	temp, err := os.CreateTemp(r.dir, ".bili-probe-*.tmp")
	if err != nil {
		return fmt.Errorf("create fixture")
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("secure fixture")
	}
	if _, err := temp.Write(append(encoded, '\n')); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write fixture")
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync fixture")
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close fixture")
	}
	if err := os.Rename(tempName, name); err != nil {
		return fmt.Errorf("publish fixture")
	}
	return nil
}

func (r *responseRecorder) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err == nil {
		r.err = err
	}
}

func (r *responseRecorder) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func ungzip(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(io.LimitReader(reader, maxRecordedBody+1))
}
