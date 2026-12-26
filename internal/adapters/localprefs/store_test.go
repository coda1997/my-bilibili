package localprefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"my-bilibili/internal/app"
	"my-bilibili/internal/danmaku"
)

func TestLocalPreferencesAtomicRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("HOME", root)
	t.Setenv("AppData", root)
	s := New()
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatalf("construction changed config directory: %v %v", files, err)
	}
	s.configDir = func() (string, error) { return root, nil }
	if got, err := s.Load(); err != nil || got != app.DefaultPreferences() {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	if err := s.Save(app.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "my-bilibili", "preferences.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := app.Preferences{
		Playback: app.PlaybackSettings{Quality: "32", Volume: .4, Muted: true, Rate: 1.5,
			Modes: app.PlaybackModes{NextPart: true, Loop: true, NextVideo: true}},
		Danmaku: danmaku.Settings{Visible: false, Opacity: .3, Speed: 1.5, FontSize: 30},
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || os.SameFile(before, after) {
		t.Fatal("preferences were not atomically replaced", err)
	}
	invalid := want
	invalid.Danmaku.Speed = 0
	if err := s.Save(invalid); err == nil {
		t.Fatal("invalid settings replaced good preferences")
	}
	if got, err := s.Load(); err != nil || got != want {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(want); err == nil {
		t.Fatal("failed rename reported success")
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatal("temporary file leaked", entries, err)
	}
}

func TestCorruptPreferencesReturnDefaults(t *testing.T) {
	root := t.TempDir()
	s := New()
	s.configDir = func() (string, error) { return root, nil }
	if err := s.Save(app.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	path, err := s.path()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []string{"{", "null", `{"Version":1}`, string(data) + "{}", strings.Repeat(" ", fileLimit) + string(data),
		strings.Replace(string(data), `"Rate":1`, `"Rate":9`, 1), strings.Replace(string(data), `"FontSize":24`, `"FontSize":0`, 1)} {
		if err := os.WriteFile(path, []byte(corrupt), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Load(); err == nil || got != app.DefaultPreferences() {
			t.Fatalf("corrupt file did not fall back: %+v %v", got, err)
		}
	}
}
