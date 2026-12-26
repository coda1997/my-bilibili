package main

import (
	"testing"

	gui "github.com/egoist/mygo/ui"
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
	settings.Playback.Modes.Loop = true
	settings.Playback.Muted = true
	settings.Danmaku.Opacity = .5
	return settings, nil
}

func (s *slowPreferences) Save(p app.Preferences) error {
	s.saved = p
	return nil
}

func startSlowPreferences(t *testing.T) (*coreHarness, *slowPreferences) {
	t.Helper()
	h := newCoreHarness(t, false)
	store := &slowPreferences{release: make(chan struct{})}
	h.core.config.preferenceStore = store
	t.Cleanup(func() {
		if !channelDone(store.release) {
			close(store.release)
		}
	})
	startCore(t, h)
	return h, store
}

func TestOpenModeMenuFollowsLatePreferences(t *testing.T) {
	h, store := startSlowPreferences(t)
	a := shellForCore(h)
	ui := gui.NewTester(a.testView, 800, 600)
	t.Cleanup(ui.Close)
	openCore(t, h, "BV0000000001")
	a.syncViews()
	ui.Frame()
	if err := ui.Click("播放模式"); err != nil {
		t.Fatal(err)
	}
	if loop, ok := ui.AccessNamed("单集循环（优先）"); !ok || loop.Checked {
		t.Fatal("expected the initial loop switch to be off")
	}
	close(store.release)
	waitCore(t, h.core, func() bool { return h.core.preferences.loaded == nil })
	a.syncViews()
	a.refresh()
	ui.Frame()
	if loop, ok := ui.AccessNamed("单集循环（优先）"); !ok || !loop.Checked {
		t.Fatal("open switch did not show restored loop mode")
	}
	if err := ui.Click("自动播放下一集"); err != nil {
		t.Fatal(err)
	}
	if got := h.core.group.video.session.State().Modes; got != (app.PlaybackModes{Loop: true, NextPart: true}) {
		t.Fatal("editing another mode discarded restored loop mode", got)
	}
}

func TestLatePreferencesRespectExplicitDefaultRate(t *testing.T) {
	h, store := startSlowPreferences(t)
	openCore(t, h, "BV0000000001")
	session := h.core.group.video.session
	if err := session.SetRate(1); err != nil {
		t.Fatal(err)
	}
	close(store.release)
	waitCore(t, h.core, func() bool { return h.core.preferences.loaded == nil })
	if session.State().Rate != 1 || h.opener.engines[0].state.Rate != 1 {
		t.Fatal("late read replaced an explicit choice of the default speed")
	}
	if !session.Settings().Muted || !session.Settings().Modes.Loop || h.core.group.video.overlay.Settings().Opacity != .5 {
		t.Fatal("choosing a rate discarded other saved settings")
	}
	h.core.RequestClose(false)
	waitCore(t, h.core, func() bool { return h.core.closed })
	if store.saved.Playback.Rate != 1 || !store.saved.Playback.Muted || !store.saved.Playback.Modes.Loop {
		t.Fatal("explicit default was not persisted", store.saved)
	}
}

func TestLatePreferencesDoNotBlockOrOverwriteUserInput(t *testing.T) {
	h, store := startSlowPreferences(t)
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
	if store.saved.Playback.Rate != 1.5 || !store.saved.Playback.Muted || store.saved.Danmaku.Opacity != .5 {
		t.Fatal("last user input lost to slow load", store.saved)
	}
}
