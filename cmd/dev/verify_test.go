package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestVerifyDomains(t *testing.T) {
	root := filepath.Join(t.TempDir(), "client checkout")
	module := filepath.Join(root, "pinned mygo")
	for _, tc := range []struct {
		domain string
		want   []string
	}{
		{"ui", []string{"./internal/desktop/...", "-tags e2e ./cmd/my-bilibili", "-C " + module + " run -mod=readonly ./cmd/mygo vet " + root}},
		{"protocol", []string{"./internal/adapters/bilibili/...", "./internal/account", "./internal/catalog", "./cmd/bili-probe", "-tags e2e -run ^TestFakeBili ./cmd/my-bilibili"}},
		{"playback", []string{"./internal/playback", "./internal/adapters/mpv/...", "./internal/desktop/pages/player", "./internal/danmaku", "./internal/history", "-tags e2e ./cmd/my-bilibili"}},
		{"cloud", []string{"go run ./cmd/dev check --race", "go test -count=1 -race -tags e2e ./...", "./cmd/mygo vet"}},
		{"all", []string{"go run ./cmd/dev check --race", "go test -count=1 -race -tags e2e ./...", "./cmd/mygo vet"}},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			var out bytes.Buffer
			var commands []string
			var argv [][]string
			args := []string{"--domain", tc.domain, "--json"}
			snapshot := filepath.Join(root, "UI's snapshots $HOME")
			if tc.domain == "ui" {
				args = append(args, "--race", "--snapshot-dir", snapshot)
			}
			run := func(cmd *exec.Cmd) error {
				if cmd.Dir != root || !slices.Contains(cmd.Env, "GOPROXY=off") {
					t.Fatalf("expected offline command at checkout root: %v", cmd.Args)
				}
				commands = append(commands, strings.Join(cmd.Args, " "))
				argv = append(argv, cmd.Args)
				switch cmd.Args[1] {
				case "list":
					fmt.Fprintln(cmd.Stdout, module)
				case "test":
					if slices.Contains(cmd.Args, "-race") != (tc.domain != "protocol" && tc.domain != "playback") {
						t.Fatalf("wrong race selection: %v", cmd.Args)
					}
					if tc.domain == "ui" && slices.Contains(cmd.Args, "./internal/desktop/...") {
						if info, err := os.Stat(snapshot); err != nil || !info.IsDir() || !slices.Contains(cmd.Environ(), "BILI_UI_SNAPSHOT_DIR="+snapshot) {
							t.Fatalf("missing snapshot directory or environment: %v", err)
						}
					}
				}
				return nil
			}
			if err := verifyCommand(t.Context(), root, args, &out, io.Discard, run); err != nil {
				t.Fatal(err)
			}
			var report struct {
				Domain string `json:"domain"`
				Steps  []struct {
					Name, Command, Status string
					Duration              *int64 `json:"duration_ms"`
				} `json:"steps"`
			}
			if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Domain != tc.domain || len(report.Steps) != len(commands) {
				t.Fatalf("unexpected report: %v\n%s", err, out.String())
			}
			for i, step := range report.Steps {
				if step.Name == "" || step.Command == "" || step.Status != "pass" || step.Duration == nil || *step.Duration < 0 {
					t.Fatalf("invalid step: %+v", step)
				}
				if runtime.GOOS != "windows" {
					wantDir := ""
					if tc.domain == "ui" && slices.Contains(argv[i], "./internal/desktop/...") {
						wantDir = snapshot
					}
					checkVerifyReplay(t, step.Command, argv[i], wantDir)
				}
			}
			for _, want := range tc.want {
				if !strings.Contains(strings.Join(commands, "\n"), want) {
					t.Errorf("missing %q in %v", want, commands)
				}
			}
			if tc.domain == "cloud" || tc.domain == "all" {
				for _, os := range []string{"darwin", "windows"} {
					for _, arch := range []string{"amd64", "arm64"} {
						for _, cmd := range []string{"vet ./...", "build ./...", "vet -tags e2e ./...", "build -tags e2e ./..."} {
							want := "GOOS=" + os + " GOARCH=" + arch + " CGO_ENABLED=0 go " + cmd
							if !strings.Contains(out.String(), want) {
								t.Errorf("missing %s", want)
							}
						}
					}
				}
			}
		})
	}
}

func checkVerifyReplay(t *testing.T, command string, argv []string, snapshot string) {
	t.Helper()
	const stub = `unset BILI_UI_SNAPSHOT_DIR
go() { printf '%s\0' "$BILI_UI_SNAPSHOT_DIR" go "$@"; }
`
	got, err := exec.CommandContext(t.Context(), "sh", "-c", stub+command).CombinedOutput()
	want := snapshot + "\x00" + strings.Join(argv, "\x00") + "\x00"
	if err != nil || string(got) != want {
		t.Errorf("replaying %q: %v\ngot  %q\nwant %q", command, err, got, want)
	}
}

func TestVerifyFailureExit(t *testing.T) {
	if os.Getenv("MY_BILIBILI_VERIFY_FAILURE") == "1" {
		os.Args = []string{"dev", "verify", "--domain", "ui", "--json"}
		main()
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestVerifyFailureExit$")
	cmd.Dir = testRepository(t) // No desktop package.
	cmd.Env = append(os.Environ(), "MY_BILIBILI_VERIFY_FAILURE=1")
	data, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("expected exit 1, got %v: %s", err, data)
	}
	var report struct{ Steps []verifyResult }
	if err := json.Unmarshal(data, &report); err != nil || len(report.Steps) != 1 ||
		report.Steps[0].Status != "fail" || !strings.Contains(report.Steps[0].Output, "desktop") {
		t.Fatalf("expected one failed step with Go diagnostics: %v\n%s", err, data)
	}
}

func TestVerifyMissingPinnedModule(t *testing.T) {
	var out bytes.Buffer
	err := verifyCommand(t.Context(), t.TempDir(), []string{"--domain", "ui"}, &out, io.Discard, func(cmd *exec.Cmd) error {
		if cmd.Args[1] == "-C" {
			t.Fatal("ran vet without pinned module")
		}
		return nil
	})
	if err == nil || !strings.Contains(out.String(), "pass desktop") || !strings.Contains(out.String(), "fail locate MyGo") {
		t.Fatalf("unexpected diagnostics: %v\n%s", err, out.String())
	}
}

func TestVerifyUsage(t *testing.T) {
	root := testRepository(t)
	var help bytes.Buffer
	err := execute(t.Context(), root, []string{"verify", "--help"}, io.Discard, &help)
	if !errors.Is(err, flag.ErrHelp) || !strings.Contains(usage, "dev verify --domain") || !strings.Contains(help.String(), "-snapshot-dir") {
		t.Fatalf("verify help: %v\n%s", err, help.String())
	}
	for _, args := range [][]string{
		nil, {"--domain", "live"}, {"--domain", "ui", "extra"},
		{"--domain", "ui", "--snapshot-dir", "relative"}, {"--domain", "ui", "--snapshot-dir="},
		{"--domain", "ui", "--snapshot-dir", filepath.Join(root, "go.mod")},
		{"--domain", "protocol", "--snapshot-dir", root},
	} {
		err := verifyCommand(t.Context(), root, args, io.Discard, io.Discard, func(*exec.Cmd) error {
			t.Fatalf("ran command with invalid arguments %v", args)
			return nil
		})
		if err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
