package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"my-bilibili/internal/check"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

const usage = `Usage:
  dev check [--race] [--run <id>]
  dev verify --domain <ui|protocol|playback|cloud|all> [--race] [--json] [--snapshot-dir <abs-dir>]
  dev metrics [--spec <spec-id>]
  dev reflect [--spec <spec-id>] [--min-occurrences N] [--cross-run-only] [--out <file>]
  dev eval [--suite evals/suite.json] [--out <file>] [--compare <baseline-report.json>] [--base <rev>]
  dev verify-scope --spec specs/<id> --task <task-id> [--base <rev>] [--head <rev>]
  dev orchestrate plan --spec specs/<id>
  dev orchestrate packet --spec specs/<id> --role <implementation|code-review> --base <rev> [--task <task-id>] [--head <rev>] [--run <run-id>] [--worktree <path>] [--out <file>]
  dev orchestrate run --spec specs/<id> --run <run-id> [--worker-profile codex-gpt-6.1-sol-high|custom] [--worker-cmd <json-array>] [--reviewer-mode handoff|command] [--reviewer-cmd <json-array>] [--max-parallel N] [--worktree-root <rel-dir>] [--timeout <duration>] [--resume] [--keep-worktrees] [--race]
  dev run new --spec specs/<id> [--allow-dirty]
  dev run list
  dev run status --id <id> [--events]
  dev run note --id <id> --phase <phase> --message <text> [--evidence evidence/<file>] [--task <task-id>] [--role <role>] [--review-round N] [--fix-iteration N] [--failure-signature <sig>] [--duration-ms N] [--findings-file <path>]
  dev run override --id <id> [--task <task-id>] --message <human-direction> [--extra-review-rounds N] [--extra-fix-iterations N] [--reset-failure-signatures] --confirm-human-override [--evidence evidence/<file>]
  dev run finish --id <id> --outcome <outcome> --message <text> [--evidence evidence/<file>]

Phases: planning, implementation, validation, review, handoff.
Roles: lead, architecture-review, implementation, code-review, controller, handoff.
Outcomes: succeeded, failed, needs-human. Outcomes are not review approvals.
--confirm-human-override records explicit human direction to extend local R4 budgets;
it is not cryptographic authentication and never grants independent review, policy approval, or merge authority.
Evidence flags may be repeated. Files must already exist in the run directory.
`

func main() {
	// Let recorded checks preserve evidence when an output pipe closes.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(usage)
		return
	}
	root, err := repositoryRoot()
	if err == nil {
		err = execute(ctx, root, args, os.Stdout, os.Stderr)
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, root string, args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	store, err := runlog.New(root)
	if err != nil {
		return err
	}
	switch args[0] {
	case "check":
		flags := newFlags("check", errOut)
		race := flags.Bool("race", false, "enable the Go race detector")
		id := flags.String("run", "", "record the check log in this open run")
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return check.Run(ctx, root, out, *race)
		}
		return recordedCheck(ctx, root, store, *id, *race, out, check.Run)
	case "verify":
		return verifyCommand(ctx, root, args[1:], out, errOut, (*exec.Cmd).Run)
	case "verify-scope":
		return verifyScopeCommand(ctx, root, args[1:], out, errOut)
	case "orchestrate":
		return orchestrateCommand(ctx, root, store, args[1:], out, errOut)
	case "metrics":
		return metricsCommand(store, args[1:], out, errOut)
	case "reflect":
		return reflectCommand(store, args[1:], out, errOut)
	case "eval":
		return evalCommand(ctx, root, args[1:], out, errOut)
	case "run":
		return runCommand(root, store, args[1:], out, errOut)
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func runCommand(root string, store *runlog.Store, args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := newFlags("run "+args[0], errOut)
	switch args[0] {
	case "new":
		path := flags.String("spec", "", "repository-relative spec directory")
		allowDirty := flags.Bool("allow-dirty", false, "allow an unreproducible development baseline")
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		snapshot, err := spec.Load(root, *path)
		if err != nil {
			return err
		}
		source, err := sourceInfo(root)
		if err != nil {
			return err
		}
		if source.Dirty && !*allowDirty {
			return errors.New("source is dirty or unborn; commit a baseline or explicitly use --allow-dirty for development")
		}
		manifest, err := store.Start(snapshot, source)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, manifest.ID)
		return err
	case "list":
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		list, err := store.List()
		if err != nil {
			return err
		}
		return printJSON(out, list)
	case "status":
		id := flags.String("id", "", "run ID")
		events := flags.Bool("events", false, "include complete event history")
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		view, err := store.Read(*id)
		if err != nil {
			return err
		}
		if *events {
			return printJSON(out, view)
		}
		return printJSON(out, view.Summary())
	case "note":
		id := flags.String("id", "", "run ID")
		phase := flags.String("phase", "", "planning, implementation, validation, review, or handoff")
		message := flags.String("message", "", "checkpoint description")
		taskID := flags.String("task", "", "task ID from frozen tasks.json")
		role := flags.String("role", "", "lead, architecture-review, implementation, code-review, controller, or handoff")
		reviewRound := flags.Int("review-round", 0, "formal review round (>= 1 on review phase)")
		fixIteration := flags.Int("fix-iteration", 0, "fix iteration (>= 1 on implementation/validation phase)")
		failureSig := flags.String("failure-signature", "", "canonical failure signature for R4 circuit breaker")
		durationMS := flags.Int64("duration-ms", 0, "optional non-negative step duration in milliseconds")
		findingsFile := flags.String("findings-file", "", "path to JSON file containing []runlog.Finding")
		var paths []string
		flags.Func("evidence", "existing file relative to this run", func(path string) error {
			paths = append(paths, path)
			return nil
		})
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		var findings []runlog.Finding
		if *findingsFile != "" {
			var err error
			findings, err = loadFindingsFile(*findingsFile)
			if err != nil {
				return err
			}
		}
		source, err := sourceInfo(root)
		if err != nil {
			return err
		}
		opts := runlog.NoteOptions{
			Phase:            *phase,
			Message:          *message,
			Evidence:         paths,
			TaskID:           *taskID,
			Role:             *role,
			ReviewRound:      *reviewRound,
			FixIteration:     *fixIteration,
			FailureSignature: *failureSig,
			DurationMS:       *durationMS,
			Findings:         findings,
		}
		if err := store.NoteWithOptions(*id, opts, source); err != nil {
			return err
		}
		view, err := store.Read(*id)
		if err != nil {
			return err
		}
		return printJSON(out, view.Summary())
	case "override":
		id := flags.String("id", "", "run ID")
		taskID := flags.String("task", "", "task ID from frozen tasks.json (optional for run-level review override)")
		message := flags.String("message", "", "explicit human direction recorded in run history")
		extraReview := flags.Int("extra-review-rounds", 0, "additional review rounds granted by human direction")
		extraFix := flags.Int("extra-fix-iterations", 0, "additional fix iterations granted by human direction")
		resetFailures := flags.Bool("reset-failure-signatures", false, "clear active repeated-failure halt window while preserving history")
		confirmHuman := flags.Bool("confirm-human-override", false, "required explicit confirmation of human direction (local observability, not auth)")
		var paths []string
		flags.Func("evidence", "existing file relative to this run", func(path string) error {
			paths = append(paths, path)
			return nil
		})
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		if !*confirmHuman {
			return errors.New("dev run override requires --confirm-human-override (records explicit human direction to extend local R4 budgets; not cryptographic authentication or policy/merge approval)")
		}
		source, err := sourceInfo(root)
		if err != nil {
			return err
		}
		override := runlog.HumanOverride{
			ExtraReviewRounds:      *extraReview,
			ExtraFixIterations:     *extraFix,
			ResetFailureSignatures: *resetFailures,
		}
		if err := store.HumanOverride(*id, *taskID, *message, override, paths, source); err != nil {
			return err
		}
		view, err := store.Read(*id)
		if err != nil {
			return err
		}
		return printJSON(out, view.Summary())
	case "finish":
		id := flags.String("id", "", "run ID")
		outcome := flags.String("outcome", "", "succeeded, failed, or needs-human")
		message := flags.String("message", "", "outcome description")
		var paths []string
		flags.Func("evidence", "existing file relative to this run", func(path string) error {
			paths = append(paths, path)
			return nil
		})
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		source, err := sourceInfo(root)
		if err != nil {
			return err
		}
		if err := store.Finish(*id, *outcome, *message, paths, source); err != nil {
			return err
		}
		view, err := store.Read(*id)
		if err != nil {
			return err
		}
		return printJSON(out, view.Summary())
	default:
		return fmt.Errorf("unknown run command %q\n%s", args[0], usage)
	}
}

type checkRunner func(context.Context, string, io.Writer, bool) error

type checkOutput struct {
	log, display       io.Writer
	logErr, displayErr error
}

func (w *checkOutput) Write(p []byte) (int, error) {
	if w.logErr != nil {
		return 0, w.logErr
	}
	n, err := w.log.Write(p)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil {
		w.logErr = err
		return n, err
	}
	// The log is mandatory; display failures must not interrupt the check.
	if w.displayErr == nil {
		n, err := w.display.Write(p)
		if n != len(p) && err == nil {
			err = io.ErrShortWrite
		}
		if err != nil {
			w.displayErr = fmt.Errorf("display check output: %w", err)
		}
	}
	return len(p), nil
}

func recordedCheck(ctx context.Context, root string, store *runlog.Store, id string, race bool, out io.Writer, run checkRunner) error {
	source, err := sourceInfo(root)
	if err != nil {
		return err
	}
	file, relative, err := store.CreateEvidence(id, "check-*.log")
	if err != nil {
		return err
	}
	w := &checkOutput{log: file, display: out}
	_, headerErr := fmt.Fprintf(w, "Go: %s; platform: %s/%s; race: %t\nSource: %s; dirty: %t\n", runtime.Version(), runtime.GOOS, runtime.GOARCH, race, source.Commit, source.Dirty)
	checkErr := headerErr
	if checkErr == nil {
		checkErr = run(ctx, root, w, race)
	}
	after, sourceErr := sourceInfo(root)
	if sourceErr != nil {
		checkErr = errors.Join(checkErr, sourceErr)
	} else if after != source {
		checkErr = errors.Join(checkErr, errors.New("source provenance changed during checks; rerun on a stable baseline"))
	}
	message := "Checks passed; independent review and acceptance are still required"
	if checkErr != nil {
		message = "Checks failed: " + checkErr.Error()
	}
	_, _ = fmt.Fprintln(w, message)
	// Sticky write errors also catch failures ignored by a runner.
	fileErr := errors.Join(w.logErr, file.Sync(), file.Close())
	if fileErr != nil {
		return errors.Join(checkErr, w.displayErr, fmt.Errorf("persist check evidence: %w", fileErr))
	}
	if sourceErr == nil {
		source = after
	}
	recordErr := store.Note(id, "validation", message, []string{relative}, source)
	return errors.Join(checkErr, w.displayErr, recordErr)
}

func newFlags(name string, out io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(out)
	return flags
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	return nil
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func repositoryRoot() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("run this command inside the Git checkout: %w", err)
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(string(data)))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return "", errors.New("repository root has no go.mod")
	}
	return root, nil
}

func sourceInfo(root string) (runlog.Source, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		return cmd.Output()
	}
	data, err := command("rev-parse", "--verify", "--quiet", "HEAD")
	source := runlog.Source{Commit: strings.TrimSpace(string(data))}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return runlog.Source{}, fmt.Errorf("read source revision: %w", err)
		}
		source.Commit = "unborn"
	}
	status, err := command("status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return runlog.Source{}, fmt.Errorf("read source status: %w", err)
	}
	source.Dirty = len(status) != 0 || source.Commit == "unborn"
	return source, nil
}
