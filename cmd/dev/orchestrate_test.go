package main

import (
	"bytes"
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
	"testing"
	"time"

	"my-bilibili/internal/orchestrator"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

const orchestrateTestSpec = "specs/orchestrate-test"

func orchestrateTestWrite(t *testing.T, root, path, text string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func orchestrateTestRepo(t *testing.T) (string, string) {
	t.Helper()
	// The controller's Git subprocesses inherit this isolated configuration too.
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitCommand(t, root, "init", "--quiet")
	gitCommand(t, root, "config", "core.hooksPath", filepath.Join(root, ".git", "no-hooks"))
	orchestrateTestWrite(t, root, ".gitignore", "/.agent/\n")
	orchestrateTestWrite(t, root, orchestrateTestSpec+"/spec.md", "# CLI fixture\n\n### CLI-AC-01\nVerbatim offline acceptance.\n")
	def := spec.Definition{SchemaVersion: 1, SpecID: "orchestrate-test"}
	for _, id := range []string{"T3", "T2", "T1"} {
		var deps []string
		if id == "T3" {
			deps = []string{"T1", "T2"}
		}
		def.Tasks = append(def.Tasks, spec.Task{
			ID: id, Title: "Implement " + id, DependsOn: deps, WritePaths: []string{"work/" + id + ".txt"},
			Acceptance: []string{"CLI-AC-01"}, Checks: []string{"declarative-only-not-an-executable"},
		})
		orchestrateTestWrite(t, root, "work/"+id+".txt", "base\n")
	}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	orchestrateTestWrite(t, root, orchestrateTestSpec+"/tasks.json", string(data))
	gitCommand(t, root, "add", ".")
	gitCommand(t, root, "commit", "--quiet", "-m", "offline CLI fixture")
	source, err := sourceInfo(root)
	if err != nil || source.Dirty {
		t.Fatalf("fixture source: %+v, %v", source, err)
	}
	return root, source.Commit
}

func orchestrateTestRun(t *testing.T, root string) (*runlog.Store, string) {
	t.Helper()
	var out bytes.Buffer
	if err := execute(context.Background(), root, []string{"run", "new", "--spec", orchestrateTestSpec}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	store, err := runlog.New(root)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(out.String())
	view, err := store.Read(id)
	if err != nil || view.Manifest.SchemaVersion != 2 {
		t.Fatalf("expected schema v2 fixture run: %+v, %v", view.Manifest, err)
	}
	return store, id
}

func TestOrchestratePlanCLI(t *testing.T) {
	root, _ := orchestrateTestRepo(t)
	var out bytes.Buffer
	args := []string{"orchestrate", "plan", "--spec", orchestrateTestSpec}
	if err := execute(context.Background(), root, args, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var plan orchestrator.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	wantWaves := []orchestrator.Wave{{Index: 0, TaskIDs: []string{"T1", "T2"}}, {Index: 1, TaskIDs: []string{"T3"}}}
	snapshot, err := spec.Load(root, orchestrateTestSpec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Waves, wantWaves) || plan.SpecPath != orchestrateTestSpec || plan.SpecID != "orchestrate-test" ||
		plan.SpecSHA256 != fmt.Sprintf("%x", sha256.Sum256(snapshot.Markdown)) || plan.TasksSHA256 != fmt.Sprintf("%x", sha256.Sum256(snapshot.TaskJSON)) {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	first := out.String()
	out.Reset()
	if err := execute(context.Background(), root, args, &out, io.Discard); err != nil || out.String() != first {
		t.Fatalf("plan is not deterministic: %v, %s", err, &out)
	}
	for _, bad := range [][]string{{}, {"unknown"}, {"plan"}, {"plan", "--spec", "specs/missing"}, {"plan", "--spec", "../outside"}, {"plan", "extra"}} {
		out.Reset()
		if err := execute(context.Background(), root, append([]string{"orchestrate"}, bad...), &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatalf("accepted %v: err=%v, output=%s", bad, err, &out)
		}
	}
	orchestrateTestWrite(t, root, orchestrateTestSpec+"/tasks.json", `{"schema_version":1,"spec_id":"orchestrate-test","tasks":[]}`)
	out.Reset()
	if err := execute(context.Background(), root, args, &out, io.Discard); err == nil || out.Len() != 0 {
		t.Fatalf("invalid spec accepted: %v, %s", err, &out)
	}
}

func TestOrchestratePacketCLI(t *testing.T) {
	root, base := orchestrateTestRepo(t)
	orchestrateTestWrite(t, root, "work/T1.txt", "candidate\n")
	gitCommand(t, root, "add", ".")
	gitCommand(t, root, "commit", "--quiet", "-m", "candidate")
	head, err := sourceInfo(root)
	if err != nil {
		t.Fatal(err)
	}
	runID := "20261201T000000Z-abcdef123456"
	for _, role := range []string{"implementation", "code-review-task", "code-review-run"} {
		t.Run(role, func(t *testing.T) {
			args := []string{"orchestrate", "packet", "--spec", orchestrateTestSpec, "--base", "HEAD~1", "--run", runID, "--worktree", root}
			request := orchestrator.PacketRequest{BaseCommit: base, RunID: runID, WorktreePath: root}
			if role == "implementation" {
				args = append(args, "--role", "implementation", "--task", "T1")
				request.Role, request.TaskID = "implementation", "T1"
			} else {
				args = append(args, "--role", "code-review", "--head", "HEAD")
				request.Role, request.HeadCommit = "code-review", head.Commit
				if role == "code-review-task" {
					args = append(args, "--task", "T1")
					request.TaskID = "T1"
				}
			}
			snapshot, err := spec.Load(root, orchestrateTestSpec)
			if err != nil {
				t.Fatal(err)
			}
			request.Snapshot = snapshot
			want, err := orchestrator.BuildPacket(request)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := execute(context.Background(), root, args, &out, io.Discard); err != nil || out.String() != want {
				t.Fatalf("stdout packet: %v\n%s", err, &out)
			}
			filename := filepath.Join(t.TempDir(), "packet.md")
			for _, existing := range []bool{false, true} {
				if existing {
					orchestrateTestWrite(t, filepath.Dir(filename), "packet.md", strings.Repeat("stale", len(want)))
				}
				out.Reset()
				if err := execute(context.Background(), root, append(args, "--out", filename), &out, io.Discard); err != nil || out.Len() != 0 {
					t.Fatalf("file packet (existing=%t): %v, %s", existing, err, &out)
				}
				data, err := os.ReadFile(filename)
				if err != nil || string(data) != want {
					t.Fatalf("file content (existing=%t): %v\n%s", existing, err, data)
				}
			}
		})
	}
	valid := []string{"orchestrate", "packet", "--spec", orchestrateTestSpec, "--role", "implementation", "--task", "T1", "--base", "HEAD"}
	for _, extra := range [][]string{
		{"--base=--help"}, {"--head=--help"}, {"--base", "HEAD\n"}, {"--head", "HEAD\t"},
		{"--base", "missing-revision"}, {"--role", "unknown"}, {"--task", "missing"},
		{"--role", "code-review"}, {"--head", "HEAD"}, {"--head", "missing-revision"},
		{"--run", "invalid"}, {"--out", t.TempDir()},
	} {
		var out bytes.Buffer
		if err := execute(context.Background(), root, append(append([]string{}, valid...), extra...), &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatalf("accepted invalid packet flags %v: %v, %s", extra, err, &out)
		}
	}
	for _, flags := range [][]string{
		{}, {"--spec", orchestrateTestSpec}, {"--spec", orchestrateTestSpec, "--role", "implementation"},
		{"--role", "implementation", "--base", "HEAD"}, {"--spec", orchestrateTestSpec, "--base", "HEAD"},
	} {
		if err := execute(context.Background(), root, append([]string{"orchestrate", "packet"}, flags...), io.Discard, io.Discard); err == nil {
			t.Fatalf("accepted missing required flags: %v", flags)
		}
	}
	t.Run("unborn", func(t *testing.T) {
		gitCommand(t, root, "checkout", "--orphan", "unborn")
		if err := execute(context.Background(), root, valid, io.Discard, io.Discard); err == nil {
			t.Fatal("accepted unborn base")
		}
	})
	t.Run("symlink output", func(t *testing.T) {
		// Return to a valid commit so the output guard is actually reached.
		gitCommand(t, root, "checkout", "--detach", head.Commit)
		dir := t.TempDir()
		target := filepath.Join(dir, "target.md")
		orchestrateTestWrite(t, dir, "target.md", "preserve me")
		link := filepath.Join(dir, "link.md")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if err := execute(context.Background(), root, append(valid, "--out", link), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("symlink output was not rejected by file guard: %v", err)
		}
		data, err := os.ReadFile(target)
		if err != nil || string(data) != "preserve me" {
			t.Fatalf("symlink target changed: %q, %v", data, err)
		}
	})
}

func TestOrchestrateRunFlagGuards(t *testing.T) {
	base := []string{"--spec", orchestrateTestSpec, "--run", "20261201T000000Z-abcdef123456"}
	// Exercise production dispatch as well as the injected execution seam below.
	if err := execute(context.Background(), t.TempDir(), append(append([]string{"orchestrate", "run"}, base...), "--worker-profile", "custom"), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "custom requires --worker-cmd") {
		t.Fatalf("orchestrate run dispatch lost flag guard: %v", err)
	}
	guards := []struct {
		name string
		args []string
		want string
	}{
		{"preset with command", []string{"--worker-profile", "codex-gpt-6.1-sol-high", "--worker-cmd", `["never-execute"]`}, "--worker-cmd requires"},
		{"custom without command", []string{"--worker-profile", "custom"}, "custom requires"},
		{"handoff with command", []string{"--reviewer-cmd", `["never-execute"]`}, "--reviewer-cmd requires"},
		{"command without reviewer", []string{"--reviewer-mode", "command"}, "command requires"},
		{"negative timeout", []string{"--timeout", "-1ns"}, "--timeout must be >= 0"},
		{"zero parallel", []string{"--max-parallel", "0"}, "--max-parallel must be >= 1"},
		{"negative parallel", []string{"--max-parallel", "-1"}, "--max-parallel must be >= 1"},
		{"unknown profile", []string{"--worker-profile", "unknown"}, "unknown runner profile"},
		{"unknown reviewer", []string{"--reviewer-mode", "unknown"}, "unknown reviewer mode"},
		{"identical commands", []string{"--worker-profile", "custom", "--worker-cmd", `["never-execute","same"]`, "--reviewer-mode", "command", "--reviewer-cmd", `["never-execute","same"]`}, "identities must differ"},
	}
	for _, name := range []string{"worker", "reviewer"} {
		for _, raw := range []string{`[`, `"executable"`, `{}`, `null`, `[]`, `[""]`, `["  "]`, `[null]`, `["exe",null]`, `["exe",1]`, `[true]`, `["exe"] []`, `["exe"] trailing`} {
			args := []string{"--worker-profile", "custom", "--worker-cmd", raw}
			if name == "reviewer" {
				args = []string{"--reviewer-mode", "command", "--reviewer-cmd", raw}
			}
			guards = append(guards, struct {
				name string
				args []string
				want string
			}{name + " " + raw, args, "--" + name + "-cmd"})
		}
	}
	for _, guard := range guards {
		t.Run(guard.name, func(t *testing.T) {
			var out bytes.Buffer
			// Nil store and nonexistent root prove guards run before the controller.
			err := orchestrateRunWithCheck(context.Background(), filepath.Join(t.TempDir(), "missing"), nil, append(append([]string{}, base...), guard.args...), &out, io.Discard, nil)
			if err == nil || !strings.Contains(err.Error(), guard.want) || out.Len() != 0 {
				t.Fatalf("guard: err=%v, want %q; output=%s", err, guard.want, &out)
			}
		})
	}
	for _, args := range [][]string{{}, {"--spec", orchestrateTestSpec}, {"--run", "20261201T000000Z-abcdef123456"}} {
		if err := orchestrateRunWithCheck(context.Background(), "", nil, args, io.Discard, io.Discard, nil); err == nil || !strings.Contains(err.Error(), "requires --spec and --run") {
			t.Fatalf("missing flags %v: %v", args, err)
		}
	}
	argv, err := orchestrateArgv(" [\"exe with spaces\",\"\",\"; literal $()\"] \n", "worker-cmd")
	if err != nil || !reflect.DeepEqual(argv, []string{"exe with spaces", "", "; literal $()"}) {
		t.Fatalf("valid argv lost literal arguments: %q, %v", argv, err)
	}
}

func orchestrateTestCommand(t *testing.T, mode string) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argv := []string{executable, "-test.run=^TestOrchestrateHelperProcess$", "--", mode, "{workdir}", "{task_id}", "{role}", "{sandbox}", "{output_file}"}
	data, err := json.Marshal(argv)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOrchestrateHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if len(args) != 6 {
		t.Fatal("invalid helper args")
	}
	mode, workdir, taskID, role, sandbox, output := args[0], args[1], args[2], args[3], args[4], args[5]
	prompt, err := io.ReadAll(os.Stdin)
	if err != nil || !strings.Contains(string(prompt), "Verbatim offline acceptance.") || !strings.Contains(string(prompt), "- Role: "+role) {
		t.Fatalf("invalid stdin packet: %v, %s", err, prompt)
	}
	working, err := os.Getwd()
	if err != nil || working != workdir || !strings.Contains(filepath.Base(workdir), "orch-") {
		t.Fatalf("unexpected workdir %s, %v", working, err)
	}
	if output == "" || strings.HasPrefix(output, workdir+string(filepath.Separator)) {
		t.Fatal("output must be controller-owned outside worktree")
	}
	switch mode {
	case "worker", "scope-violation":
		if role != "implementation" || sandbox != "workspace-write" || taskID == "" {
			t.Fatal("worker role/sandbox/task lost")
		}
		if taskID == "T3" {
			for _, dep := range []string{"T1", "T2"} {
				data, err := os.ReadFile(filepath.Join(workdir, "work", dep+".txt"))
				if err != nil || string(data) != "implemented "+dep+"\n" {
					t.Fatalf("dependent task launched before %s integration: %q, %v", dep, data, err)
				}
			}
		}
		path := filepath.Join(workdir, "work", taskID+".txt")
		if mode == "scope-violation" {
			path = filepath.Join(workdir, "out-of-scope.txt")
		}
		if err := os.WriteFile(path, []byte("implemented "+taskID+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "reviewer", "reviewer-fail":
		if role != "code-review" || sandbox != "read-only" || taskID != "" {
			t.Fatal("run-wide reviewer role/sandbox/task lost")
		}
		for _, id := range []string{"T1", "T2", "T3"} {
			data, err := os.ReadFile(filepath.Join(workdir, "work", id+".txt"))
			if err != nil || string(data) != "implemented "+id+"\n" {
				t.Fatalf("review candidate incomplete: %s=%q, %v", id, data, err)
			}
		}
		if mode == "reviewer-fail" {
			os.Exit(7)
		}
	default:
		t.Fatalf("unknown helper mode %q", mode)
	}
	if err := os.WriteFile(output, []byte("Observed vs inferred: deterministic subprocess completed. Contract relied on: offline CLI fixture.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestOrchestrateRunEndToEndSubprocess(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	t.Run("handoff and command resume", func(t *testing.T) {
		root, base := orchestrateTestRepo(t)
		store, id := orchestrateTestRun(t, root)
		args := []string{"--spec", orchestrateTestSpec, "--run", id, "--worker-profile", "custom", "--worker-cmd", orchestrateTestCommand(t, "worker"), "--max-parallel", "2", "--timeout", "10s", "--race", "--worktree-root", ".agent/cli-worktrees"}
		var mu sync.Mutex
		checks := 0
		firstWave := 0
		bothChecking := make(chan struct{})
		checkFn := func(ctx context.Context, dir string, out io.Writer, race bool) error {
			if !race {
				return errors.New("CLI dropped --race")
			}
			mu.Lock()
			checks++
			isFirstWave := strings.HasSuffix(dir, "-T1") || strings.HasSuffix(dir, "-T2")
			if isFirstWave {
				firstWave++
				if firstWave == 2 {
					close(bothChecking)
				}
			}
			mu.Unlock()
			if isFirstWave {
				select {
				case <-bothChecking:
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Second):
					return errors.New("--max-parallel did not allow concurrent first-wave checks")
				}
			}
			_, err := io.WriteString(out, "deterministic offline check\n")
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var out bytes.Buffer
		if err := orchestrateRunWithCheck(ctx, root, store, args, &out, io.Discard, checkFn); err != nil {
			t.Fatalf("handoff: %v\n%s", err, &out)
		}
		summary := orchestrateTestSummary(t, &out, id, orchestrator.StateStatusAwaitingReview)
		if summary.WavesCompleted != 2 || summary.BaseCommit != base || summary.CurrentHead == base || summary.ReviewPacketEvidence == "" || checks != 4 {
			t.Fatalf("incomplete execution: %+v; checks=%d", summary, checks)
		}
		for _, task := range summary.Tasks {
			if task.Attempts != 1 || task.Status != orchestrator.TaskStatusCompleted || task.IntegratedCommit == "" || !strings.HasPrefix(task.WorktreeRel, ".agent/cli-worktrees/") {
				t.Fatalf("unexpected task result: %+v", task)
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(task.WorktreeRel))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("worktree cleanup failed: %v", err)
			}
		}
		packet := orchestrateTestEvidence(t, root, id, summary.ReviewPacketEvidence)
		if !strings.Contains(packet, "- Head commit: "+summary.CurrentHead) || !strings.Contains(packet, "strictly read-only") {
			t.Fatalf("invalid handoff packet: %s", packet)
		}
		view, err := store.Read(id)
		if err != nil || view.Status != "running" {
			t.Fatalf("handoff did not leave run open: %s, %v", view.Status, err)
		}
		out.Reset()
		args = append(args, "--resume", "--reviewer-mode", "command", "--reviewer-cmd", orchestrateTestCommand(t, "reviewer"))
		noChecks := func(context.Context, string, io.Writer, bool) error {
			return errors.New("resume unexpectedly reran implementation")
		}
		if err := orchestrateRunWithCheck(ctx, root, store, args, &out, io.Discard, noChecks); err != nil {
			t.Fatalf("review resume: %v\n%s", err, &out)
		}
		reviewed := orchestrateTestSummary(t, &out, id, orchestrator.StateStatusReviewed)
		if reviewed.CurrentHead != summary.CurrentHead || reviewed.ReviewerReportEvidence == "" || !reflect.DeepEqual(reviewed.Tasks, summary.Tasks) {
			t.Fatalf("resume changed integrated tasks or omitted report: %+v", reviewed)
		}
		if report := orchestrateTestEvidence(t, root, id, reviewed.ReviewerReportEvidence); !strings.Contains(report, "deterministic subprocess completed") {
			t.Fatalf("reviewer report missing helper output: %s", report)
		}
		view, err = store.Read(id)
		if err != nil || view.Status != "running" || view.Budgets[runlog.RunScopeKey].ReviewRounds != 1 {
			t.Fatalf("review gate: status=%s budgets=%+v err=%v", view.Status, view.Budgets, err)
		}
		if _, err := orchestrator.EnsureCleanRepo(ctx, root); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("scope halt still prints summary", func(t *testing.T) {
		root, base := orchestrateTestRepo(t)
		store, id := orchestrateTestRun(t, root)
		var out bytes.Buffer
		args := []string{"--spec", orchestrateTestSpec, "--run", id, "--worker-profile", "custom", "--worker-cmd", orchestrateTestCommand(t, "scope-violation"), "--max-parallel", "2", "--timeout", "10s", "--keep-worktrees"}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := orchestrateRunWithCheck(ctx, root, store, args, &out, io.Discard, func(context.Context, string, io.Writer, bool) error {
			return errors.New("scope violation must halt before canonical checks")
		})
		if err == nil {
			t.Fatal("halt returned success")
		}
		summary := orchestrateTestSummary(t, &out, id, orchestrator.StateStatusNeedsHuman)
		if summary.CurrentHead != base || summary.WavesCompleted != 0 || summary.Tasks["T3"].Attempts != 0 {
			t.Fatalf("halt integrated failed work or dispatched dependent wave: %+v", summary)
		}
		view, err := store.Read(id)
		if err != nil || view.Status != "running" {
			t.Fatalf("halt run: %s, %v", view.Status, err)
		}
		for _, taskID := range []string{"T1", "T2"} {
			task := summary.Tasks[taskID]
			if task.Status != orchestrator.TaskStatusHalted || task.Attempts != 3 || !view.Budgets[taskID].FailureHalted || !strings.HasPrefix(task.LastFailureSignature, "scope-violation:") {
				t.Fatalf("halt did not enforce R4 for %s: %+v, %+v", taskID, task, view.Budgets[taskID])
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(task.WorktreeRel))); err != nil {
				t.Fatalf("--keep-worktrees was dropped: %v", err)
			}
		}
	})
	t.Run("failed review still prints summary", func(t *testing.T) {
		root, _ := orchestrateTestRepo(t)
		store, id := orchestrateTestRun(t, root)
		args := []string{"--spec", orchestrateTestSpec, "--run", id, "--worker-profile", "custom", "--worker-cmd", orchestrateTestCommand(t, "worker"), "--reviewer-mode", "command", "--reviewer-cmd", orchestrateTestCommand(t, "reviewer-fail"), "--max-parallel", "2", "--timeout", "10s"}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var out bytes.Buffer
		err := orchestrateRunWithCheck(ctx, root, store, args, &out, io.Discard, func(context.Context, string, io.Writer, bool) error { return nil })
		if err == nil {
			t.Fatal("failed review returned success")
		}
		summary := orchestrateTestSummary(t, &out, id, orchestrator.StateStatusFailed)
		view, err := store.Read(id)
		if err != nil || summary.WavesCompleted != 2 || view.Budgets[runlog.RunScopeKey].ReviewRounds != 0 {
			t.Fatalf("failed review consumed formal round or lost integrated waves: %+v, %+v, %v", summary, view.Budgets, err)
		}
	})
}

func orchestrateTestSummary(t *testing.T, out *bytes.Buffer, id, status string) orchestrator.RunSummary {
	t.Helper()
	var summary orchestrator.RunSummary
	if err := json.Unmarshal(out.Bytes(), &summary); err != nil {
		t.Fatalf("missing structured summary: %v\n%s", err, out)
	}
	if summary.RunID != id || summary.Status != status {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	return summary
}

func orchestrateTestEvidence(t *testing.T, root, id, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".agent", "runs", id, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
