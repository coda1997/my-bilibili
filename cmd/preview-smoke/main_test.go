package main

import (
	"io"
	"strings"
	"testing"
)

const wantStageNames = "full, fullscreen, source, danmaku, client, recommendations, recommendations-signed-in"

func TestSmokeHelpListsStagesWithoutIdentity(test *testing.T) {
	for _, option := range []string{"-h", "--help"} {
		var stderr strings.Builder
		if err := command([]string{option}, io.Discard, &stderr); err != nil {
			test.Errorf("%s: %v", option, err)
		}
		help := strings.Join(strings.Fields(stderr.String()), " ")
		if !strings.Contains(help, `-stage string one of: `+wantStageNames+` (default "full")`) {
			test.Errorf("%s: missing stage choices or default in %q", option, help)
		}
	}
}

func TestSmokeInvalidStageListsChoices(test *testing.T) {
	path := test.TempDir()
	digest := strings.Repeat("0", 64)
	err := command([]string{"-stage", "unknown", "-app", path, "-output", path,
		"-app-sha256", digest, "-driver-sha256", digest}, io.Discard, io.Discard)
	if err == nil || err.Error() != "stage must be one of: "+wantStageNames {
		test.Fatalf("unexpected stage error: %v", err)
	}
}

func TestSmokeRejectsUnknownFlag(test *testing.T) {
	for _, args := range [][]string{{"-unknown", "-h"}, {"--help", "-unknown"}} {
		err := command(args, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
			test.Errorf("%v: unexpected flag error: %v", args, err)
		}
	}
}

func TestFullscreenRequiresExplicitForegroundApproval(t *testing.T) {
	path := t.TempDir()
	digest := strings.Repeat("0", 64)
	for _, flags := range [][]string{{"-stage", "fullscreen"}, {"-stage", "fullscreen", "-allow-foreground=false"}, {"-stage", "client", "-allow-foreground"}, {"-allow-foreground"}} {
		args := append(flags, "-app", path, "-output", path, "-app-sha256", digest, "-driver-sha256", digest)
		err := command(args, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "-stage fullscreen -allow-foreground") {
			t.Errorf("%v: expected foreground guard before artifact checks, got %v", flags, err)
		}
	}
}

func TestApprovedFullscreenStillRequiresArtifactIdentity(t *testing.T) {
	path := t.TempDir()
	err := command([]string{"-stage", "fullscreen", "-allow-foreground", "-app", path, "-output", path,
		"-app-sha256", strings.Repeat("0", 64), "-driver-sha256", strings.Repeat("0", 64)}, io.Discard, io.Discard)
	if err == nil || strings.Contains(err.Error(), "-allow-foreground") {
		t.Fatalf("approved fullscreen did not reach platform and artifact checks: %v", err)
	}
}
