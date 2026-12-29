package app

import (
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

type completion uint8

const (
	stop completion = iota
	loopPart
	nextPart
	nextVideo
)

func (s *Session) SetModes(modes PlaybackModes) error {
	if err := s.active(); err != nil {
		return err
	}
	if s.video.IsLive() {
		return playback.Unsupported
	}
	s.settings.Modes = modes
	s.edits |= EditedModes
	s.completion = stop
	return nil
}

// Arm only when playing intent crosses EOF. Repeated native EOF samples
// cannot restart a canceled transition or retry a failed selection.
func (s *Session) onEnd() completion {
	if s.video.IsLive() || s.pending != nil || s.selected != s.playback || s.selectionError != catalog.None ||
		s.resume.active || s.initializing || !s.hasInput {
		return stop
	}
	modes := s.settings.Modes
	if modes.Loop {
		return loopPart
	}
	last := s.partIndex(s.playback) == len(s.video.Parts)-1
	if !last && modes.NextPart {
		return nextPart
	}
	if last && modes.NextVideo {
		return nextVideo
	}
	return stop
}

// AdvancePart runs on the client tick after history has observed EOF. The
// current visit owns part changes; only navigation can open a related video.
func (s *Session) AdvancePart() error {
	switch s.completion {
	case loopPart:
		s.completion = stop
		if s.usable(s.expiresAt) {
			return s.open(s.playback, s.input, s.expiresAt, true, 0, true)
		}
		return s.reopen(true, true, true)
	case nextPart:
		s.completion = stop
		return s.NextPart()
	}
	return nil
}

func (s *Session) CancelNextVideo() {
	if s.completion == nextVideo {
		s.completion = stop
	}
}
