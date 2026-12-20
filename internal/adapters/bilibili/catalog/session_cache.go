package catalog

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	domain "my-bilibili/internal/catalog"
)

// Only metadata lives here. Playback still resolves each media input afresh.
type detailEntry struct {
	video   domain.Video
	images  cardImages
	expires time.Time
}

func (c *Client) cachedDetail(entry domain.Entry) (detailEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, hit := range c.details {
		if entry.Kind == domain.BVEntry && entry.ID != string(hit.video.ID) ||
			entry.Kind == domain.AVEntry && entry.ID != strconv.FormatInt(hit.video.ArchiveID, 10) {
			continue
		}
		if !time.Now().Before(hit.expires) {
			c.details = slices.Delete(c.details, i, i+1)
			break
		}
		copy(c.details[1:i+1], c.details[:i])
		c.details[0] = hit
		hit.video.Parts = slices.Clone(hit.video.Parts)
		return hit, true
	}
	return detailEntry{}, false
}

func (c *Client) rememberDetail(video domain.Video, images cardImages) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.details = slices.DeleteFunc(c.details, func(hit detailEntry) bool { return hit.video.ID == video.ID })
	if len(c.details) < 32 {
		c.details = append(c.details, detailEntry{})
	}
	copy(c.details[1:], c.details)
	video.Parts = slices.Clone(video.Parts)
	c.details[0] = detailEntry{video, images, time.Now().Add(2 * time.Minute)}
}

// A negative membership answer requires a complete, unambiguous list. Keep
// both keys because older rows may supply only one archive identifier.
type watchIndex struct {
	byVideo   map[domain.VideoID]int64
	byArchive map[int64]domain.VideoID
	complete  bool
	expires   time.Time
}

func indexWatchList(data map[string]json.RawMessage, rows []json.RawMessage) *watchIndex {
	count, countOK := number(data["count"])
	more, moreOK := boolean(data["has_more"])
	if count < 0 || data["count"] != nil && !countOK || data["has_more"] != nil && !moreOK {
		return nil
	}
	index := &watchIndex{
		byVideo:   make(map[domain.VideoID]int64),
		byArchive: make(map[int64]domain.VideoID),
		complete:  !more && count <= int64(len(rows)),
		expires:   time.Now().Add(20 * time.Second),
	}
	for _, raw := range rows {
		row, ok := object(raw)
		id, _ := text(row["bvid"])
		aid, _ := number(row["aid"])
		if !ok || id == "" && aid <= 0 || id != "" && !validBV(id) {
			return nil
		}
		bv := domain.VideoID(id)
		if id != "" {
			if prior, found := index.byVideo[bv]; found && prior != aid {
				return nil
			}
			index.byVideo[bv] = aid
		}
		if aid > 0 {
			if prior, found := index.byArchive[aid]; found && prior != bv {
				return nil
			}
			index.byArchive[aid] = bv
		}
	}
	return index
}

func (c *Client) watchSnapshot() (*watchIndex, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.watch, c.watchRevision
}

func (c *Client) publishWatch(index *watchIndex, revision uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed && revision == c.watchRevision {
		if index != nil && !index.complete {
			index = nil
		}
		c.watch = index
		c.watchRevision++
	}
}

func (c *Client) invalidateWatch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.watch = nil
	c.watchRevision++
}
