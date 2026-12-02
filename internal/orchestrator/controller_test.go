package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

type controllerTestRunner func(context.Context, AgentRequest) (AgentResult, error)

func (fn controllerTestRunner) Run(ctx context.Context, req AgentRequest) (AgentResult, error) {
	return fn(ctx, req)
}

type controllerTestFixture struct {
	root       string
	base       string
	store      *runlog.Store
	snapshot   spec.Snapshot
	opts       RunOptions
	controller *Controller
}

func controllerTestNew(t *testing.T, deps map[string][]string) *controllerTestFixture {
	t.Helper()
	root, _ := gitTestRepo(t)
	// EvalSymlinks matches runlog's and Git helpers' canonical paths on macOS.
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := spec.Snapshot{Path: "specs/controller-test", Markdown: []byte("# Controller\n\n### CT-AC-01\nControlled offline execution.\n"), Definition: spec.Definition{SchemaVersion: 1, SpecID: "controller-test"}}
	ids := make([]string, 0, len(deps))
	for id := range deps {
		ids = append(ids, id)
	}
	// Deliberately unsorted declarations exercise canonical planner dispatch.
	for _, id := range ids {
		snapshot.Definition.Tasks = append(snapshot.Definition.Tasks, spec.Task{ID: id, Title: "Implement " + id, DependsOn: deps[id], WritePaths: []string{"work/" + id}, Acceptance: []string{"CT-AC-01"}, Checks: []string{"offline injected check"}})
		gitTestWrite(t, root, "work/"+id+"/file.txt", "base\n")
	}
	dagTestEncode(t, &snapshot)
	gitTestWrite(t, root, snapshot.Path+"/spec.md", string(snapshot.Markdown))
	gitTestWrite(t, root, snapshot.Path+"/tasks.json", string(snapshot.TaskJSON))
	base := gitTestCommit(t, root, "controller fixture")
	store, err := runlog.New(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := store.Start(snapshot, runlog.Source{Commit: base})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &controllerTestFixture{root: root, base: base, store: store, snapshot: snapshot, opts: RunOptions{SpecPath: snapshot.Path, RunID: manifest.ID}}
	fixture.controller = NewController(root, store, controllerTestRunner(controllerTestWorker), nil, func(_ context.Context, _ string, out io.Writer, _ bool) error {
		_, err := fmt.Fprintln(out, "offline checks passed")
		return err
	})
	return fixture
}

func controllerTestWrite(root, path, text string) error {
	path = filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

func controllerTestWorker(_ context.Context, req AgentRequest) (AgentResult, error) {
	if req.Role != "implementation" {
		return AgentResult{}, errors.New("unexpected worker role")
	}
	if req.OutputFile == "" || strings.HasPrefix(req.OutputFile, req.Workdir+string(filepath.Separator)) {
		return AgentResult{}, errors.New("output file is not controller-owned")
	}
	return AgentResult{OutputMessage: "observed in-scope change\x00\x1b"}, controllerTestWrite(req.Workdir, "work/"+req.TaskID+"/file.txt", "implemented "+req.TaskID+"\n")
}

func (f *controllerTestFixture) execute(t *testing.T) (RunSummary, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return f.controller.Execute(ctx, f.opts)
}

func (f *controllerTestFixture) view(t *testing.T) runlog.View {
	t.Helper()
	view, err := f.store.Read(f.opts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "running" {
		t.Fatalf("controller closed run: %s", view.Status)
	}
	return view
}

func (f *controllerTestFixture) evidence(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.root, ".agent", "runs", f.opts.RunID, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *controllerTestFixture) override(t *testing.T, taskID string, override runlog.HumanOverride) {
	t.Helper()
	head := gitTestRun(t, f.root, "rev-parse", "HEAD")
	if err := f.store.HumanOverride(f.opts.RunID, taskID, "Explicit test human allowance", override, nil, runlog.Source{Commit: head}); err != nil {
		t.Fatal(err)
	}
}

func controllerTestAssertStatus(t *testing.T, summary RunSummary, err error, status string) {
	t.Helper()
	if summary.Status != status || (err == nil) != (status == StateStatusAwaitingReview || status == StateStatusReviewed) {
		t.Fatalf("status=%s err=%v; want %s", summary.Status, err, status)
	}
}

func TestNormalizeFailureSignature(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T1": nil})
	rawLong := strings.Repeat("界", 100) + "\n"
	normalizedLong := strings.Repeat("界", 100) + "_"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(normalizedLong)))
	for _, tt := range []struct{ raw, want string }{
		{" \n\tbroken\r\x00\u0085 ", "__broken___"},
		{"   failure   ", "failure"}, {"", "unknown-failure"}, {" \u2003 ", "unknown-failure"},
		{rawLong, strings.Repeat("界", 61) + "-" + digest[:16]},
		{strings.Repeat("a", 182) + " " + strings.Repeat("z", 50), ""},
		{strings.Repeat("x", 200), strings.Repeat("x", 200)},
		{"invalid\xffutf8", "invalid\ufffdutf8"},
	} {
		got := NormalizeFailureSignature(tt.raw)
		if tt.want != "" && got != tt.want {
			t.Fatalf("Normalize(%q)=%q want %q", tt.raw, got, tt.want)
		}
		if !utf8.ValidString(got) || len(got) == 0 || len(got) > 200 || strings.TrimSpace(got) != got || got != NormalizeFailureSignature(tt.raw) {
			t.Fatalf("invalid or unstable signature %q", got)
		}
		for _, r := range got {
			if unicode.IsControl(r) {
				t.Fatalf("control in %q", got)
			}
		}
		if err := f.store.NoteWithOptions(f.opts.RunID, runlog.NoteOptions{Phase: "validation", TaskID: "T1", Role: "controller", Message: "signature accepted", FailureSignature: got}, runlog.Source{Commit: f.base}); err != nil {
			t.Fatal(err)
		}
	}
	f.view(t)
}

func TestControllerParallelWavesAndHandoff(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T0": nil, "T1": {"T0"}, "T2": {"T0"}, "T3": {"T1", "T2"}})
	f.opts.MaxParallel, f.opts.Race = 2, true
	arrived := make(chan string, 2)
	release := make(chan struct{})
	var mu sync.Mutex
	requests := map[string]AgentRequest{}
	f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
		mu.Lock()
		requests[req.TaskID] = req
		mu.Unlock()
		if req.TaskID == "T1" || req.TaskID == "T2" {
			arrived <- req.TaskID
			select {
			case <-release:
			case <-ctx.Done():
				return AgentResult{}, ctx.Err()
			}
		}
		if req.TaskID == "T3" {
			for _, dep := range []string{"T1", "T2"} {
				data, err := os.ReadFile(filepath.Join(req.Workdir, "work", dep, "file.txt"))
				if err != nil || string(data) != "implemented "+dep+"\n" {
					return AgentResult{}, errors.New("dependency not integrated")
				}
			}
		}
		return controllerTestWorker(ctx, req)
	})
	var checkCount atomic.Int32
	f.controller.Check = func(_ context.Context, _ string, out io.Writer, race bool) error {
		if !race {
			return errors.New("race flag not propagated")
		}
		checkCount.Add(1)
		_, err := io.WriteString(out, "check passed\n")
		return err
	}
	type completed struct {
		summary RunSummary
		err     error
	}
	done := make(chan completed, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() { summary, err := f.controller.Execute(ctx, f.opts); done <- completed{summary, err} }()
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-arrived:
			seen[id] = true
		case <-ctx.Done():
			t.Fatal("parallel workers did not overlap")
		}
	}
	close(release)
	result := <-done
	controllerTestAssertStatus(t, result.summary, result.err, StateStatusAwaitingReview)
	if len(seen) != 2 || checkCount.Load() != 5 || result.summary.WavesCompleted != 3 {
		t.Fatalf("parallel/check/wave result: %v %d %+v", seen, checkCount.Load(), result.summary)
	}
	for id, task := range result.summary.Tasks {
		if task.Status != TaskStatusCompleted || task.Attempts != 1 || task.TaskCommit == "" || task.IntegratedCommit == "" {
			t.Fatalf("task %s: %+v", id, task)
		}
		if _, err := os.Stat(filepath.Join(f.root, filepath.FromSlash(task.WorktreeRel))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("completed worktree retained: %v", err)
		}
		mu.Lock()
		prompt := requests[id].Prompt
		mu.Unlock()
		for _, dep := range f.snapshot.Definition.Tasks {
			if dep.ID == id {
				for _, depID := range dep.DependsOn {
					if !strings.Contains(prompt, depID+": "+result.summary.Tasks[depID].IntegratedCommit) {
						t.Fatalf("dependency SHA missing from %s packet", id)
					}
				}
			}
		}
	}
	packet := f.evidence(t, result.summary.ReviewPacketEvidence)
	for _, want := range []string{"Role: code-review", f.base, result.summary.CurrentHead, "strictly read-only", "CT-AC-01"} {
		if !strings.Contains(packet, want) {
			t.Fatalf("review packet missing %q", want)
		}
	}
	view := f.view(t)
	for _, event := range view.Events {
		for _, ev := range event.Evidence {
			text := f.evidence(t, ev.Path)
			if strings.ContainsAny(text, "\x00\x1b") || len(text) > MaxCapturedBytes {
				t.Fatal("unsanitized/unbounded evidence")
			}
		}
	}
	// The persisted summary is idempotent and consumes no extra events.
	f.opts.Resume = true
	summary, err := f.execute(t)
	if err != nil || !reflect.DeepEqual(summary, result.summary) || len(f.view(t).Events) != len(view.Events) {
		t.Fatalf("idempotent handoff: %+v %v", summary, err)
	}
}

func TestControllerRepairFreshWorktreeAndScopeViolations(t *testing.T) {
	for _, kind := range []string{"scope", "long-path", "unsafe-path", "zero-change", "check", "check-fallback", "worker-error", "timeout", "moved-head", "index-lock"} {
		t.Run(kind, func(t *testing.T) {
			f := controllerTestNew(t, map[string][]string{"T1": nil})
			calls := 0
			violation := "outside.txt"
			if kind == "long-path" {
				violation = "outside/" + strings.Repeat("a", 110) + "/" + strings.Repeat("b", 110) + ".txt"
			}
			if kind == "unsafe-path" {
				violation = "unsafe\nname.txt"
			}
			f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
				calls++
				if calls == 1 {
					switch kind {
					case "scope", "long-path", "unsafe-path":
						if err := controllerTestWrite(req.Workdir, violation, "out of scope"); err != nil {
							return AgentResult{}, err
						}
						if err := controllerTestWrite(req.Workdir, "stray.txt", "untracked"); err != nil {
							return AgentResult{}, err
						}
					case "zero-change":
						return AgentResult{}, nil
					case "worker-error":
						return AgentResult{ExitCode: 9}, errors.New("offline worker failure")
					case "timeout":
						return AgentResult{TimedOut: true}, context.DeadlineExceeded
					case "moved-head":
						if _, err := gitOutput(ctx, req.Workdir, "reset", "--hard", f.base+"^"); err != nil {
							return AgentResult{}, err
						}
						return AgentResult{ExitCode: 8}, errors.New("worker moved HEAD")
					case "index-lock":
						raw, err := gitOutput(ctx, req.Workdir, "rev-parse", "--git-path", "index.lock")
						if err != nil {
							return AgentResult{}, err
						}
						if err := os.WriteFile(strings.TrimSpace(string(raw)), []byte("stale worker lock"), 0o600); err != nil {
							return AgentResult{}, err
						}
						return AgentResult{ExitCode: 8}, errors.New("worker left index lock")
					}
				} else {
					if err := VerifyWorktreeUnchanged(ctx, req.Workdir, f.base); err != nil {
						return AgentResult{}, fmt.Errorf("repair not clean: %w", err)
					}
					if _, err := os.Stat(filepath.Join(req.Workdir, "stray.txt")); !errors.Is(err, os.ErrNotExist) {
						return AgentResult{}, errors.New("stale untracked file")
					}
					if !strings.Contains(req.Prompt, "Fix iteration: 1") || !strings.Contains(req.Prompt, "Prior failure context") {
						return AgentResult{}, errors.New("missing bounded repair context")
					}
				}
				return controllerTestWorker(ctx, req)
			})
			checks := 0
			f.controller.Check = func(_ context.Context, _ string, _ io.Writer, _ bool) error {
				checks++
				if kind == "check" && checks == 1 {
					return errors.New("go vet ./...: assertion")
				}
				if kind == "check-fallback" && checks == 1 {
					return errors.New("assertion without step prefix")
				}
				return nil
			}
			summary, err := f.execute(t)
			controllerTestAssertStatus(t, summary, err, StateStatusAwaitingReview)
			if calls != 2 || summary.Tasks["T1"].Attempts != 2 {
				t.Fatalf("attempts %d %+v", calls, summary.Tasks)
			}
			wantChecks := 1
			if kind == "check" || kind == "check-fallback" {
				wantChecks = 2
			}
			if checks != wantChecks {
				t.Fatalf("check ran before worker/scope verification: calls=%d want %d", checks, wantChecks)
			}
			expected := "scope-violation:T1:" + violation
			switch kind {
			case "unsafe-path":
				expected = "scope-violation:T1:unsafe-path"
			case "zero-change":
				expected = "worker-no-changes:T1"
			case "check":
				expected = "check-failed:T1:go vet ./..."
			case "check-fallback":
				expected = "check-failed:T1:check"
			case "worker-error":
				expected = "worker-error:T1:9"
			case "timeout":
				expected = "worker-timeout:T1"
			case "moved-head", "index-lock":
				expected = "worker-error:T1:8"
			}
			failures := 0
			for _, event := range f.view(t).Events {
				if event.FailureSignature != "" {
					failures++
					if event.FailureSignature != NormalizeFailureSignature(expected) {
						t.Fatalf("signature %q want %q", event.FailureSignature, NormalizeFailureSignature(expected))
					}
				}
			}
			if failures != 1 {
				t.Fatalf("failures=%d", failures)
			}
		})
	}
}

func TestControllerR4CircuitBreakerRepeatedFailures(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": {"T1"}})
	calls := 0
	f.controller.Worker = controllerTestRunner(func(_ context.Context, req AgentRequest) (AgentResult, error) {
		if req.TaskID != "T1" {
			return AgentResult{}, errors.New("later wave dispatched")
		}
		calls++
		return AgentResult{ExitCode: 7}, errors.New("same underlying failure")
	})
	summary, err := f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
	if calls != 3 || summary.Tasks["T1"].Status != TaskStatusHalted || summary.Tasks["T2"].Attempts != 0 {
		t.Fatalf("circuit breaker: calls=%d %+v", calls, summary)
	}
	budget := f.view(t).Budgets["T1"]
	if !budget.FailureHalted || budget.FixIterations != 2 || budget.FailureCounts["worker-error:T1:7"] != 3 {
		t.Fatalf("budget=%+v", budget)
	}
	f.opts.Resume = true
	summary, err = f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
	if calls != 3 {
		t.Fatal("worker launched despite active failure halt")
	}
	f.override(t, "T1", runlog.HumanOverride{ResetFailureSignatures: true})
	f.controller.Worker = controllerTestRunner(controllerTestWorker)
	summary, err = f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusAwaitingReview)
}

func TestControllerR4MaxFixIterationsAndOverrideResume(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": {"T1"}})
	calls := 0
	f.controller.Worker = controllerTestRunner(func(_ context.Context, req AgentRequest) (AgentResult, error) {
		if req.TaskID != "T1" {
			return AgentResult{}, errors.New("later wave dispatched")
		}
		calls++
		return AgentResult{ExitCode: calls}, errors.New("distinct failure")
	})
	summary, err := f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
	if calls != 4 || summary.Tasks["T1"].Attempts != 4 || summary.Tasks["T2"].Attempts != 0 {
		t.Fatalf("repair budget: %d %+v", calls, summary)
	}
	budget := f.view(t).Budgets["T1"]
	if budget.FixIterations != 3 || budget.AllowedFixIterations != 3 || budget.FailureHalted || len(budget.FailureCounts) != 4 {
		t.Fatalf("budget=%+v", budget)
	}
	f.opts.Resume = true
	summary, err = f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
	if calls != 4 {
		t.Fatal("launched fourth repair without override")
	}
	f.override(t, "T1", runlog.HumanOverride{ExtraFixIterations: 1})
	f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
		if req.TaskID == "T1" && !strings.Contains(req.Prompt, "Fix iteration: 4") {
			return AgentResult{}, errors.New("override did not preserve cumulative iterations")
		}
		calls++
		return controllerTestWorker(ctx, req)
	})
	summary, err = f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusAwaitingReview)
	if calls != 6 || f.view(t).Budgets["T1"].FixIterations != 4 {
		t.Fatalf("override resume calls=%d", calls)
	}
}

func controllerTestRollback(t *testing.T, conflict bool) {
	t.Helper()
	f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": nil, "T3": {"T1", "T2"}})
	var calls atomic.Int32
	f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
		calls.Add(1)
		return controllerTestWorker(ctx, req)
	})
	f.opts.MaxParallel = 2
	var injected atomic.Bool
	f.controller.Check = func(ctx context.Context, dir string, out io.Writer, _ bool) error {
		if conflict && strings.HasSuffix(filepath.ToSlash(dir), "-T2") && injected.CompareAndSwap(false, true) {
			// Inject a separate control-checkout commit to make the second sorted
			// cherry-pick conflict, after the first task has integrated successfully.
			if err := controllerTestWrite(f.root, "work/T2/file.txt", "conflicting control change\n"); err != nil {
				return err
			}
			for _, args := range [][]string{{"add", "work/T2/file.txt"}, {"-c", "commit.gpgsign=false", "commit", "-m", "injected conflict"}} {
				if _, err := gitOutput(ctx, f.root, args...); err != nil {
					return err
				}
			}
		}
		if !conflict && dir == f.root {
			_, _ = fmt.Fprintln(out, "integrated check failed")
			return errors.New("go test ./...: combined regression")
		}
		return nil
	}
	summary, err := f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
	if head, cleanErr := EnsureCleanRepo(context.Background(), f.root); cleanErr != nil || head != f.base || summary.CurrentHead != f.base {
		t.Fatalf("rollback HEAD=%s err=%v summary=%+v", head, cleanErr, summary)
	}
	if calls.Load() != 2 || summary.Tasks["T3"].Attempts != 0 || summary.WavesCompleted != 0 {
		t.Fatalf("later wave dispatched: %d %+v", calls.Load(), summary)
	}
	for _, id := range []string{"T1", "T2"} {
		ts := summary.Tasks[id]
		if ts.Status == TaskStatusCompleted || ts.IntegratedCommit != "" || ts.TaskCommit == "" {
			t.Fatalf("partial integration persisted: %+v", ts)
		}
		if _, err := os.Stat(filepath.Join(f.root, filepath.FromSlash(ts.WorktreeRel))); err != nil {
			t.Fatalf("diagnostic worktree removed: %v", err)
		}
	}
	state, err := LoadState(f.root, f.opts.RunID)
	if err != nil || state.CurrentHead != f.base || state.Status != StateStatusNeedsHuman {
		t.Fatalf("rollback state %+v %v", state, err)
	}
	found := false
	for _, event := range f.view(t).Events {
		if event.Phase == "validation" && strings.Contains(event.Message, "rolled back") {
			found = true
			if len(event.Evidence) == 0 {
				t.Fatal("rollback has no failure evidence")
			}
			if conflict {
				if event.TaskID != "T2" || event.FailureSignature != "integration-conflict:T2" {
					t.Fatalf("conflict event %+v", event)
				}
			} else if event.TaskID != "" || event.FailureSignature != "" {
				t.Fatalf("invalid run-level telemetry %+v", event)
			}
		}
	}
	if !found {
		t.Fatal("missing rollback validation")
	}
	if conflict && !strings.Contains(gitTestRun(t, f.root, "reflog", "--format=%gs"), "cherry-pick: orch(controller-test/T1)") {
		t.Fatal("conflict was not mid-wave after T1 integrated")
	}
}

func TestControllerAtomicWaveRollbackOnMidWaveConflict(t *testing.T) { controllerTestRollback(t, true) }
func TestControllerAtomicWaveRollbackOnPostWaveCheckFailure(t *testing.T) {
	controllerTestRollback(t, false)
}

func TestControllerInfrastructureFailureStopsWave(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": nil, "T3": {"T1", "T2"}})
	f.opts.MaxParallel = 2
	f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
		if req.TaskID == "T1" {
			return AgentResult{ExitCode: 1}, errors.New("repeated task failure")
		}
		return controllerTestWorker(ctx, req)
	})
	f.controller.Check = func(ctx context.Context, dir string, _ io.Writer, _ bool) error {
		// Simulate infrastructure losing the checked candidate before commit.
		// The commit helper must fail closed; this failure dominates a parallel
		// task reaching its ordinary needs-human repair limit.
		_, err := gitOutput(ctx, dir, "reset", "--hard", f.base+"^")
		return err
	}
	summary, err := f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusFailed)
	if summary.Tasks["T1"].Status != TaskStatusHalted || summary.Tasks["T2"].Status != TaskStatusFailed || summary.Tasks["T3"].Attempts != 0 {
		t.Fatalf("infrastructure failure state: %+v", summary)
	}
	if head, err := EnsureCleanRepo(context.Background(), f.root); err != nil || head != f.base {
		t.Fatalf("failed wave changed control HEAD: %s %v", head, err)
	}
	f.view(t)
}

func TestControllerResumeSkipsCompletedAndFailsClosedOnDivergedHeadOrSpecMismatch(t *testing.T) {
	t.Run("skip-completed-and-review-idempotence", func(t *testing.T) {
		f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": {"T1"}})
		calls := map[string]int{}
		f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
			calls[req.TaskID]++
			if req.TaskID == "T2" {
				return AgentResult{ExitCode: 5}, errors.New("halt wave 2")
			}
			return controllerTestWorker(ctx, req)
		})
		summary, err := f.execute(t)
		controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
		firstCommit := summary.Tasks["T1"].IntegratedCommit
		if calls["T1"] != 1 || calls["T2"] != 3 || summary.WavesCompleted != 1 {
			t.Fatalf("first execution %+v calls=%v", summary, calls)
		}
		// Stale current-run worktree is removed, while unrelated and completed
		// task worktrees remain untouched during resume cleanup.
		unrelated, err := CreateDetachedWorktree(context.Background(), f.root, DefaultWorktreeRoot, "unrelated", firstCommit)
		if err != nil {
			t.Fatal(err)
		}
		completed, err := CreateDetachedWorktree(context.Background(), f.root, DefaultWorktreeRoot, controllerTaskName(f.opts.RunID, "T1"), firstCommit)
		if err != nil {
			t.Fatal(err)
		}
		f.override(t, "T2", runlog.HumanOverride{ResetFailureSignatures: true})
		f.opts.Resume = true
		f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
			calls[req.TaskID]++
			if req.TaskID != "T2" {
				return AgentResult{}, errors.New("completed task re-run")
			}
			return controllerTestWorker(ctx, req)
		})
		summary, err = f.execute(t)
		controllerTestAssertStatus(t, summary, err, StateStatusAwaitingReview)
		if calls["T1"] != 1 || calls["T2"] != 4 || summary.Tasks["T1"].IntegratedCommit != firstCommit {
			t.Fatalf("resume replayed completed task %v", calls)
		}
		for _, wt := range []string{unrelated, completed} {
			if _, err := os.Stat(wt); err != nil {
				t.Fatalf("unowned worktree removed %s: %v", wt, err)
			}
		}
		before := len(f.view(t).Events)
		repeated, err := f.execute(t)
		if err != nil || !reflect.DeepEqual(summary, repeated) || before != len(f.view(t).Events) {
			t.Fatalf("handoff not idempotent %+v %v", repeated, err)
		}
		reviews := 0
		f.opts.ReviewerMode = ReviewerModeCommand
		f.controller.Reviewer = controllerTestRunner(func(_ context.Context, req AgentRequest) (AgentResult, error) {
			reviews++
			if req.Role != "code-review" {
				return AgentResult{}, errors.New("bad review role")
			}
			return AgentResult{OutputMessage: "Independent report"}, nil
		})
		reviewed, err := f.execute(t)
		controllerTestAssertStatus(t, reviewed, err, StateStatusReviewed)
		if reviews != 1 || calls["T1"] != 1 || calls["T2"] != 4 {
			t.Fatal("handoff to command repeated tasks")
		}
		before = len(f.view(t).Events)
		repeated, err = f.execute(t)
		if err != nil || !reflect.DeepEqual(reviewed, repeated) || reviews != 1 || before != len(f.view(t).Events) {
			t.Fatalf("reviewed not idempotent %+v %v", repeated, err)
		}
	})
	for _, kind := range []string{"diverged", "missing-integrated", "spec-hash", "tasks-hash", "state-spec"} {
		t.Run(kind, func(t *testing.T) {
			f := controllerTestNew(t, map[string][]string{"T1": nil})
			summary, err := f.execute(t)
			if err != nil {
				t.Fatal(err)
			}
			f.opts.Resume = true
			calls := 0
			f.controller.Worker = controllerTestRunner(func(context.Context, AgentRequest) (AgentResult, error) { calls++; return AgentResult{}, nil })
			switch kind {
			case "diverged":
				gitTestRun(t, f.root, "reset", "--hard", f.base)
				gitTestWrite(t, f.root, "independent.txt", "diverged branch")
				gitTestCommit(t, f.root, "diverged")
			case "missing-integrated", "state-spec":
				st, err := LoadState(f.root, f.opts.RunID)
				if err != nil {
					t.Fatal(err)
				}
				if kind == "missing-integrated" {
					ts := st.Tasks["T1"]
					ts.IntegratedCommit = ""
					st.Tasks["T1"] = ts
				} else {
					st.SpecID = "other"
				}
				if err := SaveState(f.root, st); err != nil {
					t.Fatal(err)
				}
			case "spec-hash":
				gitTestWrite(t, f.root, f.snapshot.Path+"/spec.md", string(f.snapshot.Markdown)+"\n")
			case "tasks-hash":
				gitTestWrite(t, f.root, f.snapshot.Path+"/tasks.json", string(f.snapshot.TaskJSON)+"\n")
			}
			_, err = f.execute(t)
			if err == nil || calls != 0 {
				t.Fatalf("accepted %s resume for %s: %v calls=%d", kind, summary.CurrentHead, err, calls)
			}
		})
	}
}

func TestControllerCommandReviewerGate(t *testing.T) {
	for _, kind := range []string{"success", "mutation", "head-mutation", "exit", "error", "timeout", "budget", "keep-worktree", "keep-failure"} {
		t.Run(kind, func(t *testing.T) {
			f := controllerTestNew(t, map[string][]string{"T1": nil})
			f.opts.ReviewerMode = ReviewerModeCommand
			if kind == "keep-worktree" || kind == "keep-failure" {
				f.opts.KeepWorktrees = true
			}
			calls := 0
			reviewerPath := ""
			f.controller.Reviewer = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
				calls++
				reviewerPath = req.Workdir
				if req.Role != "code-review" || req.TaskID != "" || !strings.Contains(req.Prompt, "Review round: 1") || !strings.Contains(req.Prompt, "strictly read-only") {
					return AgentResult{}, errors.New("review request mismatch")
				}
				switch kind {
				case "mutation":
					return AgentResult{}, controllerTestWrite(req.Workdir, "work/T1/file.txt", "reviewer mutation")
				case "keep-failure":
					return AgentResult{TimedOut: true}, controllerTestWrite(req.Workdir, "work/T1/file.txt", "reviewer mutation before timeout")
				case "head-mutation":
					_, err := gitOutput(ctx, req.Workdir, "reset", "--hard", f.base)
					return AgentResult{}, err
				case "exit":
					return AgentResult{ExitCode: 2, Stderr: []byte("review failed\x00")}, nil
				case "error":
					return AgentResult{}, errors.New("failed to start reviewer")
				case "timeout":
					return AgentResult{TimedOut: true}, context.DeadlineExceeded
				}
				return AgentResult{OutputMessage: "Observed: candidate inspected. Contract relied on: frozen CT-AC-01."}, nil
			})
			if kind == "budget" {
				if err := f.store.NoteWithOptions(f.opts.RunID, runlog.NoteOptions{Phase: "review", Role: "code-review", ReviewRound: 3, Message: "prior review rounds"}, runlog.Source{Commit: f.base}); err != nil {
					t.Fatal(err)
				}
			}
			summary, err := f.execute(t)
			expected := StateStatusFailed
			if kind == "success" || kind == "keep-worktree" {
				expected = StateStatusReviewed
			}
			if kind == "budget" {
				expected = StateStatusNeedsHuman
			}
			controllerTestAssertStatus(t, summary, err, expected)
			view := f.view(t)
			if kind == "budget" {
				if calls != 0 || view.Budgets[runlog.RunScopeKey].ReviewRounds != 3 {
					t.Fatal("reviewer launched past budget")
				}
				return
			}
			if calls != 1 {
				t.Fatalf("reviewer calls=%d", calls)
			}
			if head, cleanErr := EnsureCleanRepo(context.Background(), f.root); cleanErr != nil || head != summary.CurrentHead {
				t.Fatalf("reviewer touched control checkout %s %v", head, cleanErr)
			}
			_, statErr := os.Stat(reviewerPath)
			if kind == "keep-worktree" || kind == "keep-failure" {
				if statErr != nil {
					t.Fatal(statErr)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("reviewer worktree leaked: %v", statErr)
			}
			if expected == StateStatusReviewed {
				if view.Budgets[runlog.RunScopeKey].ReviewRounds != 1 || summary.ReviewerReportEvidence == "" || !strings.Contains(f.evidence(t, summary.ReviewerReportEvidence), "Observed: candidate inspected") {
					t.Fatalf("review evidence missing %+v %+v", summary, view.Budgets)
				}
			} else {
				if view.Budgets[runlog.RunScopeKey].ReviewRounds != 0 || summary.ReviewerReportEvidence != "" {
					t.Fatalf("failed reviewer consumed review round %+v", view.Budgets)
				}
				found := false
				for _, event := range view.Events {
					if event.Phase == "validation" && event.TaskID == "" {
						found = true
						if event.Role != "controller" || event.ReviewRound != 0 || len(event.Evidence) == 0 {
							t.Fatalf("review failure %+v", event)
						}
					}
				}
				if !found {
					t.Fatal("review failure not recorded")
				}
			}
		})
	}
	t.Run("matching-exec-identity", func(t *testing.T) {
		f := controllerTestNew(t, map[string][]string{"T1": nil})
		f.opts.ReviewerMode = ReviewerModeCommand
		f.controller.Worker = NewExecRunner(ExecSpec{Executable: "must-not-run"})
		f.controller.Reviewer = NewExecRunner(ExecSpec{Executable: "must-not-run", Args: []string{}})
		_, err := f.execute(t)
		if err == nil || !strings.Contains(err.Error(), "identities") {
			t.Fatalf("matching reviewer accepted: %v", err)
		}
	})
}

func TestControllerPreconditions(t *testing.T) {
	for _, kind := range []string{"root", "store", "worker", "typed-nil-worker", "spec", "run", "parallel", "worktree", "mode", "reviewer", "typed-nil-reviewer", "closed", "schema-v1", "dirty", "existing-state", "resume-missing"} {
		t.Run(kind, func(t *testing.T) {
			f := controllerTestNew(t, map[string][]string{"T1": nil})
			calls := 0
			f.controller.Worker = controllerTestRunner(func(context.Context, AgentRequest) (AgentResult, error) { calls++; return AgentResult{}, nil })
			switch kind {
			case "root":
				f.controller.Root = ""
			case "store":
				f.controller.Store = nil
			case "worker":
				f.controller.Worker = nil
			case "typed-nil-worker":
				f.controller.Worker = (*ExecRunner)(nil)
			case "spec":
				f.opts.SpecPath = "../escape"
			case "run":
				f.opts.RunID = "invalid"
			case "parallel":
				f.opts.MaxParallel = -1
			case "worktree":
				f.opts.WorktreeRoot = "outside"
			case "mode":
				f.opts.ReviewerMode = "automatic-approval"
			case "reviewer":
				f.opts.ReviewerMode = ReviewerModeCommand
			case "typed-nil-reviewer":
				f.opts.ReviewerMode = ReviewerModeCommand
				f.controller.Reviewer = (*ExecRunner)(nil)
			case "closed":
				if err := f.store.Finish(f.opts.RunID, "failed", "closed", nil, runlog.Source{Commit: f.base}); err != nil {
					t.Fatal(err)
				}
			case "schema-v1":
				path := filepath.Join(f.root, ".agent", "runs", f.opts.RunID, "manifest.json")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var manifest runlog.Manifest
				if err := json.Unmarshal(raw, &manifest); err != nil {
					t.Fatal(err)
				}
				manifest.SchemaVersion = 1
				raw, err = json.Marshal(manifest)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			case "dirty":
				gitTestWrite(t, f.root, "outside.txt", "dirty")
			case "existing-state":
				plan, err := BuildPlan(f.snapshot)
				if err != nil {
					t.Fatal(err)
				}
				st := State{SchemaVersion: 1, RunID: f.opts.RunID, SpecID: plan.SpecID, SpecPath: plan.SpecPath, SpecSHA256: plan.SpecSHA256, TasksSHA256: plan.TasksSHA256, BaseCommit: f.base, CurrentHead: f.base, Status: StateStatusRunning, Tasks: map[string]TaskState{"T1": {Status: TaskStatusPending}}}
				if err := SaveState(f.root, st); err != nil {
					t.Fatal(err)
				}
			case "resume-missing":
				f.opts.Resume = true
			}
			if _, err := f.execute(t); err == nil || calls != 0 {
				t.Fatalf("precondition %s accepted: %v calls=%d", kind, err, calls)
			}
		})
	}
}

func TestControllerCancellationAndTimeout(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("keep-%t", keep), func(t *testing.T) {
			f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": nil, "T3": {"T1", "T2"}})
			f.opts.KeepWorktrees = keep
			ctx, cancel := context.WithCancel(context.Background())
			calls := 0
			f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
				calls++
				cancel()
				<-ctx.Done()
				return AgentResult{ExitCode: -1}, ctx.Err()
			})
			_, err := f.controller.Execute(ctx, f.opts)
			if !errors.Is(err, context.Canceled) || calls != 1 {
				t.Fatalf("cancellation err=%v calls=%d", err, calls)
			}
			state, err := LoadState(f.root, f.opts.RunID)
			if err != nil || state.Tasks["T2"].Attempts != 0 || state.Tasks["T3"].Attempts != 0 {
				t.Fatalf("cancellation state %+v %v", state, err)
			}
			wt := filepath.Join(f.root, DefaultWorktreeRoot, controllerTaskName(f.opts.RunID, "T1"))
			_, err = os.Stat(wt)
			if keep && err != nil || !keep && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("cancellation worktree keep=%t err=%v", keep, err)
			}
		})
	}
	t.Run("cancel-integrated-wave", func(t *testing.T) {
		f := controllerTestNew(t, map[string][]string{"T1": nil, "T2": nil, "T3": {"T1", "T2"}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f.controller.Check = func(_ context.Context, dir string, _ io.Writer, _ bool) error {
			if dir == f.root {
				cancel()
				return ctx.Err()
			}
			return nil
		}
		summary, err := f.controller.Execute(ctx, f.opts)
		if !errors.Is(err, context.Canceled) || summary.CurrentHead != f.base || summary.Tasks["T3"].Attempts != 0 {
			t.Fatalf("integrated cancellation: %+v %v", summary, err)
		}
		if head, err := EnsureCleanRepo(context.Background(), f.root); err != nil || head != f.base {
			t.Fatalf("canceled wave not rolled back: %s %v", head, err)
		}
		for _, id := range []string{"T1", "T2"} {
			if _, err := os.Stat(filepath.Join(f.root, DefaultWorktreeRoot, controllerTaskName(f.opts.RunID, id))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("canceled integration worktree retained: %v", err)
			}
		}
	})
	t.Run("enforced-request-timeout", func(t *testing.T) {
		f := controllerTestNew(t, map[string][]string{"T1": nil})
		f.opts.Timeout = time.Millisecond
		calls := 0
		f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
			calls++
			if req.Timeout != time.Millisecond {
				return AgentResult{}, errors.New("timeout missing")
			}
			<-ctx.Done()
			return AgentResult{ExitCode: -1}, ctx.Err()
		})
		summary, err := f.execute(t)
		controllerTestAssertStatus(t, summary, err, StateStatusNeedsHuman)
		if calls != 3 || !f.view(t).Budgets["T1"].FailureHalted || summary.Tasks["T1"].LastFailureSignature != "worker-timeout:T1" {
			t.Fatalf("timeout budget %+v calls=%d", summary, calls)
		}
	})
}

func TestControllerAgentLogPrioritizesOutputAndError(t *testing.T) {
	result := AgentResult{
		OutputMessage: "Primary agent response\nComplete findings and next action.",
		Stdout:        []byte(strings.Repeat("stdout noise\n", MaxCapturedBytes/len("stdout noise\n")+1)),
		Stderr:        []byte(strings.Repeat("stderr noise\n", MaxCapturedBytes/len("stderr noise\n")+1)),
	}
	err := errors.New("agent failed after writing the primary response")
	log := controllerAgentLog(result, err)
	if len(log) > MaxCapturedBytes {
		t.Fatalf("agent log has %d bytes, cap is %d", len(log), MaxCapturedBytes)
	}
	text := string(log)
	errorLine := "Agent error: " + err.Error()
	for _, want := range []string{errorLine, result.OutputMessage} {
		if !strings.Contains(text, want) {
			t.Errorf("agent log lost %q to noisy output", want)
		}
	}
	if !strings.HasPrefix(text, errorLine+"\n\n"+result.OutputMessage+"\n\nstdout noise\n") {
		t.Error("agent log does not begin with the error and primary response before stdout")
	}
}

func TestControllerEvidenceBoundAndReviewOverride(t *testing.T) {
	f := controllerTestNew(t, map[string][]string{"T1": nil})
	f.opts.WorktreeRoot = ".agent/custom-worktrees"
	f.controller.Worker = controllerTestRunner(func(ctx context.Context, req AgentRequest) (AgentResult, error) {
		result, err := controllerTestWorker(ctx, req)
		result.OutputMessage = strings.Repeat("界\x00", MaxCapturedBytes/3+10)
		return result, err
	})
	f.controller.Check = func(_ context.Context, _ string, out io.Writer, _ bool) error {
		_, err := io.WriteString(out, strings.Repeat("界", MaxCapturedBytes/3+10))
		return err
	}
	summary, err := f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusAwaitingReview)
	for _, event := range f.view(t).Events {
		for _, evidence := range event.Evidence {
			text := f.evidence(t, evidence.Path)
			if !utf8.ValidString(text) || len(text) > MaxCapturedBytes || strings.ContainsRune(text, '\x00') {
				t.Fatal("oversized or invalid evidence")
			}
		}
	}
	if err := f.store.NoteWithOptions(f.opts.RunID, runlog.NoteOptions{Phase: "review", Role: "code-review", ReviewRound: 3, Message: "Previous review rounds exhausted"}, runlog.Source{Commit: summary.CurrentHead}); err != nil {
		t.Fatal(err)
	}
	f.override(t, "", runlog.HumanOverride{ExtraReviewRounds: 1})
	f.opts.Resume, f.opts.ReviewerMode = true, ReviewerModeCommand
	f.controller.Reviewer = controllerTestRunner(func(_ context.Context, req AgentRequest) (AgentResult, error) {
		if !strings.Contains(req.Prompt, "Review round: 4") {
			return AgentResult{}, errors.New("review override did not preserve cumulative rounds")
		}
		return AgentResult{OutputMessage: "Independent review with extended allowance."}, nil
	})
	summary, err = f.execute(t)
	controllerTestAssertStatus(t, summary, err, StateStatusReviewed)
	if f.view(t).Budgets[runlog.RunScopeKey].ReviewRounds != 4 {
		t.Fatal("review allowance not extended")
	}
}
