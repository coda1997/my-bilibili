package main

import (
	"context"
	"log"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

const historyHeartbeat = 15 * time.Second
const historyDrainLimit = time.Second

type historyProgress struct {
	aid, cid, seconds int64
}

type cloudHistory struct {
	// Only the UI thread samples playback and decides when to report.
	latest historyProgress
	state  playback.State
	seek   uint64
	next   time.Time

	mu      sync.Mutex
	queued  historyProgress
	pending []historyProgress
	wake    chan struct{}
	done    chan struct{}
	cancel  context.CancelFunc
	writing atomic.Bool
	changed atomic.Bool
}

func (c *clientCore) observeHistory(v *clientVideo) {
	if v == nil || v.retiring || v.live {
		return
	}
	s := v.session.State()
	if s.Video.IsLive() || s.WatchSequence == 0 || s.Resuming || s.ResumeError != catalog.None || s.PlaybackPart == "" {
		return
	}
	if c.watchedNavigation != v.navigation.Sequence || c.watchedSequence != s.WatchSequence {
		if c.group.cloud != nil {
			c.group.cloud.finishVisit()
		}
		c.visit++
		c.watchedNavigation, c.watchedSequence = v.navigation.Sequence, s.WatchSequence
	}
	for _, part := range s.Video.Parts {
		if part.ID == s.PlaybackPart {
			c.observeCloudHistory(s, part.Duration)
			return
		}
	}
}

func (c *clientCore) observeCloudHistory(s app.State, partDuration time.Duration) {
	g := c.group
	if !c.config.reportHistory || c.config.fixedReads || s.Video.ArchiveID <= 0 || s.Seeking {
		return
	}
	cid, err := strconv.ParseUint(string(s.PlaybackPart), 10, 63)
	if err != nil || cid == 0 {
		return
	}
	state := c.account.Snapshot()
	if state.Phase != account.SignedIn || !feedAccountMatches(state, g.scope.State()) {
		return
	}
	if g.cloud == nil {
		g.cloud = newCloudHistory(g.scope.Context(), g.catalog.ReportHistory)
	}
	p := s.Playback
	if p.Duration <= 0 {
		p.Duration = partDuration
	}
	g.cloud.observe(time.Now(), s.Video.ArchiveID, int64(cid), p, s.SeekSequence)
}

func (h *cloudHistory) observe(now time.Time, aid, cid int64, p playback.Snapshot, seek uint64) {
	settled := seek != h.seek
	playing := p.State == playback.Playing
	confirmed := playing || p.State == playback.Paused || p.State == playback.Ended || p.State == playback.Ready && settled
	if !confirmed || p.Duration <= 0 || p.Position < 0 {
		return
	}
	seconds := int64(min(p.Position, p.Duration) / time.Second)
	if p.State == playback.Ended {
		seconds = 1 + int64((p.Duration-1)/time.Second)
	}
	transition := p.State != h.state
	if playing && transition {
		h.next = now.Add(historyHeartbeat)
	}
	h.state, h.seek = p.State, seek
	// Do not overwrite a saved visit on startup. A confirmed seek to zero
	// is different from a new engine opening at zero.
	if h.latest.aid == 0 && seconds == 0 && !settled {
		return
	}
	sample := historyProgress{aid, cid, seconds}
	changed := sample != h.latest
	h.latest = sample
	if settled || !playing && (transition || changed) || playing && !now.Before(h.next) {
		h.flush()
		h.next = now.Add(historyHeartbeat)
	}
}

func (h *cloudHistory) finishVisit() {
	h.flush()
	h.mu.Lock()
	h.queued = historyProgress{}
	h.mu.Unlock()
	h.latest = historyProgress{}
	h.state = playback.Idle
	h.seek = 0
}

func (h *cloudHistory) flush() {
	p := h.latest
	if p.aid == 0 {
		return
	}
	// Only this visit's tail may be replaced. Even identical progress in a
	// later visit must update the cloud watch time.
	h.mu.Lock()
	if p == h.queued {
		h.mu.Unlock()
		return
	}
	if n := len(h.pending); n > 0 && h.pending[n-1] == h.queued {
		h.pending = h.pending[:n-1]
	}
	h.queued = p
	if len(h.pending) == 4 {
		h.pending = h.pending[1:]
	}
	h.pending = append(h.pending, p)
	h.writing.Store(true)
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func newCloudHistory(parent context.Context, report func(context.Context, int64, int64, int64) error) *cloudHistory {
	ctx, cancel := context.WithCancel(parent)
	h := &cloudHistory{wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel}
	go h.run(ctx, report)
	return h
}

func (h *cloudHistory) run(ctx context.Context, report func(context.Context, int64, int64, int64) error) {
	defer close(h.done)
	defer h.cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-h.wake:
			if !ok {
				return
			}
		}
		for ctx.Err() == nil {
			h.mu.Lock()
			if len(h.pending) == 0 {
				h.writing.Store(false)
				h.mu.Unlock()
				break
			}
			p := h.pending[0]
			h.pending = h.pending[1:]
			h.mu.Unlock()
			if err := report(ctx, p.aid, p.cid, p.seconds); err != nil {
				h.mu.Lock()
				if h.queued == p && !slices.Contains(h.pending, p) {
					h.queued = historyProgress{}
				}
				h.mu.Unlock()
				if ctx.Err() == nil {
					log.Printf("cloud history: %s", catalog.FailureCode(err))
				}
				continue
			}
			h.changed.Store(true)
		}
	}
}

func (h *cloudHistory) drain() {
	select {
	case <-h.done:
	case <-time.After(historyDrainLimit):
		h.cancel()
	}
}
