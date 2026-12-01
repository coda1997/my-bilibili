package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	ProfileCodexGPT61SolHigh = "codex-gpt-6.1-sol-high"
	ProfileCustom            = "custom"
	MaxCapturedBytes         = 4 << 20
)

type AgentRequest struct {
	Role       string
	TaskID     string
	Workdir    string
	Prompt     string
	OutputFile string
	Timeout    time.Duration
	Env        []string
}

type AgentResult struct {
	ExitCode      int
	Stdout        []byte
	Stderr        []byte
	OutputMessage string
	Duration      time.Duration
	TimedOut      bool
}

type Runner interface {
	Run(ctx context.Context, req AgentRequest) (AgentResult, error)
}

type ExecSpec struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

// Identity normalizes nil and empty argument lists to the same command identity.
func (s ExecSpec) Identity() string {
	if s.Args == nil {
		s.Args = []string{}
	}
	data, _ := json.Marshal(s) // Strings and string slices always marshal.
	return string(data)
}

func ResolveProfile(name string, customArgv []string) (ExecSpec, error) {
	switch name {
	case ProfileCodexGPT61SolHigh:
		if len(customArgv) != 0 {
			return ExecSpec{}, errors.New("codex profile does not accept custom argv")
		}
		return ExecSpec{Executable: "codex", Args: []string{
			"exec", "-m", "copilot/gpt-6.1-sol", "-c", "model_reasoning_effort=\"high\"",
			"-s", "{sandbox}", "--ephemeral", "-C", "{workdir}", "-o", "{output_file}", "-",
		}}, nil
	case ProfileCustom:
		if len(customArgv) == 0 || strings.TrimSpace(customArgv[0]) == "" {
			return ExecSpec{}, errors.New("custom profile requires an executable")
		}
		return ExecSpec{Executable: customArgv[0], Args: append([]string{}, customArgv[1:]...)}, nil
	default:
		return ExecSpec{}, fmt.Errorf("unknown runner profile %q", name)
	}
}

type ExecRunner struct {
	Spec ExecSpec
}

func NewExecRunner(spec ExecSpec) *ExecRunner {
	spec.Args = append([]string(nil), spec.Args...)
	return &ExecRunner{Spec: spec}
}

func (r *ExecRunner) Run(ctx context.Context, req AgentRequest) (result AgentResult, err error) {
	started := time.Now()
	defer func() { result.Duration = time.Since(started) }()
	result.ExitCode = -1
	sandbox := ""
	switch req.Role {
	case "implementation":
		sandbox = "workspace-write"
	case "code-review":
		sandbox = "read-only"
	default:
		return result, fmt.Errorf("invalid agent role %q", req.Role)
	}
	if strings.TrimSpace(req.Workdir) == "" {
		return result, errors.New("agent workdir is required")
	}
	if strings.TrimSpace(r.Spec.Executable) == "" {
		return result, errors.New("runner executable is required")
	}
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	tokens := map[string]string{
		"{workdir}": req.Workdir, "{output_file}": req.OutputFile,
		"{task_id}": req.TaskID, "{role}": req.Role, "{sandbox}": sandbox,
	}
	args := append([]string(nil), r.Spec.Args...)
	for i, arg := range args {
		if value, ok := tokens[arg]; ok {
			args[i] = value
		}
	}
	cmd := exec.CommandContext(ctx, r.Spec.Executable, args...)
	cmd.Dir = req.Workdir
	cmd.Env = append(os.Environ(), req.Env...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	var stdout, stderr runnerCapture
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	result.Stdout, result.Stderr = stdout.data, stderr.data
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	result.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	if err != nil && ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
	}
	if req.OutputFile != "" {
		result.OutputMessage, err = runnerReadOutput(req.OutputFile, err)
	}
	return result, err
}

type runnerCapture struct {
	data []byte
}

func (w *runnerCapture) Write(p []byte) (int, error) {
	n := len(p)
	remaining := MaxCapturedBytes - len(w.data)
	if len(p) > remaining {
		p = p[:remaining]
	}
	w.data = append(w.data, p...)
	return n, nil
}

func runnerReadOutput(path string, runErr error) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", runErr
	}
	if err != nil {
		return "", errors.Join(runErr, fmt.Errorf("inspect agent output: %w", err))
	}
	if !info.Mode().IsRegular() {
		return "", errors.Join(runErr, errors.New("agent output must be a regular file, without symlinks"))
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.Join(runErr, fmt.Errorf("open agent output: %w", err))
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return "", errors.Join(runErr, err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return "", errors.Join(runErr, errors.New("agent output changed or is not a regular file"))
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxCapturedBytes))
	return string(data), errors.Join(runErr, err)
}
