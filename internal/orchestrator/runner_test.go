package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type runnerTestObservation struct {
	Args   []string
	Prompt string
	Dir    string
	Env    string
}

func TestExecRunnerHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args[slices.Index(os.Args, "--")+1:]
	switch os.Getenv("RUNNER_TEST_MODE") {
	case "echo":
		prompt, _ := io.ReadAll(os.Stdin)
		dir, _ := os.Getwd()
		_ = json.NewEncoder(os.Stdout).Encode(runnerTestObservation{args, string(prompt), dir, os.Getenv("RUNNER_TEST_VALUE")})
		fmt.Fprint(os.Stderr, "helper stderr")
	case "exit":
		fmt.Fprint(os.Stdout, "before exit")
		os.Exit(7)
	case "wait":
		time.Sleep(30 * time.Second)
	case "large":
		chunk := bytes.Repeat([]byte("x"), 64<<10)
		for i := 0; i < MaxCapturedBytes/len(chunk)+2; i++ {
			_, _ = os.Stdout.Write(chunk)
			_, _ = os.Stderr.Write(chunk)
		}
	case "write":
		if err := os.WriteFile(args[0], []byte("final answer"), 0o600); err != nil {
			os.Exit(8)
		}
	}
	os.Exit(0)
}

func runnerTestCommand(t *testing.T, mode string, args ...string) (*ExecRunner, AgentRequest) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argv := append([]string{executable, "-test.run=^TestExecRunnerHelperProcess$", "--"}, args...)
	spec, err := ResolveProfile(ProfileCustom, argv)
	if err != nil {
		t.Fatal(err)
	}
	return NewExecRunner(spec), AgentRequest{
		Role: "implementation", TaskID: "ORC-002", Workdir: t.TempDir(),
		Env: []string{"GO_WANT_HELPER_PROCESS=1", "RUNNER_TEST_MODE=" + mode},
	}
}

func TestExecRunnerProfiles(t *testing.T) {
	want := ExecSpec{Executable: "codex", Args: []string{"exec", "-m", "copilot/gpt-6.1-sol", "-c", "model_reasoning_effort=\"high\"", "-s", "{sandbox}", "--ephemeral", "-C", "{workdir}", "-o", "{output_file}", "-"}}
	got, err := ResolveProfile(ProfileCodexGPT61SolHigh, nil)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ResolveProfile = %+v, %v", got, err)
	}
	for _, role := range []string{"implementation", "code-review"} {
		t.Run(role, func(t *testing.T) {
			runner, req := runnerTestCommand(t, "echo", got.Args...)
			req.Role = role
			req.OutputFile = filepath.Join(req.Workdir, "missing.txt")
			result, err := runner.Run(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			var observed runnerTestObservation
			if err := json.Unmarshal(result.Stdout, &observed); err != nil {
				t.Fatal(err)
			}
			expected := slices.Clone(want.Args)
			expected[6] = "workspace-write"
			if role == "code-review" {
				expected[6] = "read-only"
			}
			expected[9], expected[11] = req.Workdir, req.OutputFile
			if !reflect.DeepEqual(observed.Args, expected) {
				t.Fatalf("args = %q, want %q", observed.Args, expected)
			}
		})
	}
	argv := []string{"program with spaces", "one argument", ""}
	custom, err := ResolveProfile(ProfileCustom, argv)
	if err != nil || custom.Executable != argv[0] || !reflect.DeepEqual(custom.Args, argv[1:]) {
		t.Fatalf("custom = %+v, %v", custom, err)
	}
	argv[1] = "mutated"
	if custom.Args[0] != "one argument" {
		t.Fatal("custom profile aliases caller's args")
	}
	for _, tc := range []struct {
		name string
		argv []string
	}{{"unknown", nil}, {ProfileCustom, nil}, {ProfileCustom, []string{" \t"}}, {ProfileCodexGPT61SolHigh, []string{"extra"}}} {
		if _, err := ResolveProfile(tc.name, tc.argv); err == nil {
			t.Fatalf("accepted invalid profile %+v", tc)
		}
	}
}

func TestExecRunnerIdentity(t *testing.T) {
	s := ExecSpec{Executable: "test", Args: []string{"one two", "{role}"}}
	if got := s.Identity(); got != `{"executable":"test","args":["one two","{role}"]}` {
		t.Fatalf("Identity = %s", got)
	}
	if (ExecSpec{Executable: "test"}).Identity() != (ExecSpec{Executable: "test", Args: []string{}}).Identity() {
		t.Fatal("nil and empty argv have different identities")
	}
	runner := NewExecRunner(s)
	s.Args[0] = "changed"
	if runner.Spec.Args[0] != "one two" {
		t.Fatal("constructor aliases arguments")
	}
	if runner.Spec.Identity() == s.Identity() || s.Identity() == (ExecSpec{Executable: "other", Args: s.Args}).Identity() {
		t.Fatal("different commands have equal identities")
	}
}

func TestExecRunnerStdinTokensAndEnvironment(t *testing.T) {
	t.Setenv("RUNNER_TEST_VALUE", "inherited")
	args := []string{"{workdir}", "{output_file}", "{task_id}", "{role}", "{sandbox}", "prefix-{role}", "$(not-a-shell); & literal"}
	runner, req := runnerTestCommand(t, "echo", args...)
	req.Prompt = "prompt\nwith UTF-8 中文 and $(literal)\n"
	req.Env = append(req.Env, "RUNNER_TEST_VALUE=override")
	req.OutputFile = filepath.Join(req.Workdir, "missing")
	result, err := runner.Run(context.Background(), req)
	if err != nil || result.ExitCode != 0 || result.TimedOut || result.Duration <= 0 || string(result.Stderr) != "helper stderr" {
		t.Fatalf("Run = %+v, %v", result, err)
	}
	var observed runnerTestObservation
	if err := json.Unmarshal(result.Stdout, &observed); err != nil {
		t.Fatal(err)
	}
	want := []string{req.Workdir, req.OutputFile, req.TaskID, req.Role, "workspace-write", "prefix-{role}", args[6]}
	if !reflect.DeepEqual(observed.Args, want) || observed.Prompt != req.Prompt || observed.Env != "override" {
		t.Fatalf("observation = %+v", observed)
	}
	resolved, err := filepath.EvalSymlinks(req.Workdir)
	if err != nil || observed.Dir != resolved {
		t.Fatalf("child dir = %q, want %q: %v", observed.Dir, resolved, err)
	}
}

func TestExecRunnerTimeoutAndExit(t *testing.T) {
	for _, mode := range []string{"exit", "wait"} {
		t.Run(mode, func(t *testing.T) {
			runner, req := runnerTestCommand(t, mode)
			req.OutputFile = filepath.Join(req.Workdir, "never-created")
			if mode == "wait" {
				req.Timeout = 200 * time.Millisecond
			}
			result, err := runner.Run(context.Background(), req)
			if err == nil || result.ExitCode == 0 || result.OutputMessage != "" {
				t.Fatalf("Run = %+v, %v", result, err)
			}
			if mode == "wait" {
				if !result.TimedOut || !errors.Is(err, context.DeadlineExceeded) || result.Duration > 10*time.Second {
					t.Fatalf("timeout = %+v, %v", result, err)
				}
			} else {
				var exit *exec.ExitError
				if result.ExitCode != 7 || result.TimedOut || string(result.Stdout) != "before exit" || !errors.As(err, &exit) {
					t.Fatalf("exit = %+v, %v", result, err)
				}
			}
		})
	}
	runner, req := runnerTestCommand(t, "wait")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := runner.Run(ctx, req)
	if !errors.Is(err, context.Canceled) || result.TimedOut {
		t.Fatalf("cancellation = %+v, %v", result, err)
	}
}

func TestExecRunnerCaptureLimit(t *testing.T) {
	runner, req := runnerTestCommand(t, "large")
	result, err := runner.Run(context.Background(), req)
	if err != nil || result.ExitCode != 0 || len(result.Stdout) != MaxCapturedBytes || len(result.Stderr) != MaxCapturedBytes {
		t.Fatalf("Run: stdout=%d stderr=%d exit=%d err=%v", len(result.Stdout), len(result.Stderr), result.ExitCode, err)
	}
	var capture runnerCapture
	for _, p := range [][]byte{bytes.Repeat([]byte("a"), MaxCapturedBytes-2), []byte("bcdef"), []byte("ignored")} {
		if n, err := capture.Write(p); n != len(p) || err != nil {
			t.Fatalf("bounded Write = %d, %v", n, err)
		}
	}
	if len(capture.data) != MaxCapturedBytes || string(capture.data[MaxCapturedBytes-2:]) != "bc" {
		t.Fatal("capture failed to preserve bounded prefix")
	}
}

func TestExecRunnerOutputFile(t *testing.T) {
	t.Run("worker writes", func(t *testing.T) {
		runner, req := runnerTestCommand(t, "write", "{output_file}")
		req.OutputFile = filepath.Join(req.Workdir, "answer.txt")
		result, err := runner.Run(context.Background(), req)
		if err != nil || result.OutputMessage != "final answer" {
			t.Fatalf("Run = %+v, %v", result, err)
		}
	})
	for _, kind := range []string{"missing", "oversized", "symlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			runner, req := runnerTestCommand(t, "noop")
			req.OutputFile = filepath.Join(req.Workdir, "output")
			switch kind {
			case "oversized":
				if err := os.WriteFile(req.OutputFile, bytes.Repeat([]byte("z"), MaxCapturedBytes+100), 0o600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(filepath.Join(req.Workdir, "nonexistent"), req.OutputFile); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}
			case "directory":
				if err := os.Mkdir(req.OutputFile, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			result, err := runner.Run(context.Background(), req)
			if kind == "symlink" || kind == "directory" {
				if err == nil {
					t.Fatal("accepted unsafe output file")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if kind == "oversized" && (len(result.OutputMessage) != MaxCapturedBytes || !strings.HasPrefix(result.OutputMessage, "zz")) {
				t.Fatalf("output length = %d", len(result.OutputMessage))
			}
		})
	}
}

func TestExecRunnerValidation(t *testing.T) {
	runner, req := runnerTestCommand(t, "noop")
	req.Role = "other"
	if _, err := runner.Run(context.Background(), req); err == nil {
		t.Fatal("accepted invalid role")
	}
	req.Role, req.Workdir = "implementation", ""
	if _, err := runner.Run(context.Background(), req); err == nil {
		t.Fatal("accepted empty workdir")
	}
	req.Workdir = t.TempDir()
	if _, err := NewExecRunner(ExecSpec{}).Run(context.Background(), req); err == nil {
		t.Fatal("accepted empty executable")
	}
}
