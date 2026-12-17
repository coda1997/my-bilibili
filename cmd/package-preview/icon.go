package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func packageIcon(root, output string, stderr io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	source := filepath.Join(root, "internal", "previewbundle")
	resources := filepath.Join(output, "Contents", "Resources")
	// Command Line Tools and older Xcode installations lack Icon Composer.
	if err := exec.CommandContext(ctx, "xcrun", "--find", "ictool").Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fmt.Fprintln(stderr, "Icon Composer unavailable, using the default app icon")
		icon, err := os.ReadFile(filepath.Join(source, "AppIcon.icns"))
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(resources, "AppIcon.icns"), icon, 0644)
	}
	// Info.plist already declares both AppIcon keys emitted by actool.
	cmd := exec.CommandContext(ctx, "xcrun", "actool", filepath.Join(source, "AppIcon.icon"),
		"--compile", resources, "--platform", "macosx", "--target-device", "mac",
		"--minimum-deployment-target", "13.0", "--app-icon", "AppIcon",
		"--output-partial-info-plist", os.DevNull, "--output-format", "human-readable-text", "--warnings", "--errors")
	if log, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("compile AppIcon.icon: %w: %s", err, log)
	}
	return nil
}
