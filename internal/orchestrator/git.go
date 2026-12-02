package orchestrator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"my-bilibili/internal/spec"
)

var (
	ErrNoChanges          = errors.New("worktree has no changes")
	ErrCherryPickConflict = errors.New("cherry-pick failed")
	gitCommitPattern      = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})$`)
	gitNamePattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

func ValidateWorktreeRoot(root, worktreeRoot string) (string, error) {
	if !spec.ValidPath(worktreeRoot) || (worktreeRoot != ".agent" && !strings.HasPrefix(worktreeRoot, ".agent/")) {
		return "", errors.New("worktree root must be a safe path under .agent")
	}
	for _, r := range worktreeRoot {
		if r > unicode.MaxASCII {
			return "", errors.New("worktree root must use ASCII")
		}
	}
	normalized := strings.ToLower(worktreeRoot)
	for _, reserved := range []string{".agent/runs", ".agent/orchestrator"} {
		if normalized == reserved || strings.HasPrefix(normalized, reserved+"/") {
			return "", errors.New("worktree root must not use controller run or state directories")
		}
	}
	return gitCheckedPath(root, worktreeRoot, true)
}

func ResolveWorktreePath(root, worktreeRoot, name string) (string, error) {
	if !gitNamePattern.MatchString(name) || !spec.ValidPath(name) {
		return "", fmt.Errorf("invalid worktree name %q", name)
	}
	base, err := ValidateWorktreeRoot(root, worktreeRoot)
	if err != nil {
		return "", err
	}
	// base may not exist yet, so resolve from the repository root again.
	path, err := gitCheckedPath(root, worktreeRoot+"/"+name, true)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("worktree must be strictly inside worktree root")
	}
	return path, nil
}

// gitCheckedPath resolves the trusted repository root, then rejects symlinks in
// every existing component below it. Missing descendants are allowed.
func gitCheckedPath(root, relative string, directory bool) (string, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	parts := strings.Split(relative, "/")
	path := resolved
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symlinks are not allowed: %s", path)
		}
		if (directory || i < len(parts)-1) && !info.IsDir() {
			return "", fmt.Errorf("not a directory: %s", path)
		}
	}
	return path, nil
}

func EnsureCleanRepo(ctx context.Context, root string) (string, error) {
	head, err := gitHead(ctx, root)
	if err != nil {
		return "", err
	}
	if err := gitRequireClean(ctx, root, "normal"); err != nil {
		return "", err
	}
	return head, nil
}

func CreateDetachedWorktree(ctx context.Context, root, worktreeRoot, name, commitSHA string) (string, error) {
	if !gitCommitPattern.MatchString(commitSHA) {
		return "", errors.New("invalid worktree commit SHA")
	}
	path, err := ResolveWorktreePath(root, worktreeRoot, name)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("worktree destination already exists or is inaccessible")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if _, err := ResolveWorktreePath(root, worktreeRoot, name); err != nil {
		return "", err
	}
	if _, err := gitOutput(ctx, root, "worktree", "add", "--detach", path, commitSHA); err != nil {
		return "", err
	}
	return path, nil
}

func RemoveWorktree(ctx context.Context, root, worktreeRoot, name string) error {
	path, err := ResolveWorktreePath(root, worktreeRoot, name)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		_, err = gitOutput(ctx, root, "worktree", "prune")
		return err
	} else if err != nil {
		return err
	}
	if _, err := gitOutput(ctx, root, "worktree", "remove", "--force", path); err != nil {
		return err
	}
	_, err = gitOutput(ctx, root, "worktree", "prune")
	return err
}

func VerifyWorktreeScope(ctx context.Context, wtPath string, def spec.Definition, taskID, baseSHA string) ([]string, []string, error) {
	paths, err := gitChangedPaths(ctx, wtPath, baseSHA)
	if err != nil {
		return nil, nil, err
	}
	violations, err := spec.CheckWriteScope(def, taskID, paths)
	return paths, violations, err
}

func gitChangedPaths(ctx context.Context, root, baseSHA string) ([]string, error) {
	if !gitCommitPattern.MatchString(baseSHA) {
		return nil, errors.New("invalid base commit SHA")
	}
	seen := make(map[string]bool)
	for _, args := range [][]string{
		{"diff", "--cached", "--name-only", "--no-renames", "-z", baseSHA, "--"},
		{"diff", "--name-only", "--no-renames", "-z", baseSHA, "--"},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		raw, err := gitOutput(ctx, root, args...)
		if err != nil {
			return nil, err
		}
		for _, entry := range bytes.Split(raw, []byte{0}) {
			if len(entry) > 0 {
				seen[string(entry)] = true
			}
		}
	}
	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

func IsAncestor(ctx context.Context, root, ancestorSHA, descendantRev string) (bool, error) {
	if !gitCommitPattern.MatchString(ancestorSHA) || descendantRev == "" || strings.HasPrefix(descendantRev, "-") {
		return false, errors.New("invalid ancestry revision")
	}
	for _, r := range descendantRev {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false, errors.New("invalid ancestry revision")
		}
	}
	_, err := gitOutput(ctx, root, "merge-base", "--is-ancestor", ancestorSHA, descendantRev)
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
		return false, nil
	}
	return false, err
}

func CommitWorktreeChanges(ctx context.Context, wtPath, baseSHA, message string) (string, error) {
	ancestor, err := IsAncestor(ctx, wtPath, baseSHA, "HEAD")
	if err != nil {
		return "", err
	}
	if !ancestor {
		return "", errors.New("worktree HEAD does not descend from base commit")
	}
	paths, err := gitChangedPaths(ctx, wtPath, baseSHA)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrNoChanges
	}
	count, err := gitCommitCount(ctx, wtPath, baseSHA)
	if err != nil {
		return "", err
	}
	status, err := gitOutput(ctx, wtPath, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return "", err
	}
	if count == 1 && len(status) == 0 {
		return gitSingleParentHead(ctx, wtPath, baseSHA)
	}
	identity, err := gitIdentityArgs(ctx, wtPath)
	if err != nil {
		return "", err
	}
	if _, err := gitOutput(ctx, wtPath, "reset", "--soft", baseSHA); err != nil {
		return "", err
	}
	if _, err := gitOutput(ctx, wtPath, "add", "-A"); err != nil {
		return "", err
	}
	args := append(identity, "commit", "-m", message)
	if _, err := gitOutput(ctx, wtPath, args...); err != nil {
		return "", err
	}
	count, err = gitCommitCount(ctx, wtPath, baseSHA)
	if err != nil {
		return "", err
	}
	if count != 1 {
		return "", fmt.Errorf("expected one task commit, got %d", count)
	}
	return gitSingleParentHead(ctx, wtPath, baseSHA)
}

func gitCommitCount(ctx context.Context, root, baseSHA string) (int, error) {
	raw, err := gitOutput(ctx, root, "rev-list", "--count", baseSHA+"..HEAD")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}

func gitSingleParentHead(ctx context.Context, root, baseSHA string) (string, error) {
	raw, err := gitOutput(ctx, root, "rev-list", "--parents", "-n", "1", "HEAD")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 || !strings.EqualFold(fields[1], baseSHA) {
		return "", errors.New("task commit must have exactly the base commit as parent")
	}
	return fields[0], nil
}

func CherryPickCommit(ctx context.Context, root, commitSHA string) (string, error) {
	if !gitCommitPattern.MatchString(commitSHA) {
		return "", errors.New("invalid cherry-pick commit SHA")
	}
	args, err := gitIdentityArgs(ctx, root)
	if err != nil {
		return "", err
	}
	if _, err := gitOutput(ctx, root, append(args, "cherry-pick", commitSHA)...); err != nil {
		// Cleanup must still run if the original command's context was canceled.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if _, progressErr := gitOutput(cleanup, root, "rev-parse", "--verify", "--quiet", "CHERRY_PICK_HEAD"); progressErr == nil {
			_, abortErr := gitOutput(cleanup, root, "cherry-pick", "--abort")
			err = errors.Join(err, abortErr)
		}
		return "", fmt.Errorf("%w: %w", ErrCherryPickConflict, err)
	}
	return gitHead(ctx, root)
}

func ResetCheckoutHard(ctx context.Context, root, targetSHA string) error {
	if !gitCommitPattern.MatchString(targetSHA) {
		return errors.New("invalid reset commit SHA")
	}
	if _, err := gitOutput(ctx, root, "reset", "--hard", targetSHA); err != nil {
		return err
	}
	return VerifyWorktreeUnchanged(ctx, root, targetSHA)
}

func VerifyWorktreeUnchanged(ctx context.Context, wtPath, expectedHeadSHA string) error {
	if !gitCommitPattern.MatchString(expectedHeadSHA) {
		return errors.New("invalid expected commit SHA")
	}
	head, err := gitHead(ctx, wtPath)
	if err != nil {
		return err
	}
	if !strings.EqualFold(head, expectedHeadSHA) {
		return errors.New("worktree HEAD changed")
	}
	return gitRequireClean(ctx, wtPath, "all")
}

func gitRequireClean(ctx context.Context, root, untracked string) error {
	raw, err := gitOutput(ctx, root, "status", "--porcelain=v1", "--untracked-files="+untracked)
	if err != nil {
		return err
	}
	if len(raw) != 0 {
		return errors.New("repository has uncommitted changes")
	}
	return nil
}

func gitHead(ctx context.Context, root string) (string, error) {
	raw, err := gitOutput(ctx, root, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	head := strings.TrimSpace(string(raw))
	if !gitCommitPattern.MatchString(head) {
		return "", errors.New("invalid HEAD commit SHA")
	}
	return head, nil
}

func gitIdentityArgs(ctx context.Context, root string) ([]string, error) {
	args := []string{"-c", "commit.gpgsign=false"}
	for _, config := range []struct{ key, fallback string }{
		{"user.name", "my-bilibili-orchestrator"}, {"user.email", "orchestrator@local.invalid"},
	} {
		raw, err := gitOutput(ctx, root, "config", "--get", config.key)
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || ctx.Err() != nil {
				return nil, err
			}
		}
		if strings.TrimSpace(string(raw)) == "" {
			args = append(args, "-c", config.key+"="+config.fallback)
		}
	}
	return args, nil
}

func gitOutput(ctx context.Context, root string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), errors.Join(err, ctx.Err()))
	}
	return raw, nil
}
