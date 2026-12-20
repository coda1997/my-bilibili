package catalog

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ImageCache is shared only for public CDN thumbnails. The key is a digest of
// the validated URL including its size suffix. Files contain the fetch time
// and the encoded thumbnail. Modification time tracks use independently of TTL.
type ImageCache struct {
	covers, avatars imageStore
}

type imageStore struct {
	mu           sync.Mutex
	dir          string
	ttl          time.Duration
	budget, used int64
	entries      map[string]imageFile
}

type imageFile struct {
	size int64
	used time.Time
}

func NewImageCache(dir string) *ImageCache {
	if dir == "" {
		return nil
	}
	return &ImageCache{
		covers:  imageStore{dir: filepath.Join(dir, "covers"), ttl: 7 * 24 * time.Hour, budget: 500 << 20},
		avatars: imageStore{dir: filepath.Join(dir, "avatars"), ttl: 30 * 24 * time.Hour, budget: 100 << 20},
	}
}

func (cache *ImageCache) store(location string) (*imageStore, string) {
	if cache == nil {
		return nil, ""
	}
	var store *imageStore
	if raw, ok := strings.CutSuffix(location, "@320w_180h_1c.jpg"); ok {
		if normalized, valid := archiveCoverURL(raw); valid && normalized == raw {
			store = &cache.covers
		}
	} else if raw, ok := strings.CutSuffix(location, "@96w_96h_1c.jpg"); ok && avatarURL(raw) == location {
		store = &cache.avatars
	}
	if store == nil {
		return nil, ""
	}
	digest := sha256.Sum256([]byte(location))
	return store, hex.EncodeToString(digest[:]) + ".img"
}

func (s *imageStore) load(name string) []byte {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 8 || info.Size() > maxCoverBytes+8 {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxCoverBytes+9))
	if err != nil || int64(len(data)) != info.Size() {
		return nil
	}
	now := time.Now()
	age := now.Sub(time.Unix(int64(binary.BigEndian.Uint64(data)), 0))
	if age < 0 || age >= s.ttl {
		s.remove(name)
		return nil
	}
	if os.Chtimes(path, now, now) == nil && s.entries != nil {
		s.entries[name] = imageFile{info.Size(), now}
	}
	return data[8:]
}

func (s *imageStore) remove(name string) bool {
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !os.IsNotExist(err) {
		return false
	}
	s.used -= s.entries[name].size
	delete(s.entries, name)
	return true
}

func (s *imageStore) initialize() bool {
	if s.entries != nil {
		return true
	}
	if os.MkdirAll(s.dir, 0700) != nil {
		return false
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return false
	}
	s.entries = make(map[string]imageFile, len(files))
	for _, file := range files {
		stem, ok := strings.CutSuffix(file.Name(), ".img")
		if !ok || len(stem) != 64 {
			continue
		}
		if _, err := hex.DecodeString(stem); err != nil {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		s.entries[file.Name()] = imageFile{info.Size(), info.ModTime()}
		s.used += info.Size()
	}
	return true
}

// Cache failures are misses. Only replace an existing file after a complete
// write and close, and evict only files belonging to this thumbnail store.
func (s *imageStore) save(name string, body []byte) {
	if s == nil || len(body) == 0 || len(body) > maxCoverBytes {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.initialize() {
		return
	}
	file, err := os.CreateTemp(s.dir, ".image-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	now := time.Now()
	var header [8]byte
	binary.BigEndian.PutUint64(header[:], uint64(now.Unix()))
	if _, err = file.Write(header[:]); err == nil {
		_, err = file.Write(body)
	}
	if file.Close() != nil || err != nil || os.Rename(file.Name(), filepath.Join(s.dir, name)) != nil {
		return
	}
	size := int64(len(body) + len(header))
	s.used += size - s.entries[name].size
	s.entries[name] = imageFile{size, now}
	for s.used > s.budget {
		oldest := ""
		for key, entry := range s.entries {
			if oldest == "" || entry.used.Before(s.entries[oldest].used) {
				oldest = key
			}
		}
		if oldest == "" || !s.remove(oldest) {
			break
		}
	}
}
