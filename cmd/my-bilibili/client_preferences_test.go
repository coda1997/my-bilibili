package main

import (
	"testing"

	"my-bilibili/internal/adapters/localprefs"
	"my-bilibili/internal/app"
	"my-bilibili/internal/danmaku"
)

func TestClientPreferencesSwitchAndRestart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	start := func() *coreHarness {
		h := newCoreHarness(t, false)
		h.core.config.preferenceStore = localprefs.New()
		startCore(t, h)
		waitCore(t, h.core, func() bool { return h.core.preferences.loaded == nil })
		return h
	}
	h := start()
	openCore(t, h, "BV0000000001")
	first := h.core.group.video
	modes := app.PlaybackModes{NextPart: true, NextVideo: true, Loop: true}
	dm := danmaku.Settings{Visible: false, FontSize: 26, Opacity: .35, Speed: 1.25}
	for _, err := range []error{first.overlay.Configure(dm), first.session.SetVolume(.35), first.session.ToggleMute(),
		first.session.SetRate(1.5), first.session.SetModes(modes), first.session.SelectQuality("32")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	waitCore(t, h.core, func() bool { return first.session.State().PlaybackQuality == "32" })
	check := func(h *coreHarness) {
		v := h.core.group.video
		engine := h.opener.engines[len(h.opener.engines)-1]
		if v.overlay.Settings() != dm || v.session.State().PlaybackQuality != "32" || v.session.State().Modes != modes ||
			engine.state.Rate != 1.5 || engine.state.Volume != 0 {
			t.Fatal("lost danmaku, quality, speed or mute", v.session.Settings(), v.overlay.Settings())
		}
	}
	openCore(t, h, "BV0000000002")
	check(h)
	// Close without an intervening tick: the last change must be flushed.
	if err := h.core.group.video.session.SetVolume(.45); err != nil {
		t.Fatal(err)
	}
	if err := h.core.group.video.session.ToggleMute(); err != nil {
		t.Fatal(err)
	}
	h.core.RequestClose(false)
	waitCore(t, h.core, func() bool { return h.core.closed })
	h = start()
	openCore(t, h, "BV0000000003")
	check(h)
	session := h.core.group.video.session
	if err := session.ToggleMute(); err != nil || session.State().Volume != .45 {
		t.Fatal("lost restore level", err)
	}
}

type slowPreferences struct {
	release chan struct{}
	saved   app.Preferences
}

func (s *slowPreferences) Load() (app.Preferences, error) {
	<-s.release
	settings := app.DefaultPreferences()
	settings.Playback.Rate = 2
	return settings, nil
}

func (s *slowPreferences) Save(p app.Preferences) error {
	s.saved = p
	return nil
}

func TestLatePreferencesDoNotBlockOrOverwriteUserInput(t *testing.T) {
	h := newCoreHarness(t, false)
	store := &slowPreferences{release: make(chan struct{})}
	h.core.config.preferenceStore = store
	t.Cleanup(func() {
		if !channelDone(store.release) {
			close(store.release)
		}
	})
	startCore(t, h)
	openCore(t, h, "BV0000000001")
	for _, rate := range []float64{.5, 1.25, 1.5} {
		if err := h.core.group.video.session.SetRate(rate); err != nil {
			t.Fatal(err)
		}
		h.core.Tick()
	}
	h.core.RequestClose(false)
	close(store.release)
	waitCore(t, h.core, func() bool { return h.core.closed })
	if store.saved.Playback.Rate != 1.5 {
		t.Fatal("last user input lost to slow load", store.saved)
	}
}
