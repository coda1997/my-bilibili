package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageIconWithoutXcode(t *testing.T) {
	output := filepath.Join(t.TempDir(), "My Bilibili.app")
	resources := filepath.Join(output, "Contents", "Resources")
	if err := os.MkdirAll(resources, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := packageIcon("../..", output, io.Discard); err != nil {
		t.Fatal(err)
	}
	icon, err := os.ReadFile(filepath.Join(resources, "AppIcon.icns"))
	if err != nil {
		t.Fatal(err)
	}
	if len(icon) <= 8 || !bytes.HasPrefix(icon, []byte("icns")) {
		t.Fatal("expected a macOS icon in the app resources")
	}
}
