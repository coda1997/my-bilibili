package liveverify

import (
	"io"
	"os"

	"my-bilibili/internal/catalog"
)

func verificationDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700
}

func verificationOpen(path string, limit int64) (*os.File, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > limit {
		return nil, nil, catalog.Unavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() || opened.Size() != info.Size() {
		_ = file.Close()
		return nil, nil, catalog.Unavailable
	}
	return file, opened, nil
}

func verificationRead(path string, limit int64) ([]byte, error) {
	file, before, err := verificationOpen(path, limit)
	if err != nil {
		return nil, catalog.Unavailable
	}
	data, err := verificationReadFile(file, before, limit)
	if file.Close() != nil || err != nil {
		return nil, catalog.Unavailable
	}
	return data, nil
}

func verificationReadFile(file *os.File, before os.FileInfo, limit int64) ([]byte, error) {
	data, readErr := io.ReadAll(io.NewSectionReader(file, 0, limit+1))
	after, statErr := file.Stat()
	if readErr != nil || statErr != nil || int64(len(data)) > limit || int64(len(data)) != before.Size() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return nil, catalog.Unavailable
	}
	return data, nil
}

func checkVerificationExecutable(path string) error {
	file, before, err := verificationOpen(path, verificationExecutableLimit)
	if err != nil {
		return catalog.Unavailable
	}
	n, readErr := io.Copy(io.Discard, io.LimitReader(file, verificationExecutableLimit+1))
	after, statErr := file.Stat()
	closeErr := file.Close()
	if readErr != nil || statErr != nil || closeErr != nil || n != before.Size() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return catalog.Unavailable
	}
	return nil
}
