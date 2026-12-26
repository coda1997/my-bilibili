// Package localprefs stores device preferences independently of account and history.
package localprefs

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"my-bilibili/internal/app"
)

const fileLimit = 4096

type fileData struct {
	Version int
	app.Preferences
}

type Store struct {
	configDir func() (string, error)
}

func New() *Store { return &Store{configDir: os.UserConfigDir} }

func (s *Store) path() (string, error) {
	dir, err := s.configDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("invalid preferences directory")
	}
	return filepath.Join(dir, "my-bilibili", "preferences.json"), nil
}

func (s *Store) Load() (app.Preferences, error) {
	defaults := app.DefaultPreferences()
	path, err := s.path()
	if err != nil {
		return defaults, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if !info.Mode().IsRegular() || info.Size() > fileLimit {
		return defaults, errors.New("invalid preferences file")
	}
	f, err := os.Open(path)
	if err != nil {
		return defaults, err
	}
	data, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return defaults, err
	}
	var record fileData
	if len(data) > fileLimit || json.Unmarshal(data, &record) != nil || record.Version != 1 || record.Preferences.Validate() != nil {
		return defaults, errors.New("invalid preferences data")
	}
	return record.Preferences, nil
}

func (s *Store) Save(p app.Preferences) (err error) {
	if err := p.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(fileData{Version: 1, Preferences: p})
	if err != nil {
		return err
	}
	path, err := s.path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".preferences-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
