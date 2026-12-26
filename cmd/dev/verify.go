package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type verifyResult struct {
	Name       string `json:"name"`
	Command    string `json:"command"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
}

type verifier struct {
	ctx     context.Context
	root    string
	run     func(*exec.Cmd) error
	display io.Writer
	steps   []verifyResult
}

func verifyCommand(ctx context.Context, root string, args []string, out, errOut io.Writer, run func(*exec.Cmd) error) error {
	flags := newFlags("verify", errOut)
	domain := flags.String("domain", "", "required: ui, protocol, playback, cloud or all")
	race := flags.Bool("race", false, "enable race detection (always enabled for cloud and all)")
	jsonOutput := flags.Bool("json", false, "write a JSON report to stdout")
	var snapshot string
	flags.Func("snapshot-dir", "absolute UI snapshot directory (ui, cloud or all)", func(path string) error {
		if !filepath.IsAbs(path) {
			return errors.New("expected an absolute directory path")
		}
		snapshot = path
		return nil
	})
	if err := parse(flags, args); err != nil {
		return err
	}
	var env []string
	if snapshot != "" {
		if *domain != "ui" && *domain != "cloud" && *domain != "all" {
			return errors.New("--snapshot-dir requires --domain ui, cloud or all")
		}
		if err := os.MkdirAll(snapshot, 0o700); err != nil {
			return fmt.Errorf("--snapshot-dir: %w", err)
		}
		env = []string{"BILI_UI_SNAPSHOT_DIR=" + snapshot}
	}
	v := verifier{ctx: ctx, root: root, run: run, display: out}
	if *jsonOutput {
		v.display = io.Discard
	}
	err := v.verify(*domain, *race, env)
	if *jsonOutput && len(v.steps) > 0 {
		report := struct {
			Domain string         `json:"domain"`
			Steps  []verifyResult `json:"steps"`
		}{*domain, v.steps}
		return errors.Join(err, printJSON(out, report))
	}
	return err
}

func (v *verifier) verify(domain string, race bool, snapshotEnv []string) error {
	test := func(name string, env []string, args ...string) error {
		flags := []string{"test", "-count=1"}
		if race || domain == "cloud" || domain == "all" {
			flags = append(flags, "-race")
		}
		return v.step(name, env, append(flags, args...)...)
	}
	switch domain {
	case "ui":
		if err := test("desktop", snapshotEnv, "./internal/desktop/..."); err != nil {
			return err
		}
		if err := test("UI e2e", nil, "-tags", "e2e", "./cmd/my-bilibili"); err != nil {
			return err
		}
		return v.mygoVet()
	case "protocol":
		if err := test("protocol", nil, "./internal/adapters/bilibili/...", "./internal/account", "./internal/catalog", "./cmd/bili-probe"); err != nil {
			return err
		}
		return test("fakebili e2e", nil, "-tags", "e2e", "-run", "^TestFakeBili", "./cmd/my-bilibili")
	case "playback":
		if err := test("playback", nil, "./internal/playback", "./internal/app", "./internal/history", "./internal/danmaku",
			"./internal/adapters/mpv/...", "./internal/desktop/pages/player", "./internal/desktop/danmaku", "./internal/desktop"); err != nil {
			return err
		}
		return test("player e2e", nil, "-tags", "e2e", "./cmd/my-bilibili")
	case "cloud", "all":
		if err := v.step("repository check", snapshotEnv, "run", "./cmd/dev", "check", "--race"); err != nil {
			return err
		}
		if err := test("e2e", snapshotEnv, "-tags", "e2e", "./..."); err != nil {
			return err
		}
		if err := v.mygoVet(); err != nil {
			return err
		}
		for _, target := range []string{"darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64"} {
			goos, arch, _ := strings.Cut(target, "/")
			env := []string{"GOOS=" + goos, "GOARCH=" + arch, "CGO_ENABLED=0"}
			for _, args := range [][]string{{"vet", "./..."}, {"build", "./..."}, {"vet", "-tags", "e2e", "./..."}, {"build", "-tags", "e2e", "./..."}} {
				if err := v.step(target+" "+strings.Join(args[:len(args)-1], " "), env, args...); err != nil {
					return err
				}
			}
		}
		return nil
	default:
		return fmt.Errorf("invalid --domain %q: expected ui, protocol, playback, cloud or all", domain)
	}
}

func (v *verifier) mygoVet() error {
	var dir bytes.Buffer
	lookup := []string{"list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo"}
	err := v.command("locate MyGo", nil, lookup, func(cmd *exec.Cmd) error {
		cmd.Stdout = &dir
		if err := v.run(cmd); err != nil {
			return err
		}
		if !filepath.IsAbs(strings.TrimSpace(dir.String())) {
			return errors.New("pinned MyGo module missing from cache")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return v.step("mygo vet", nil, "-C", strings.TrimSpace(dir.String()), "run", "-mod=readonly", "./cmd/mygo", "vet", v.root)
}

func (v *verifier) step(name string, env []string, args ...string) error {
	return v.command(name, env, args, v.run)
}

func (v *verifier) command(name string, env, args []string, run func(*exec.Cmd) error) error {
	cmd := exec.CommandContext(v.ctx, "go", args...)
	cmd.Dir = v.root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	cmd.Env = append(cmd.Env, env...)
	var log verifyTail
	cmd.Stdout, cmd.Stderr = &log, &log
	result := verifyResult{Name: name, Command: replayCommand(env, cmd.Args), Status: "pass"}
	start := time.Now()
	err := run(cmd)
	result.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Status = "fail"
		result.Output = strings.TrimSpace(string(log) + "\n" + err.Error())
		err = fmt.Errorf("%s: %w", name, err)
	}
	v.steps = append(v.steps, result)
	_, writeErr := fmt.Fprintf(v.display, "%s %s (%d ms) %s\n", result.Status, name, result.DurationMS, result.Command)
	if writeErr == nil && result.Output != "" {
		_, writeErr = fmt.Fprintln(v.display, result.Output)
	}
	return errors.Join(err, writeErr)
}

var plainShellWord = regexp.MustCompile(`^[a-zA-Z0-9_@%+=:,./-]+$`)

func replayCommand(env, argv []string) string {
	quote := func(word string) string {
		if plainShellWord.MatchString(word) {
			return word
		}
		return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
	}
	words := make([]string, 0, len(env)+len(argv))
	for _, assignment := range env {
		name, value, _ := strings.Cut(assignment, "=")
		words = append(words, name+"="+quote(value))
	}
	for _, arg := range argv {
		words = append(words, quote(arg))
	}
	return strings.Join(words, " ")
}

type verifyTail []byte

func (tail *verifyTail) Write(p []byte) (int, error) {
	const limit = 2048
	n := len(p)
	if n >= limit {
		*tail = append((*tail)[:0], p[n-limit:]...)
	} else {
		if excess := len(*tail) + n - limit; excess > 0 {
			*tail = (*tail)[excess:]
		}
		*tail = append(*tail, p...)
	}
	return n, nil
}
