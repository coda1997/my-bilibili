package main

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

	"my-bilibili/internal/check"
	"my-bilibili/internal/orchestrator"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

func orchestrateCommand(ctx context.Context, root string, store *runlog.Store, args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "plan":
		flags := newFlags("orchestrate plan", errOut)
		path := flags.String("spec", "", "repository-relative spec directory")
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		snapshot, err := spec.Load(root, *path)
		if err != nil {
			return err
		}
		plan, err := orchestrator.BuildPlan(snapshot)
		if err != nil {
			return err
		}
		return printJSON(out, plan)
	case "packet":
		return orchestratePacket(ctx, root, args[1:], out, errOut)
	case "run":
		return orchestrateRunWithCheck(ctx, root, store, args[1:], out, errOut, check.Run)
	default:
		return fmt.Errorf("unknown orchestrate command %q\n%s", args[0], usage)
	}
}

func orchestratePacket(ctx context.Context, root string, args []string, out, errOut io.Writer) error {
	flags := newFlags("orchestrate packet", errOut)
	path := flags.String("spec", "", "repository-relative spec directory")
	role := flags.String("role", "", "implementation or code-review")
	base := flags.String("base", "", "base Git revision")
	head := flags.String("head", "", "head Git revision for code-review")
	task := flags.String("task", "", "task ID (optional for run-wide code-review)")
	run := flags.String("run", "", "optional frozen run ID")
	worktree := flags.String("worktree", "", "optional displayed worktree path")
	output := flags.String("out", "", "write packet to this regular file instead of stdout")
	if err := parse(flags, args); err != nil {
		return err
	}
	if strings.TrimSpace(*path) == "" || strings.TrimSpace(*role) == "" || strings.TrimSpace(*base) == "" {
		return errors.New("orchestrate packet requires --spec, --role, and --base")
	}
	if err := validateGitRevisionArg("base", *base); err != nil {
		return err
	}
	if *head != "" {
		if err := validateGitRevisionArg("head", *head); err != nil {
			return err
		}
	}
	snapshot, err := spec.Load(root, *path)
	if err != nil {
		return err
	}
	baseSHA, err := orchestrateResolveCommit(ctx, root, *base)
	if err != nil {
		return err
	}
	var headSHA string
	if *head != "" {
		headSHA, err = orchestrateResolveCommit(ctx, root, *head)
		if err != nil {
			return err
		}
	}
	packet, err := orchestrator.BuildPacket(orchestrator.PacketRequest{
		Snapshot: snapshot, TaskID: *task, Role: *role, RunID: *run,
		BaseCommit: baseSHA, HeadCommit: headSHA, WorktreePath: *worktree,
	})
	if err != nil {
		return err
	}
	if *output != "" {
		return orchestrateWritePacket(*output, packet)
	}
	_, err = io.WriteString(out, packet)
	return err
}

func orchestrateResolveCommit(ctx context.Context, root, rev string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("resolve commit %q: %w", rev, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func orchestrateWritePacket(path, packet string) error {
	info, err := os.Lstat(path)
	mode := os.O_WRONLY
	if errors.Is(err, os.ErrNotExist) {
		// Exclusive creation prevents following a newly introduced symlink.
		mode |= os.O_CREATE | os.O_EXCL
	} else if err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return errors.New("packet output must be a regular file, without symlinks")
	}
	file, err := os.OpenFile(path, mode, 0o600)
	if err != nil {
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}
	if !opened.Mode().IsRegular() || (info != nil && !os.SameFile(info, opened)) {
		return errors.Join(errors.New("packet output changed or is not a regular file"), file.Close())
	}
	// Do not truncate an existing target until its identity has been checked.
	if err := file.Truncate(0); err != nil {
		return errors.Join(err, file.Close())
	}
	_, writeErr := io.WriteString(file, packet)
	return errors.Join(writeErr, file.Sync(), file.Close())
}

func orchestrateArgv(raw, name string) ([]string, error) {
	var values []any
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&values); err != nil {
		return nil, fmt.Errorf("--%s must be a JSON string array: %w", name, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("--%s must contain exactly one JSON array", name)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("--%s requires a non-empty argv", name)
	}
	argv := make([]string, len(values))
	for i, value := range values {
		arg, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("--%s argv[%d] must be a string", name, i)
		}
		argv[i] = arg
	}
	if strings.TrimSpace(argv[0]) == "" {
		return nil, fmt.Errorf("--%s requires a non-empty executable", name)
	}
	return argv, nil
}

func orchestrateRunWithCheck(ctx context.Context, root string, store *runlog.Store, args []string, out, errOut io.Writer, checkFn orchestrator.CheckFunc) error {
	flags := newFlags("orchestrate run", errOut)
	path := flags.String("spec", "", "repository-relative spec directory")
	run := flags.String("run", "", "open schema v2 run ID")
	workerProfile := flags.String("worker-profile", orchestrator.ProfileCodexGPT61SolHigh, "worker profile")
	workerCmd := flags.String("worker-cmd", "", "custom worker JSON argv (no shell)")
	reviewerMode := flags.String("reviewer-mode", orchestrator.ReviewerModeHandoff, "handoff or command")
	reviewerCmd := flags.String("reviewer-cmd", "", "independent reviewer JSON argv (no shell)")
	parallel := flags.Int("max-parallel", 1, "maximum concurrent tasks per wave")
	worktreeRoot := flags.String("worktree-root", orchestrator.DefaultWorktreeRoot, "repository-relative worktree directory under .agent")
	timeout := flags.Duration("timeout", 0, "per-agent timeout (0 disables)")
	resume := flags.Bool("resume", false, "resume persisted controller state")
	keep := flags.Bool("keep-worktrees", false, "retain final task and reviewer worktrees")
	race := flags.Bool("race", false, "enable race detector in canonical checks")
	if err := parse(flags, args); err != nil {
		return err
	}
	if strings.TrimSpace(*path) == "" || strings.TrimSpace(*run) == "" {
		return errors.New("orchestrate run requires --spec and --run")
	}
	if *parallel < 1 || *timeout < 0 {
		return errors.New("--max-parallel must be >= 1 and --timeout must be >= 0")
	}
	if *workerCmd != "" && *workerProfile != orchestrator.ProfileCustom {
		return errors.New("--worker-cmd requires --worker-profile custom")
	}
	if *workerProfile == orchestrator.ProfileCustom && *workerCmd == "" {
		return errors.New("--worker-profile custom requires --worker-cmd")
	}
	switch *reviewerMode {
	case orchestrator.ReviewerModeHandoff:
		if *reviewerCmd != "" {
			return errors.New("--reviewer-cmd requires --reviewer-mode command")
		}
	case orchestrator.ReviewerModeCommand:
		if *reviewerCmd == "" {
			return errors.New("--reviewer-mode command requires --reviewer-cmd")
		}
	default:
		return fmt.Errorf("unknown reviewer mode %q", *reviewerMode)
	}
	var workerArgv, reviewerArgv []string
	var err error
	if *workerCmd != "" {
		workerArgv, err = orchestrateArgv(*workerCmd, "worker-cmd")
		if err != nil {
			return err
		}
	}
	workerSpec, err := orchestrator.ResolveProfile(*workerProfile, workerArgv)
	if err != nil {
		return err
	}
	var reviewer orchestrator.Runner
	if *reviewerMode == orchestrator.ReviewerModeCommand {
		reviewerArgv, err = orchestrateArgv(*reviewerCmd, "reviewer-cmd")
		if err != nil {
			return err
		}
		reviewerSpec, err := orchestrator.ResolveProfile(orchestrator.ProfileCustom, reviewerArgv)
		if err != nil {
			return err
		}
		if workerSpec.Identity() == reviewerSpec.Identity() {
			return errors.New("worker and reviewer command identities must differ")
		}
		reviewer = orchestrator.NewExecRunner(reviewerSpec)
	}
	ctrl := orchestrator.NewController(root, store, orchestrator.NewExecRunner(workerSpec), reviewer, checkFn)
	summary, execErr := ctrl.Execute(ctx, orchestrator.RunOptions{
		SpecPath: *path, RunID: *run, MaxParallel: *parallel, WorktreeRoot: *worktreeRoot,
		ReviewerMode: *reviewerMode, Timeout: *timeout, Resume: *resume, KeepWorktrees: *keep, Race: *race,
	})
	var outputErr, statusErr error
	if summary.RunID != "" {
		outputErr = printJSON(out, summary)
	}
	if summary.Status == orchestrator.StateStatusNeedsHuman || summary.Status == orchestrator.StateStatusFailed {
		statusErr = fmt.Errorf("orchestration stopped with status %s", summary.Status)
	}
	return errors.Join(execErr, statusErr, outputErr)
}
