package orchestrator

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"my-bilibili/internal/spec"
)

func gitTestRun(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, raw)
	}
	return strings.TrimSpace(string(raw))
}

func gitTestWrite(t *testing.T, root, path, contents string) {
	t.Helper()
	path = filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gitTestCommit(t *testing.T, root, message string) string {
	t.Helper()
	gitTestRun(t, root, "add", "-A")
	gitTestRun(t, root, "-c", "commit.gpgsign=false", "commit", "-m", message)
	return gitTestRun(t, root, "rev-parse", "HEAD")
}

func gitTestRepo(t *testing.T) (string, string) {
	t.Helper()
	// Avoid dependence on global Git identities, hooks, excludes, signing, or
	// repository-routing environment variables in the machine running the test.
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "no-global-config"))
	root := t.TempDir()
	gitTestRun(t, root, "init", "--initial-branch=main", "--template=")
	gitTestRun(t, root, "config", "user.name", "Orchestrator Test")
	gitTestRun(t, root, "config", "user.email", "test@local.invalid")
	gitTestRun(t, root, "config", "core.autocrlf", "false")
	gitTestWrite(t, root, ".gitignore", ".agent/\n")
	gitTestWrite(t, root, "allowed/base.txt", "base\n")
	gitTestWrite(t, root, "outside.txt", "outside\n")
	return root, gitTestCommit(t, root, "baseline")
}

func gitTestWorktree(t *testing.T, root, base string) string {
	t.Helper()
	wt, err := CreateDetachedWorktree(context.Background(), root, ".agent/worktrees", "task", base)
	if err != nil {
		t.Fatal(err)
	}
	return wt
}

func TestWorktreeCleanRepo(t *testing.T) {
	root, base := gitTestRepo(t)
	ctx := context.Background()
	if head, err := EnsureCleanRepo(ctx, root); err != nil || head != base {
		t.Fatalf("EnsureCleanRepo = %q, %v", head, err)
	}
	for _, kind := range []string{"unstaged", "staged", "untracked"} {
		t.Run(kind, func(t *testing.T) {
			path := "allowed/base.txt"
			if kind == "untracked" {
				path = "new.txt"
			}
			gitTestWrite(t, root, path, "dirty\n")
			if kind == "staged" {
				gitTestRun(t, root, "add", "-A")
			}
			if _, err := EnsureCleanRepo(ctx, root); err == nil {
				t.Fatal("accepted dirty repo")
			}
			gitTestRun(t, root, "reset", "--hard", base)
			if kind == "untracked" {
				if err := os.Remove(filepath.Join(root, path)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	unborn := t.TempDir()
	gitTestRun(t, unborn, "init", "--template=")
	if _, err := EnsureCleanRepo(ctx, unborn); err == nil {
		t.Fatal("accepted unborn HEAD")
	}
}

func TestWorktreeCreateRemove(t *testing.T) {
	root, base := gitTestRepo(t)
	ctx := context.Background()
	wt := gitTestWorktree(t, root, base)
	resolved, _ := filepath.EvalSymlinks(root)
	if wt != filepath.Join(resolved, ".agent", "worktrees", "task") || gitTestRun(t, wt, "rev-parse", "HEAD") != base {
		t.Fatalf("unexpected worktree %q", wt)
	}
	if got := gitTestRun(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Fatalf("worktree is not detached: %s", got)
	}
	if _, err := CreateDetachedWorktree(ctx, root, ".agent/worktrees", "task", base); err == nil {
		t.Fatal("accepted existing worktree destination")
	}
	gitTestWrite(t, wt, "dirty.txt", "discarded by force removal")
	if err := RemoveWorktree(ctx, root, ".agent/worktrees", "task"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worktree remains: %v", err)
	}
	if err := RemoveWorktree(ctx, root, ".agent/worktrees", "task"); err != nil {
		t.Fatal(err)
	}
	if list := gitTestRun(t, root, "worktree", "list", "--porcelain"); strings.Contains(list, filepath.ToSlash(wt)) {
		t.Fatal("worktree is still registered")
	}
	if _, err := CreateDetachedWorktree(ctx, root, ".agent/worktrees", "bad-sha", "HEAD"); err == nil {
		t.Fatal("accepted non-SHA commit")
	}
	if err := os.MkdirAll(wt, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateDetachedWorktree(ctx, root, ".agent/worktrees", "task", base); err == nil {
		t.Fatal("accepted existing empty directory")
	}
}

func TestRemoveWorktreePrunesMissingRegistration(t *testing.T) {
	root, base := gitTestRepo(t)
	ctx := context.Background()
	wt := gitTestWorktree(t, root, base)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if list := gitTestRun(t, root, "worktree", "list", "--porcelain"); !strings.Contains(list, filepath.ToSlash(wt)) {
		t.Fatal("externally deleted worktree is not registered in the fixture")
	}
	if err := RemoveWorktree(ctx, root, ".agent/worktrees", "task"); err != nil {
		t.Fatal(err)
	}
	if list := gitTestRun(t, root, "worktree", "list", "--porcelain"); strings.Contains(list, filepath.ToSlash(wt)) {
		t.Error("missing worktree registration was not pruned")
	}
	recreated, err := CreateDetachedWorktree(ctx, root, ".agent/worktrees", "task", base)
	if err != nil {
		t.Fatalf("cannot recreate the externally deleted worktree: %v", err)
	}
	if recreated != wt || gitTestRun(t, recreated, "rev-parse", "HEAD") != base {
		t.Fatalf("recreated worktree does not match the original path and commit: %q", recreated)
	}
	if err := RemoveWorktree(ctx, root, ".agent/worktrees", "task"); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeRootRejectsReservedDirs(t *testing.T) {
	root := t.TempDir()
	for _, reserved := range []string{
		".agent/runs", ".agent/Runs", ".agent/runs/nested",
		".agent/orchestrator", ".agent/Orchestrator/nested",
	} {
		t.Run(reserved, func(t *testing.T) {
			if path, err := ValidateWorktreeRoot(root, reserved); err == nil || path != "" {
				t.Fatalf("reserved root %q resolved to %q with error %v", reserved, path, err)
			}
		})
	}
	for _, allowed := range []string{
		".agent", ".agent/worktrees", ".agent/custom-wt",
		".agent/runs-backup", ".agent/orchestrator-backup",
	} {
		t.Run(allowed, func(t *testing.T) {
			if _, err := ValidateWorktreeRoot(root, allowed); err != nil {
				t.Fatalf("rejected permitted root %q: %v", allowed, err)
			}
		})
	}
}

func TestWorktreePathValidation(t *testing.T) {
	root := t.TempDir()
	for _, valid := range []string{".agent", ".agent/worktrees", ".agent/work trees/nested"} {
		if _, err := ValidateWorktreeRoot(root, valid); err != nil {
			t.Fatalf("rejected %q: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", ".", "../escape", ".agent/../escape", ".agentish", "elsewhere", ".agent/中文", ".agent/trailing.", ".agent/CON", `.agent\worktrees`, "/.agent", ".agent//nested"} {
		if _, err := ValidateWorktreeRoot(root, invalid); err == nil {
			t.Fatalf("accepted root %q", invalid)
		}
	}
	for _, invalid := range []string{"", ".", "..", "../escape", "a/b", `a\b`, "-option", "space name", "name\n", "CON", "ends."} {
		if _, err := ResolveWorktreePath(root, ".agent/worktrees", invalid); err == nil {
			t.Fatalf("accepted name %q", invalid)
		}
		if err := RemoveWorktree(context.Background(), root, ".agent/worktrees", invalid); err == nil {
			t.Fatalf("remove accepted name %q", invalid)
		}
	}
	if _, err := ResolveWorktreePath(root, ".agent/worktrees", "ORC-002_attempt.1"); err != nil {
		t.Fatal(err)
	}
	gitTestWrite(t, root, ".agent/not-dir", "file")
	if _, err := ValidateWorktreeRoot(root, ".agent/not-dir/child"); err == nil {
		t.Fatal("accepted non-directory ancestor")
	}
}

func TestWorktreeSymlinkRejection(t *testing.T) {
	for _, rel := range []string{".agent", ".agent/worktrees", ".agent/worktrees/task"} {
		t.Run(rel, func(t *testing.T) {
			root, base := gitTestRepo(t)
			path := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), path); err != nil {
				t.Skipf("symlink creation unavailable: %v", err)
			}
			if _, err := ResolveWorktreePath(root, ".agent/worktrees", "task"); err == nil {
				t.Fatal("resolved symlinked worktree")
			}
			if _, err := CreateDetachedWorktree(context.Background(), root, ".agent/worktrees", "task", base); err == nil {
				t.Fatal("created symlinked worktree")
			}
			if err := RemoveWorktree(context.Background(), root, ".agent/worktrees", "task"); err == nil {
				t.Fatal("removed symlinked worktree")
			}
		})
	}
}

func TestVerifyWorktreeScope(t *testing.T) {
	def := spec.Definition{Tasks: []spec.Task{{ID: "ORC-002", WritePaths: []string{"allowed"}}}}
	for _, kind := range []string{"allowed", "staged-only", "committed", "unstaged", "rename-into-scope", "untracked", "unsafe"} {
		t.Run(kind, func(t *testing.T) {
			root, base := gitTestRepo(t)
			wantPaths, wantViolations := []string{"outside.txt"}, []string{"outside.txt"}
			switch kind {
			case "allowed":
				gitTestWrite(t, root, "allowed/base.txt", "new")
				wantPaths, wantViolations = []string{"allowed/base.txt"}, nil
			case "staged-only":
				gitTestWrite(t, root, "outside.txt", "staged change")
				gitTestRun(t, root, "add", "outside.txt")
				gitTestWrite(t, root, "outside.txt", "outside\n")
			case "committed":
				gitTestWrite(t, root, "outside.txt", "committed change")
				gitTestCommit(t, root, "worker change")
			case "unstaged":
				gitTestWrite(t, root, "outside.txt", "dirty change")
			case "rename-into-scope":
				gitTestRun(t, root, "mv", "outside.txt", "allowed/moved.txt")
				wantPaths = []string{"allowed/moved.txt", "outside.txt"}
			case "untracked":
				gitTestWrite(t, root, "untracked.txt", "new")
				wantPaths, wantViolations = []string{"untracked.txt"}, []string{"untracked.txt"}
			case "unsafe":
				// A trailing dot is creatable on the host but rejected by portable
				// spec.ValidPath; skip only if the host cannot represent it.
				path := filepath.Join(root, "unsafe.")
				if err := os.WriteFile(path, []byte("unsafe"), 0o600); err != nil {
					t.Skipf("host cannot create unsafe path: %v", err)
				}
				wantPaths, wantViolations = []string{"unsafe."}, nil
			}
			paths, violations, err := VerifyWorktreeScope(context.Background(), root, def, "ORC-002", base)
			if kind == "unsafe" && !reflect.DeepEqual(paths, wantPaths) {
				t.Skip("host normalized unsafe filename")
			}
			if !reflect.DeepEqual(paths, wantPaths) || !reflect.DeepEqual(violations, wantViolations) || (err == nil) != (kind == "allowed") {
				t.Fatalf("scope = %q, %q, %v; want %q, %q", paths, violations, err, wantPaths, wantViolations)
			}
		})
	}
	t.Run("sorted union and validation", func(t *testing.T) {
		root, base := gitTestRepo(t)
		gitTestWrite(t, root, "outside.txt", "staged")
		gitTestRun(t, root, "add", "outside.txt")
		gitTestWrite(t, root, "outside.txt", "unstaged")
		gitTestWrite(t, root, "allowed/z.txt", "new")
		paths, violations, err := VerifyWorktreeScope(context.Background(), root, def, "ORC-002", base)
		if err == nil || !reflect.DeepEqual(paths, []string{"allowed/z.txt", "outside.txt"}) || !reflect.DeepEqual(violations, []string{"outside.txt"}) {
			t.Fatalf("union = %q %q %v", paths, violations, err)
		}
		if _, _, err := VerifyWorktreeScope(context.Background(), root, def, "unknown", base); err == nil {
			t.Fatal("accepted unknown task")
		}
		if _, _, err := VerifyWorktreeScope(context.Background(), root, def, "ORC-002", "--bad"); err == nil {
			t.Fatal("accepted unsafe base")
		}
	})
}

func TestCommitWorktreeChangesPreservedThroughCherryPick(t *testing.T) {
	for _, kind := range []string{"two commits", "commit plus dirty", "single clean commit", "dirty only"} {
		t.Run(kind, func(t *testing.T) {
			root, base := gitTestRepo(t)
			wt := gitTestWorktree(t, root, base)
			gitTestWrite(t, wt, "allowed/first.txt", "first change\n")
			workerHead := ""
			if kind != "dirty only" {
				workerHead = gitTestCommit(t, wt, "first worker commit")
			}
			if kind != "single clean commit" {
				gitTestWrite(t, wt, "allowed/second.txt", "second change\n")
				if kind == "two commits" {
					gitTestCommit(t, wt, "second worker commit")
				} else {
					gitTestRun(t, wt, "add", "allowed/second.txt")
					gitTestWrite(t, wt, "allowed/base.txt", "dirty base\n")
					gitTestWrite(t, wt, "allowed/untracked.txt", "untracked change\n")
				}
			}
			commit, err := CommitWorktreeChanges(context.Background(), wt, base, "squashed task")
			if err != nil {
				t.Fatal(err)
			}
			if parents := gitTestRun(t, wt, "rev-list", "--parents", "-n", "1", commit); parents != commit+" "+base {
				t.Fatalf("parents = %s", parents)
			}
			if count := gitTestRun(t, wt, "rev-list", "--count", base+"..HEAD"); count != "1" {
				t.Fatalf("commit count = %s", count)
			}
			if kind == "single clean commit" && commit != workerHead {
				t.Fatal("single clean commit was unnecessarily replaced")
			}
			if err := VerifyWorktreeUnchanged(context.Background(), wt, commit); err != nil {
				t.Fatal(err)
			}
			// Integrate onto a different descendant to exercise a real cherry-pick.
			gitTestWrite(t, root, "controller.txt", "controller change\n")
			gitTestCommit(t, root, "controller advance")
			integrated, err := CherryPickCommit(context.Background(), root, commit)
			if err != nil || integrated != gitTestRun(t, root, "rev-parse", "HEAD") {
				t.Fatalf("CherryPickCommit = %q, %v", integrated, err)
			}
			if diff := gitTestRun(t, root, "diff", "--name-only", commit, "HEAD", "--", "allowed"); diff != "" {
				t.Fatalf("task changes lost during integration: %s", diff)
			}
			if got := gitTestRun(t, root, "show", "HEAD:allowed/first.txt"); got != "first change" {
				t.Fatalf("first commit lost: %s", got)
			}
			if kind != "single clean commit" && gitTestRun(t, root, "show", "HEAD:allowed/second.txt") != "second change" {
				t.Fatal("second change lost")
			}
			if kind == "commit plus dirty" || kind == "dirty only" {
				if gitTestRun(t, root, "show", "HEAD:allowed/base.txt") != "dirty base" || gitTestRun(t, root, "show", "HEAD:allowed/untracked.txt") != "untracked change" {
					t.Fatal("dirty or untracked change lost")
				}
			}
		})
	}
}

func TestCommitWorktreeChangesNoChangesAndNonAncestor(t *testing.T) {
	root, base := gitTestRepo(t)
	ctx := context.Background()
	if commit, err := CommitWorktreeChanges(ctx, root, base, "no changes"); !errors.Is(err, ErrNoChanges) || commit != "" {
		t.Fatalf("no changes = %q, %v", commit, err)
	}
	gitTestWrite(t, root, "allowed/new.txt", "next")
	next := gitTestCommit(t, root, "next")
	gitTestRun(t, root, "reset", "--hard", base)
	gitTestWrite(t, root, "allowed/other.txt", "branch")
	before := gitTestCommit(t, root, "other branch")
	if ok, err := IsAncestor(ctx, root, next, "HEAD"); err != nil || ok {
		t.Fatalf("IsAncestor = %v, %v", ok, err)
	}
	if _, err := CommitWorktreeChanges(ctx, root, next, "reject"); err == nil {
		t.Fatal("accepted non-ancestor base")
	}
	if gitTestRun(t, root, "rev-parse", "HEAD") != before {
		t.Fatal("non-ancestor rejection moved HEAD")
	}
	if _, err := IsAncestor(ctx, root, strings.Repeat("f", 40), "HEAD"); err == nil {
		t.Fatal("missing ancestor was treated as false")
	}
}

func TestCommitWorktreeChangesRejectsMultipleParents(t *testing.T) {
	root, initial := gitTestRepo(t)
	gitTestWrite(t, root, "allowed/baseline.txt", "baseline advance")
	base := gitTestCommit(t, root, "advance baseline")
	gitTestWrite(t, root, "allowed/task.txt", "task delta")
	gitTestRun(t, root, "add", "-A")
	tree := gitTestRun(t, root, "write-tree")
	// A merge can add just one commit to base..HEAD while still having two
	// parents. Counting commits alone does not establish a single-parent delta.
	merge := gitTestRun(t, root, "-c", "commit.gpgsign=false", "commit-tree", tree, "-p", base, "-p", initial, "-m", "worker merge")
	gitTestRun(t, root, "reset", "--hard", merge)
	if got := gitTestRun(t, root, "rev-list", "--count", base+"..HEAD"); got != "1" {
		t.Fatalf("test fixture added %s commits", got)
	}
	if _, err := CommitWorktreeChanges(context.Background(), root, base, "reject merge"); err == nil {
		t.Fatal("accepted multi-parent task commit")
	}
	if err := VerifyWorktreeUnchanged(context.Background(), root, merge); err != nil {
		t.Fatalf("rejection modified worktree: %v", err)
	}
}

func TestCherryPickConflictAbortsCleanly(t *testing.T) {
	root, base := gitTestRepo(t)
	wt := gitTestWorktree(t, root, base)
	gitTestWrite(t, wt, "allowed/base.txt", "worker version\n")
	commit := gitTestCommit(t, wt, "worker change")
	gitTestWrite(t, root, "allowed/base.txt", "controller version\n")
	before := gitTestCommit(t, root, "controller change")
	if _, err := CherryPickCommit(context.Background(), root, commit); !errors.Is(err, ErrCherryPickConflict) {
		t.Fatalf("CherryPickCommit = %v", err)
	}
	if err := VerifyWorktreeUnchanged(context.Background(), root, before); err != nil {
		t.Fatalf("conflict left dirty checkout: %v", err)
	}
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", "CHERRY_PICK_HEAD")
	cmd.Dir = root
	if err := cmd.Run(); err == nil {
		t.Fatal("cherry-pick is still in progress")
	}
	if got := gitTestRun(t, root, "show", "HEAD:allowed/base.txt"); got != "controller version" {
		t.Fatalf("conflict changed original content: %s", got)
	}
}

func TestWorktreeIdentityFallback(t *testing.T) {
	root, base := gitTestRepo(t)
	gitTestRun(t, root, "config", "--unset", "user.name")
	gitTestRun(t, root, "config", "--unset", "user.email")
	wt := gitTestWorktree(t, root, base)
	gitTestWrite(t, wt, "allowed/fallback.txt", "fallback")
	commit, err := CommitWorktreeChanges(context.Background(), wt, base, "fallback identity")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitTestRun(t, wt, "show", "-s", "--format=%cn <%ce>", commit); got != "my-bilibili-orchestrator <orchestrator@local.invalid>" {
		t.Fatalf("fallback identity = %s", got)
	}
	if _, err := CherryPickCommit(context.Background(), root, commit); err != nil {
		t.Fatal(err)
	}
	// The fallback must be command-local and must preserve a configured half.
	gitTestRun(t, root, "config", "user.name", "Configured Name")
	gitTestRun(t, root, "reset", "--hard", base)
	gitTestWrite(t, root, "allowed/fallback2.txt", "fallback")
	commit, err = CommitWorktreeChanges(context.Background(), root, base, "partial identity")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitTestRun(t, root, "show", "-s", "--format=%cn <%ce>", commit); got != "Configured Name <orchestrator@local.invalid>" {
		t.Fatalf("partially configured identity = %s", got)
	}
	if raw, err := gitOutput(context.Background(), root, "config", "--get", "user.email"); err == nil || len(raw) != 0 {
		t.Fatal("fallback persisted user.email")
	}
}

func TestWorktreeResetAndUnchanged(t *testing.T) {
	root, base := gitTestRepo(t)
	ctx := context.Background()
	if err := VerifyWorktreeUnchanged(ctx, root, base); err != nil {
		t.Fatal(err)
	}
	gitTestWrite(t, root, "allowed/base.txt", "mutated")
	if err := VerifyWorktreeUnchanged(ctx, root, base); err == nil {
		t.Fatal("accepted mutated file")
	}
	if err := ResetCheckoutHard(ctx, root, base); err != nil {
		t.Fatal(err)
	}
	gitTestWrite(t, root, "untracked.txt", "new")
	if err := VerifyWorktreeUnchanged(ctx, root, base); err == nil {
		t.Fatal("accepted untracked file")
	}
	if err := ResetCheckoutHard(ctx, root, base); err == nil {
		t.Fatal("reset claimed clean while untracked file remains")
	}
	if err := os.Remove(filepath.Join(root, "untracked.txt")); err != nil {
		t.Fatal(err)
	}
	gitTestWrite(t, root, "allowed/new.txt", "new commit")
	gitTestCommit(t, root, "move HEAD")
	if err := VerifyWorktreeUnchanged(ctx, root, base); err == nil {
		t.Fatal("accepted moved HEAD")
	}
	if err := ResetCheckoutHard(ctx, root, base); err != nil {
		t.Fatal(err)
	}
	if head, err := EnsureCleanRepo(ctx, root); err != nil || head != base {
		t.Fatalf("reset result = %s, %v", head, err)
	}
}
