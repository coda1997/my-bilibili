package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/playback"
)

type PlaybackModes struct {
	NextPart, Loop, NextVideo bool
}

// Volume is the nonzero restore level, even while muted. Quality is an
// explicit choice, never the fallback returned for a particular part.
type PlaybackSettings struct {
	Quality QualityID
	Rate    float64
	Volume  float64
	Muted   bool
	Modes   PlaybackModes
}

type Preferences struct {
	Playback PlaybackSettings
	Danmaku  danmaku.Settings
}

type PreferenceStore interface {
	Load() (Preferences, error)
	Save(Preferences) error
}

func DefaultPreferences() Preferences {
	return Preferences{Playback: PlaybackSettings{Rate: 1, Volume: 1}, Danmaku: danmaku.DefaultSettings()}
}

func (id QualityID) valid() bool {
	return id != "" && len(id) <= 64 && utf8.ValidString(string(id)) && !strings.ContainsFunc(string(id), unicode.IsControl)
}

func (p PlaybackSettings) Validate() error {
	if p.Quality != "" && !p.Quality.valid() || p.Volume == 0 {
		return playback.Invalid
	}
	if err := (playback.Command{Kind: playback.Volume, Value: p.Volume}).Validate(); err != nil {
		return err
	}
	return (playback.Command{Kind: playback.Rate, Value: p.Rate}).Validate()
}

func (p Preferences) Validate() error {
	if err := p.Playback.Validate(); err != nil {
		return err
	}
	return p.Danmaku.Validate()
}

func (p PlaybackSettings) level() float64 {
	if p.Muted {
		return 0
	}
	return p.Volume
}

func (s *Session) Settings() PlaybackSettings { return s.settings }

// PreferenceEdits tracks explicit choices even when they match the startup
// defaults. The client combines edits across visits during a slow device read.
type PreferenceEdits uint8

const (
	EditedRate PreferenceEdits = 1 << iota
	EditedAudio
	EditedQuality
	EditedModes
	EditedDanmaku
)

func (s *Session) SettingsEdits() PreferenceEdits { return s.edits }

func (p Preferences) ApplyEdits(next Preferences, edits PreferenceEdits) Preferences {
	if edits&EditedRate != 0 {
		p.Playback.Rate = next.Playback.Rate
	}
	if edits&EditedAudio != 0 {
		p.Playback.Volume, p.Playback.Muted = next.Playback.Volume, next.Playback.Muted
	}
	if edits&EditedQuality != 0 {
		p.Playback.Quality = next.Playback.Quality
	}
	if edits&EditedModes != 0 {
		p.Playback.Modes = next.Playback.Modes
	}
	if edits&EditedDanmaku != 0 {
		p.Danmaku = next.Danmaku
	}
	return p
}

func (s *Session) sendSettings() error {
	if err := s.command(playback.Command{Kind: playback.Volume, Value: s.settings.level()}); err != nil {
		return err
	}
	if s.video.IsLive() {
		return nil
	}
	return s.command(playback.Command{Kind: playback.Rate, Value: s.settings.Rate})
}

// RestoreSettings also handles a device read finishing during startup. A
// resolution already in flight keeps its target until the next part.
func (s *Session) RestoreSettings(p PlaybackSettings) error {
	if s.closed {
		return playback.IsClosed
	}
	if err := p.Validate(); err != nil {
		return err
	}
	s.settings = p
	if s.controller.CanConfigure() && s.settingsSent {
		return s.sendSettings()
	}
	return nil
}
