package app

import (
	"time"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

const liveReconnectMax = 3

var liveReconnectBackoff = [...]time.Duration{
	2 * time.Second,
	4 * time.Second,
	6 * time.Second,
}

type liveReconnectState struct {
	attempt    int
	nextAt     time.Time
	exhausted  bool
	generation uint64
}

func (s *Session) clearReconnect() {
	s.reconnect.attempt = 0
	s.reconnect.nextAt = time.Time{}
	s.reconnect.exhausted = false
}

// SelectLine switches to another validated live stream protocol/host line.
func (s *Session) SelectLine(id LineID) error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if !s.video.IsLive() {
		return playback.Unsupported
	}
	if !s.hasInput || s.selected != s.playback || s.pending != nil && s.pending.request.part != s.playback {
		return playback.Invalid
	}
	found := false
	for _, line := range s.lines {
		if line.ID == id {
			found = true
			break
		}
	}
	if !found {
		return catalog.Unavailable
	}
	if s.pending != nil && s.pending.request.purpose == qualityRequest && s.pending.request.line == id && s.pending.request.quality == s.selectedQuality {
		return nil
	}
	s.clearReconnect()
	s.selectedLine = id
	s.selectionError, s.selectionRetry = catalog.None, ""
	if id == s.playbackLine && s.selectedQuality == s.playbackQuality && s.controller.Snapshot().State != playback.Failed && s.controller.Snapshot().State != playback.Ended {
		if s.pending != nil && s.pending.request.purpose == qualityRequest {
			s.retireRequest()
		}
		return nil
	}
	s.submitTarget(qualityRequest, ResolveRequest{Part: s.playback, Quality: s.selectedQuality, Line: id}, true, 0, false)
	return nil
}

// RefreshLive re-fetches live room metadata and (if streaming) opens a fresh live edge.
func (s *Session) RefreshLive() error {
	if err := s.active(); err != nil {
		return err
	}
	if s.detailPhase == DetailFailed {
		s.loadDetail()
		return nil
	}
	if s.detailPhase != DetailReady || !s.video.IsLive() {
		return playback.Unsupported
	}
	s.clearReconnect()
	s.selectionError, s.selectionRetry = catalog.None, ""
	s.playbackRetryError = catalog.None
	s.loadDetail()
	return nil
}

func (s *Session) scheduleLiveReconnect(generation uint64) {
	if !s.video.IsLive() || s.video.Live.Status != catalog.LiveStreaming || !s.hasInput || s.pending != nil {
		return
	}
	if generation != 0 && generation == s.reconnect.generation {
		return
	}
	if generation != 0 {
		s.reconnect.generation = generation
	}
	if s.reconnect.attempt < liveReconnectMax {
		s.reconnect.attempt++
		delay := liveReconnectBackoff[min(s.reconnect.attempt-1, len(liveReconnectBackoff)-1)]
		s.reconnect.nextAt = s.now().Add(delay)
		s.reconnect.exhausted = false
		return
	}
	s.reconnect.nextAt = time.Time{}
	s.reconnect.exhausted = true
}

func (s *Session) tickLiveReconnect() {
	if s.closed || !s.video.IsLive() || s.video.Live.Status != catalog.LiveStreaming || s.pending != nil {
		return
	}
	if s.reconnect.nextAt.IsZero() || s.now().Before(s.reconnect.nextAt) {
		return
	}
	s.reconnect.nextAt = time.Time{}
	s.playbackRetryError = catalog.None
	s.selectionError, s.selectionRetry = catalog.None, ""
	s.submitTarget(playbackRequest, ResolveRequest{
		Part:    s.playback,
		Quality: s.playbackQuality,
		Line:    s.playbackLine,
	}, true, 0, false)
}

func (s *Session) stopLivePlayback() {
	s.clearReconnect()
	s.selectionError, s.selectionRetry = catalog.None, ""
	s.playbackRetryError = catalog.None
	s.playback = ""
	s.hasInput = false
	s.qualities, s.lines = nil, nil
	s.selectedQuality, s.playbackQuality = "", ""
	s.selectedLine, s.playbackLine = "", ""
	s.intent, s.retryIntent, s.initializing = false, false, false
	s.controller.Stop()
}

func (s *Session) handleLiveStatusError(code catalog.Code) bool {
	if !s.video.IsLive() {
		return false
	}
	switch code {
	case catalog.LiveOfflineCode:
		s.video.Live.Status = catalog.LiveOffline
	case catalog.LiveRoundCode:
		s.video.Live.Status = catalog.LiveRound
	default:
		return false
	}
	s.stopLivePlayback()
	return true
}
