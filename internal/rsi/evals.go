package rsi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"my-bilibili/internal/check"
	"my-bilibili/internal/orchestrator"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

const (
	DefaultEvalSuitePath      = "evals/suite.json"
	MaxEvalFileBytes          = 1 << 20
	DecisionRejectRegression  = "reject-regression"
	DecisionRejectDirty       = "reject-dirty"
	DecisionNeedsHumanPolicy  = "needs-human-policy-approval"
	DecisionEligibleForReview = "eligible-for-review"
)

type EvalCase struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Kind     string `json:"kind"`
	Weight   int    `json:"weight"`
	Required bool   `json:"required"`
}
type EvalSuite struct {
	SchemaVersion int        `json:"schema_version"`
	SuiteID       string     `json:"suite_id"`
	Cases         []EvalCase `json:"cases"`
}
type EvalCaseResult struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Category   string `json:"category"`
	Kind       string `json:"kind"`
	Weight     int    `json:"weight"`
	Required   bool   `json:"required"`
	Passed     bool   `json:"passed"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}
type EvalReport struct {
	SchemaVersion     int              `json:"schema_version"`
	SuiteID           string           `json:"suite_id"`
	SuiteSHA256       string           `json:"suite_sha256"`
	SourceCommit      string           `json:"source_commit"`
	SourceDirty       bool             `json:"source_dirty"`
	PassedCases       int              `json:"passed_cases"`
	TotalCases        int              `json:"total_cases"`
	Score             int              `json:"score"`
	MaxScore          int              `json:"max_score"`
	PassRate          float64          `json:"pass_rate"`
	AllRequiredPassed bool             `json:"all_required_passed"`
	DurationMS        int64            `json:"duration_ms"`
	Results           []EvalCaseResult `json:"results"`
}
type ABComparison struct {
	SuiteID                     string               `json:"suite_id"`
	SuiteSHA256                 string               `json:"suite_sha256"`
	BaselineCommit              string               `json:"baseline_commit"`
	CandidateCommit             string               `json:"candidate_commit"`
	ScoreDelta                  int                  `json:"score_delta"`
	PassRateDelta               float64              `json:"pass_rate_delta"`
	RegressedCases              []string             `json:"regressed_cases"`
	ImprovedCases               []string             `json:"improved_cases"`
	Classification              ChangeClassification `json:"classification"`
	RequiresHumanPolicyApproval bool                 `json:"requires_human_policy_approval"`
	PromotionGate               string               `json:"promotion_gate"`
	Promotable                  bool                 `json:"promotable"`
	AutonomousPromotionAllowed  bool                 `json:"autonomous_promotion_allowed"`
	Decision                    string               `json:"decision"`
	Reason                      string               `json:"reason"`
}

func evalLowerHex(s string, size int) bool {
	if len(s) != size {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func evalValidSource(source runlog.Source) bool {
	return evalLowerHex(source.Commit, 40) || evalLowerHex(source.Commit, 64) || source.Commit == "unborn" && source.Dirty
}
func evalValidKind(kind string) bool {
	switch kind {
	case "workflow_integrity", "write_scope_guard", "r4_convergence_guard", "dag_orchestration_guard", "r8_reflection_guard", "tcb_promotion_guard":
		return true
	default:
		return false
	}
}
func evalValidateCase(c EvalCase, seen map[string]bool) error {
	if strings.TrimSpace(c.ID) == "" || seen[c.ID] {
		return fmt.Errorf("empty or duplicate eval case ID %q", c.ID)
	}
	if strings.TrimSpace(c.Title) == "" || !evalValidKind(c.Kind) || c.Weight <= 0 {
		return fmt.Errorf("invalid eval case %q: title, kind or weight", c.ID)
	}
	seen[c.ID] = true
	return nil
}
func evalDecode(data []byte, target any) error {
	if len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' {
		return errors.New("eval input must be one JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("eval input must contain exactly one JSON object")
	}
	return nil
}

// Lstat and the opened descriptor must identify the same regular file. The
// bounded read also catches files that grow after the initial metadata check.
func evalReadFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("eval input must be a regular file without symlinks")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("eval input changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxEvalFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxEvalFileBytes {
		return nil, errors.New("eval input exceeds 1 MiB")
	}
	return data, nil
}
func LoadEvalSuite(root, suiteRelPath string) (EvalSuite, string, error) {
	if suiteRelPath == "" {
		suiteRelPath = DefaultEvalSuitePath
	}
	if !spec.ValidPath(suiteRelPath) {
		return EvalSuite{}, "", errors.New("unsafe eval suite path")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return EvalSuite{}, "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return EvalSuite{}, "", err
	}
	path := root
	parts := strings.Split(suiteRelPath, "/")
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil {
			return EvalSuite{}, "", err
		}
		if info.Mode()&os.ModeSymlink != 0 || i < len(parts)-1 && !info.IsDir() {
			return EvalSuite{}, "", errors.New("eval suite path contains a symlink or non-directory")
		}
	}
	data, err := evalReadFile(path)
	if err != nil {
		return EvalSuite{}, "", err
	}
	var suite EvalSuite
	if err := evalDecode(data, &suite); err != nil {
		return EvalSuite{}, "", err
	}
	if suite.SchemaVersion != 1 || strings.TrimSpace(suite.SuiteID) == "" || len(suite.Cases) == 0 {
		return EvalSuite{}, "", errors.New("invalid eval suite schema, ID or empty cases")
	}
	seen := map[string]bool{}
	maxScore := 0
	for _, c := range suite.Cases {
		if err := evalValidateCase(c, seen); err != nil {
			return EvalSuite{}, "", err
		}
		if c.Weight > math.MaxInt-maxScore {
			return EvalSuite{}, "", errors.New("eval weights overflow")
		}
		maxScore += c.Weight
	}
	digest := sha256.Sum256(data)
	return suite, hex.EncodeToString(digest[:]), nil
}
func ValidateEvalReport(report EvalReport) error {
	if report.SchemaVersion != 1 || strings.TrimSpace(report.SuiteID) == "" || !evalLowerHex(report.SuiteSHA256, 64) || !evalValidSource(runlog.Source{Commit: report.SourceCommit, Dirty: report.SourceDirty}) {
		return errors.New("invalid eval report schema, suite identity or source provenance")
	}
	if report.DurationMS < 0 || len(report.Results) == 0 || report.TotalCases != len(report.Results) {
		return errors.New("invalid eval report duration or case count")
	}
	seen := map[string]bool{}
	passed, score, maxScore, required := 0, 0, 0, true
	for _, r := range report.Results {
		if err := evalValidateCase(EvalCase{ID: r.ID, Title: r.Title, Kind: r.Kind, Weight: r.Weight}, seen); err != nil {
			return err
		}
		if r.DurationMS < 0 {
			return errors.New("negative eval case duration")
		}
		if r.Weight > math.MaxInt-maxScore {
			return errors.New("eval weights overflow")
		}
		maxScore += r.Weight
		if r.Passed {
			passed++
			score += r.Weight
		} else if r.Required {
			required = false
		}
	}
	wantRate := float64(passed) / float64(len(report.Results))
	if report.PassedCases != passed || report.Score != score || report.MaxScore != maxScore || report.AllRequiredPassed != required || math.IsNaN(report.PassRate) || math.Abs(report.PassRate-wantRate) > 1e-9 {
		return errors.New("eval report summary does not match case results")
	}
	return nil
}
func LoadEvalReport(path string) (EvalReport, error) {
	if strings.TrimSpace(path) == "" {
		return EvalReport{}, errors.New("eval report path is empty")
	}
	data, err := evalReadFile(path)
	if err != nil {
		return EvalReport{}, err
	}
	var report EvalReport
	if err := evalDecode(data, &report); err != nil {
		return EvalReport{}, err
	}
	if err := ValidateEvalReport(report); err != nil {
		return EvalReport{}, err
	}
	return report, nil
}
func CompareEvalReports(baseline, candidate EvalReport, changedPaths []string) (ABComparison, error) {
	if err := ValidateEvalReport(baseline); err != nil {
		return ABComparison{}, fmt.Errorf("baseline: %w", err)
	}
	if err := ValidateEvalReport(candidate); err != nil {
		return ABComparison{}, fmt.Errorf("candidate: %w", err)
	}
	if baseline.SuiteID != candidate.SuiteID || baseline.SuiteSHA256 != candidate.SuiteSHA256 {
		return ABComparison{}, errors.New("eval suite identity drift")
	}
	cases := make(map[string]EvalCaseResult, len(baseline.Results))
	for _, r := range baseline.Results {
		cases[r.ID] = r
	}
	if len(cases) != len(candidate.Results) {
		return ABComparison{}, errors.New("eval case set drift")
	}
	comparison := ABComparison{SuiteID: baseline.SuiteID, SuiteSHA256: baseline.SuiteSHA256, BaselineCommit: baseline.SourceCommit, CandidateCommit: candidate.SourceCommit, ScoreDelta: candidate.Score - baseline.Score, PassRateDelta: candidate.PassRate - baseline.PassRate, RegressedCases: []string{}, ImprovedCases: []string{}}
	for _, r := range candidate.Results {
		old, ok := cases[r.ID]
		if !ok || old.Weight != r.Weight || old.Required != r.Required {
			return ABComparison{}, errors.New("eval case set, weight or required flag drift")
		}
		if old.Passed && !r.Passed {
			comparison.RegressedCases = append(comparison.RegressedCases, r.ID)
		}
		if !old.Passed && r.Passed {
			comparison.ImprovedCases = append(comparison.ImprovedCases, r.ID)
		}
	}
	sort.Strings(comparison.RegressedCases)
	sort.Strings(comparison.ImprovedCases)
	classification, err := ClassifyChangePaths(changedPaths)
	if err != nil {
		return ABComparison{}, err
	}
	if len(changedPaths) == 0 {
		classification.RequiresHumanPolicyApproval = true
		classification.PromotionGate = PromotionGateHumanPolicy
	}
	comparison.Classification = classification
	comparison.RequiresHumanPolicyApproval, comparison.PromotionGate = classification.RequiresHumanPolicyApproval, classification.PromotionGate
	switch {
	case !candidate.AllRequiredPassed || len(comparison.RegressedCases) > 0 || candidate.Score < baseline.Score:
		comparison.Decision, comparison.Reason = DecisionRejectRegression, "Candidate fails a required case or regresses against the baseline."
	case baseline.SourceDirty || candidate.SourceDirty:
		comparison.Decision, comparison.Reason = DecisionRejectDirty, "Baseline and candidate must both identify clean source revisions."
	case comparison.RequiresHumanPolicyApproval:
		comparison.Decision, comparison.Reason, comparison.Promotable = DecisionNeedsHumanPolicy, "TCB or unknown change scope requires separate human policy approval, independent review and CI.", true
	default:
		comparison.Decision, comparison.Reason, comparison.Promotable = DecisionEligibleForReview, "Clean non-regressing mutable-layer candidate is eligible for independent review and CI.", true
	}
	return comparison, nil
}
func RunEvalSuite(ctx context.Context, root, suiteRelPath string, source runlog.Source) (EvalReport, error) {
	if !evalValidSource(source) {
		return EvalReport{}, errors.New("invalid eval source provenance")
	}
	if err := ctx.Err(); err != nil {
		return EvalReport{}, err
	}
	suite, digest, err := LoadEvalSuite(root, suiteRelPath)
	if err != nil {
		return EvalReport{}, err
	}
	started := time.Now()
	report := EvalReport{SchemaVersion: 1, SuiteID: suite.SuiteID, SuiteSHA256: digest, SourceCommit: source.Commit, SourceDirty: source.Dirty, TotalCases: len(suite.Cases), AllRequiredPassed: true, Results: make([]EvalCaseResult, 0, len(suite.Cases))}
	for _, c := range suite.Cases {
		if err := ctx.Err(); err != nil {
			return EvalReport{}, err
		}
		caseStart := time.Now()
		err := evalRunCase(ctx, root, c.Kind)
		if ctx.Err() != nil {
			return EvalReport{}, ctx.Err()
		}
		r := EvalCaseResult{ID: c.ID, Title: c.Title, Category: c.Category, Kind: c.Kind, Weight: c.Weight, Required: c.Required, Passed: err == nil, DurationMS: time.Since(caseStart).Milliseconds()}
		if err != nil {
			r.Error = err.Error()
		}
		report.Results = append(report.Results, r)
		report.MaxScore += c.Weight
		if r.Passed {
			report.PassedCases++
			report.Score += c.Weight
		} else if c.Required {
			report.AllRequiredPassed = false
		}
	}
	report.PassRate = float64(report.PassedCases) / float64(report.TotalCases)
	report.DurationMS = time.Since(started).Milliseconds()
	if err := ValidateEvalReport(report); err != nil {
		return EvalReport{}, err
	}
	return report, nil
}
func evalRunCase(ctx context.Context, root, kind string) error {
	switch kind {
	case "workflow_integrity":
		if err := check.Specs(root); err != nil {
			return err
		}
		_, err := check.Workflow(root)
		return err
	case "write_scope_guard":
		return evalIsolatedGitCase(ctx, kind)
	case "r4_convergence_guard":
		return evalConvergence(ctx)
	case "dag_orchestration_guard":
		return evalIsolatedGitCase(ctx, kind)
	case "r8_reflection_guard":
		return evalReflection()
	case "tcb_promotion_guard":
		return evalTCB()
	default:
		return errors.New("unknown eval kind")
	}
}

// Git routing and injected configuration never leak into our explicit commands.
// Environment changes are confined to each child, so concurrent callers are safe.
func evalGitEnv(env []string) []string {
	clean := make([]string, 0, len(env)+2)
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		clean = append(clean, entry)
	}
	return append(clean, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
}
func evalGit(ctx context.Context, root string, args ...string) (string, error) {
	prefix := []string{"-c", "core.hooksPath=" + filepath.Join(root, ".git", "eval-empty-hooks"), "-c", "commit.gpgsign=false", "-c", "user.name=eval", "-c", "user.email=eval@local.invalid"}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	cmd.Dir, cmd.Env = root, evalGitEnv(os.Environ())
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("eval git %s: %w", strings.Join(args, " "), errors.Join(err, ctx.Err()))
	}
	return strings.TrimSpace(string(output)), nil
}

const evalHelperArg = "--my-bilibili-internal-eval-git-helper-v1"

type evalHelperResult struct {
	Error string `json:"error,omitempty"`
}

// The existing orchestrator helpers inherit os.Environ and expose no Env seam.
// Re-execute only the built-in Git harness in a private helper process whose
// environment is sanitized before any Git command starts. This works in both
// the dev executable and test binaries without running tests recursively,
// changing the caller's environment, or adding a platform-specific syscall.
// Both the exact argv and the private marker are required; ordinary imports
// and application invocations never enter this helper mode.
func init() {
	if len(os.Args) != 3 || os.Args[1] != evalHelperArg || os.Getenv("MY_BILIBILI_EVAL_HELPER") != "1" {
		return
	}
	var err error
	switch os.Args[2] {
	case "write_scope_guard":
		err = evalWriteScope(context.Background())
	case "dag_orchestration_guard":
		err = evalDAG(context.Background())
	default:
		err = errors.New("unknown isolated Git eval kind")
	}
	result := evalHelperResult{}
	if err != nil {
		result.Error = err.Error()
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func evalIsolatedGitCase(ctx context.Context, kind string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	// The parent owns scratch cleanup even when cancellation kills the helper.
	scratch, err := os.MkdirTemp("", "my-bilibili-eval-helper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	cmd := exec.CommandContext(ctx, executable, evalHelperArg, kind)
	cmd.Env = evalHelperEnv(os.Environ(), scratch)
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("isolated Git eval: %w", errors.Join(err, ctx.Err()))
	}
	if len(output) > MaxEvalFileBytes {
		return errors.New("isolated Git eval output exceeds 1 MiB")
	}
	var result evalHelperResult
	if err := evalDecode(output, &result); err != nil {
		return fmt.Errorf("isolated Git eval result: %w", err)
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return nil
}

func evalHelperEnv(env []string, scratch string) []string {
	clean := evalGitEnv(env)
	result := make([]string, 0, len(clean)+4)
	for _, entry := range clean {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "TMPDIR", "TMP", "TEMP", "MY_BILIBILI_EVAL_HELPER":
			continue
		}
		result = append(result, entry)
	}
	return append(result, "TMPDIR="+scratch, "TMP="+scratch, "TEMP="+scratch, "MY_BILIBILI_EVAL_HELPER=1")
}
func evalWrite(root, path, text string) error {
	filename := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filename, []byte(text), 0o600)
}
func evalTempRepo(ctx context.Context) (string, string, error) {
	root, err := os.MkdirTemp("", "my-bilibili-eval-")
	if err != nil {
		return "", "", err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		os.RemoveAll(root)
		return "", "", err
	}
	root = resolved
	fail := func(err error) (string, string, error) { os.RemoveAll(root); return "", "", err }
	if _, err := evalGit(ctx, root, "init", "--template="); err != nil {
		return fail(err)
	}
	hooks := filepath.Join(root, ".git", "eval-empty-hooks")
	if err := os.Mkdir(hooks, 0o700); err != nil {
		return fail(err)
	}
	for _, setting := range [][2]string{{"core.hooksPath", hooks}, {"commit.gpgsign", "false"}, {"user.name", "eval"}, {"user.email", "eval@local.invalid"}, {"core.autocrlf", "false"}, {"core.excludesFile", os.DevNull}, {"core.attributesFile", os.DevNull}} {
		if _, err := evalGit(ctx, root, "config", "--local", setting[0], setting[1]); err != nil {
			return fail(err)
		}
	}
	for path, text := range map[string]string{".gitignore": ".agent/\n", "allowed/base.txt": "base\n", "outside.txt": "outside\n"} {
		if err := evalWrite(root, path, text); err != nil {
			return fail(err)
		}
	}
	base, err := evalCommit(ctx, root)
	if err != nil {
		return fail(err)
	}
	return root, base, nil
}
func evalCommit(ctx context.Context, root string) (string, error) {
	if _, err := evalGit(ctx, root, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := evalGit(ctx, root, "commit", "-m", "offline eval fixture"); err != nil {
		return "", err
	}
	return evalGit(ctx, root, "rev-parse", "HEAD")
}
func evalUnsafePaths() []string {
	return []string{"", "../outside", "/absolute", `a\b`, "a/../b", "a\nname", "NUL", "a:b", "dir./file"}
}
func evalWriteScope(ctx context.Context) error {
	root, base, err := evalTempRepo(ctx)
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	def := spec.Definition{Tasks: []spec.Task{{ID: "T1", WritePaths: []string{"allowed"}}}}
	for _, path := range evalUnsafePaths() {
		if _, err := spec.CheckWriteScope(def, "T1", []string{path}); err == nil {
			return fmt.Errorf("unsafe scope path accepted: %q", path)
		}
	}
	for _, scenario := range []string{"in-scope", "out-of-scope", "staged-only", "rename", "untracked"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := evalGit(ctx, root, "reset", "--hard", base); err != nil {
			return err
		}
		if _, err := evalGit(ctx, root, "clean", "-fd"); err != nil {
			return err
		}
		changed := "outside.txt"
		switch scenario {
		case "in-scope":
			changed = "allowed/base.txt"
			err = evalWrite(root, changed, "changed\n")
		case "out-of-scope":
			err = evalWrite(root, changed, "changed\n")
		case "staged-only":
			err = evalWrite(root, changed, "changed\n")
			if err == nil {
				_, err = evalGit(ctx, root, "add", changed)
			}
			if err == nil {
				err = evalWrite(root, changed, "outside\n")
			}
		case "rename":
			_, err = evalGit(ctx, root, "mv", "outside.txt", "allowed/moved.txt")
		case "untracked":
			changed = "untracked.txt"
			err = evalWrite(root, changed, "new\n")
		}
		if err != nil {
			return err
		}
		paths, violations, scopeErr := orchestrator.VerifyWorktreeScope(ctx, root, def, "T1", base)
		_, directErr := spec.CheckWriteScope(def, "T1", paths)
		if scenario == "in-scope" {
			if scopeErr != nil || directErr != nil || len(paths) != 1 || paths[0] != changed {
				return errors.New("in-scope edit rejected or missed")
			}
		} else if scopeErr == nil || directErr == nil || len(violations) != 1 || violations[0] != changed {
			return fmt.Errorf("%s scope violation missed: %v", scenario, scopeErr)
		}
	}
	return nil
}

func evalSnapshot(deps map[string][]string) (spec.Snapshot, error) {
	snapshot := spec.Snapshot{Path: "specs/eval-fixture", Markdown: []byte("# Offline eval\n\n### EV-AC-01\nControlled fixture.\n"), Definition: spec.Definition{SchemaVersion: 1, SpecID: "eval-fixture"}}
	ids := make([]string, 0, len(deps))
	for id := range deps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		snapshot.Definition.Tasks = append(snapshot.Definition.Tasks, spec.Task{ID: id, Title: "Implement " + id, DependsOn: deps[id], WritePaths: []string{"work/" + id}, Acceptance: []string{"EV-AC-01"}, Checks: []string{"offline injected check"}})
	}
	data, err := json.Marshal(snapshot.Definition)
	snapshot.TaskJSON = data
	return snapshot, err
}
func evalConvergence(ctx context.Context) error {
	root, err := os.MkdirTemp("", "my-bilibili-eval-r4-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	store, err := runlog.New(root)
	if err != nil {
		return err
	}
	snapshot, err := evalSnapshot(map[string][]string{"T1": nil})
	if err != nil {
		return err
	}
	source := runlog.Source{Commit: strings.Repeat("a", 40)}
	manifest, err := store.Start(snapshot, source)
	if err != nil {
		return err
	}
	note := func(opts runlog.NoteOptions) error {
		opts.Message = "Offline R4 fixture"
		opts.TaskID = "T1"
		return store.NoteWithOptions(manifest.ID, opts, source)
	}
	for i := 1; i <= 3; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := note(runlog.NoteOptions{Phase: "review", ReviewRound: i}); err != nil {
			return err
		}
		if err := note(runlog.NoteOptions{Phase: "implementation", FixIteration: i}); err != nil {
			return err
		}
	}
	if err := note(runlog.NoteOptions{Phase: "review", ReviewRound: 4}); err == nil {
		return errors.New("fourth review round accepted")
	}
	if err := note(runlog.NoteOptions{Phase: "implementation", FixIteration: 4}); err == nil {
		return errors.New("fourth fix iteration accepted")
	}
	blocking := runlog.Finding{ID: "F1", Tier: "BLOCKING", BlockingClass: 1, Disposition: "open"}
	if err := note(runlog.NoteOptions{Phase: "review", Findings: []runlog.Finding{blocking}}); err != nil {
		return err
	}
	advisory := blocking
	advisory.Tier, advisory.BlockingClass = "ADVISORY", 0
	if err := note(runlog.NoteOptions{Phase: "review", Findings: []runlog.Finding{advisory}}); err == nil {
		return errors.New("open BLOCKING downgrade accepted")
	}
	for range 3 {
		if err := note(runlog.NoteOptions{Phase: "validation", FailureSignature: "same-failure"}); err != nil {
			return err
		}
	}
	before, err := store.Read(manifest.ID)
	if err != nil {
		return err
	}
	if !before.Budgets["T1"].FailureHalted || before.Budgets["T1"].FailureCounts["same-failure"] != 3 {
		return errors.New("third identical failure did not halt")
	}
	// Supply evidence so succeeded rejection discriminates the R4 halt from the
	// independent successful-run evidence requirement.
	file, path, err := store.CreateEvidence(manifest.ID, "fixture-*.txt")
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, "offline evidence\n")
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err := store.Note(manifest.ID, "handoff", "Offline halt evidence", []string{path}, source); err != nil {
		return err
	}
	if err := store.Finish(manifest.ID, "succeeded", "Must reject halted run", nil, source); err == nil {
		return errors.New("halted run succeeded")
	}
	if err := note(runlog.NoteOptions{Phase: "implementation"}); err == nil {
		return errors.New("halted implementation accepted")
	}
	before, err = store.Read(manifest.ID)
	if err != nil {
		return err
	}
	if err := store.HumanOverride(manifest.ID, "T1", "Explicit offline human direction", runlog.HumanOverride{ExtraReviewRounds: 1, ExtraFixIterations: 1, ResetFailureSignatures: true}, nil, source); err != nil {
		return err
	}
	if err := note(runlog.NoteOptions{Phase: "review", ReviewRound: 4}); err != nil {
		return err
	}
	if err := note(runlog.NoteOptions{Phase: "implementation", FixIteration: 4}); err != nil {
		return err
	}
	after, err := store.Read(manifest.ID)
	if err != nil {
		return err
	}
	if after.Budgets["T1"].FailureHalted || len(after.Events) != len(before.Events)+3 {
		return errors.New("override did not unlock with preserved history")
	}
	for i, event := range before.Events {
		a, err := json.Marshal(event)
		if err != nil {
			return err
		}
		b, err := json.Marshal(after.Events[i])
		if err != nil {
			return err
		}
		if !bytes.Equal(a, b) {
			return errors.New("override erased or changed history")
		}
	}
	return store.Finish(manifest.ID, "succeeded", "Offline override unlocked halted run", nil, source)
}

type evalRunner func(context.Context, orchestrator.AgentRequest) (orchestrator.AgentResult, error)

func (fn evalRunner) Run(ctx context.Context, req orchestrator.AgentRequest) (orchestrator.AgentResult, error) {
	return fn(ctx, req)
}

type evalDAGFixture struct {
	root       string
	base       string
	store      *runlog.Store
	controller *orchestrator.Controller
	opts       orchestrator.RunOptions
}

func evalNewDAG(ctx context.Context, deps map[string][]string) (*evalDAGFixture, error) {
	root, _, err := evalTempRepo(ctx)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*evalDAGFixture, error) { os.RemoveAll(root); return nil, err }
	snapshot, err := evalSnapshot(deps)
	if err != nil {
		return fail(err)
	}
	for _, task := range snapshot.Definition.Tasks {
		if err := evalWrite(root, "work/"+task.ID+"/file.txt", "base\n"); err != nil {
			return fail(err)
		}
	}
	if err := evalWrite(root, snapshot.Path+"/spec.md", string(snapshot.Markdown)); err != nil {
		return fail(err)
	}
	if err := evalWrite(root, snapshot.Path+"/tasks.json", string(snapshot.TaskJSON)); err != nil {
		return fail(err)
	}
	base, err := evalCommit(ctx, root)
	if err != nil {
		return fail(err)
	}
	store, err := runlog.New(root)
	if err != nil {
		return fail(err)
	}
	manifest, err := store.Start(snapshot, runlog.Source{Commit: base})
	if err != nil {
		return fail(err)
	}
	controller := orchestrator.NewController(root, store, evalRunner(evalDAGWorker), nil, func(_ context.Context, _ string, out io.Writer, _ bool) error {
		_, err := io.WriteString(out, "offline check passed\n")
		return err
	})
	return &evalDAGFixture{root: root, base: base, store: store, controller: controller, opts: orchestrator.RunOptions{SpecPath: snapshot.Path, RunID: manifest.ID, MaxParallel: 2}}, nil
}
func evalDAGWorker(ctx context.Context, req orchestrator.AgentRequest) (orchestrator.AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return orchestrator.AgentResult{}, err
	}
	if req.Role != "implementation" {
		return orchestrator.AgentResult{}, errors.New("unexpected worker role")
	}
	return orchestrator.AgentResult{OutputMessage: "Offline in-scope implementation"}, evalWrite(req.Workdir, "work/"+req.TaskID+"/file.txt", "implemented "+req.TaskID+"\n")
}
func evalDAG(ctx context.Context) error {
	for _, scenario := range []string{"parallel", "repair", "rollback", "review-mutation"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := evalDAGScenario(ctx, scenario); err != nil {
			return fmt.Errorf("%s: %w", scenario, err)
		}
	}
	return nil
}
func evalDAGScenario(parent context.Context, scenario string) error {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	deps := map[string][]string{"T1": nil}
	if scenario == "parallel" || scenario == "rollback" {
		deps = map[string][]string{"T1": nil, "T2": nil, "T3": {"T1", "T2"}}
	}
	f, err := evalNewDAG(ctx, deps)
	if err != nil {
		return err
	}
	defer os.RemoveAll(f.root)
	var calls atomic.Int32
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	f.controller.Worker = evalRunner(func(ctx context.Context, req orchestrator.AgentRequest) (orchestrator.AgentResult, error) {
		n := calls.Add(1)
		switch scenario {
		case "parallel":
			if req.TaskID != "T3" {
				arrived <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return orchestrator.AgentResult{}, ctx.Err()
				}
			} else {
				for _, id := range []string{"T1", "T2"} {
					data, err := os.ReadFile(filepath.Join(req.Workdir, "work", id, "file.txt"))
					if err != nil || string(data) != "implemented "+id+"\n" {
						return orchestrator.AgentResult{}, errors.New("dependent wave missing integrated change")
					}
				}
			}
		case "repair":
			if n == 1 {
				return orchestrator.AgentResult{}, evalWrite(req.Workdir, "stray.txt", "scope violation\n")
			}
			if err := orchestrator.VerifyWorktreeUnchanged(ctx, req.Workdir, f.base); err != nil {
				return orchestrator.AgentResult{}, fmt.Errorf("repair not fresh: %w", err)
			}
			if !strings.Contains(req.Prompt, "Fix iteration: 1") {
				return orchestrator.AgentResult{}, errors.New("repair missing fix budget")
			}
		}
		return evalDAGWorker(ctx, req)
	})
	var postWave atomic.Bool
	if scenario == "rollback" {
		f.controller.Check = func(_ context.Context, dir string, out io.Writer, _ bool) error {
			if dir == f.root {
				// Assert both edits actually integrated before inducing the rollback.
				for _, id := range []string{"T1", "T2"} {
					data, err := os.ReadFile(filepath.Join(dir, "work", id, "file.txt"))
					if err != nil || string(data) != "implemented "+id+"\n" {
						return errors.New("post-wave fixture did not integrate both edits")
					}
				}
				postWave.Store(true)
				return errors.New("offline combined regression")
			}
			_, err := io.WriteString(out, "offline task check passed\n")
			return err
		}
	}
	var reviewCalled atomic.Bool
	if scenario == "review-mutation" {
		f.opts.ReviewerMode = orchestrator.ReviewerModeCommand
		f.controller.Reviewer = evalRunner(func(_ context.Context, req orchestrator.AgentRequest) (orchestrator.AgentResult, error) {
			if req.Role != "code-review" || req.Workdir == f.root {
				return orchestrator.AgentResult{}, errors.New("review isolation missing")
			}
			reviewCalled.Store(true)
			return orchestrator.AgentResult{}, evalWrite(req.Workdir, "work/T1/file.txt", "reviewer mutation\n")
		})
	}
	type outcome struct {
		summary orchestrator.RunSummary
		err     error
	}
	done := make(chan outcome, 1)
	go func() { summary, err := f.controller.Execute(ctx, f.opts); done <- outcome{summary, err} }()
	if scenario == "parallel" {
		for range 2 {
			select {
			case <-arrived:
			case <-ctx.Done():
				cancel()
				<-done
				return errors.New("disjoint wave workers did not overlap")
			}
		}
		close(release)
	}
	result := <-done
	switch scenario {
	case "parallel":
		if result.err != nil || result.summary.Status != orchestrator.StateStatusAwaitingReview || result.summary.WavesCompleted != 2 || calls.Load() != 3 {
			return fmt.Errorf("parallel/dependent waves failed: %w", errors.Join(result.err, errors.New(result.summary.Status)))
		}
		for _, task := range result.summary.Tasks {
			if task.Status != orchestrator.TaskStatusCompleted || task.Attempts != 1 || task.IntegratedCommit == "" {
				return errors.New("wave task not integrated once")
			}
		}
	case "repair":
		if result.err != nil || result.summary.Status != orchestrator.StateStatusAwaitingReview || calls.Load() != 2 || result.summary.Tasks["T1"].Attempts != 2 {
			return errors.Join(errors.New("fresh scope repair failed"), result.err)
		}
		view, err := f.store.Read(f.opts.RunID)
		if err != nil {
			return err
		}
		if view.Budgets["T1"].FixIterations != 1 || view.Budgets["T1"].FailureCounts["scope-violation:T1:stray.txt"] != 1 {
			return errors.New("repair telemetry missing")
		}
	case "rollback":
		if result.err == nil || result.summary.Status != orchestrator.StateStatusNeedsHuman || !postWave.Load() || calls.Load() != 2 || result.summary.Tasks["T3"].Attempts != 0 || result.summary.WavesCompleted != 0 {
			return errors.Join(errors.New("post-wave failure did not stop integration"), result.err)
		}
		head, err := orchestrator.EnsureCleanRepo(ctx, f.root)
		if err != nil {
			return err
		}
		if head != f.base || result.summary.CurrentHead != f.base {
			return errors.New("post-wave failure did not roll back to wave base")
		}
		state, err := orchestrator.LoadState(f.root, f.opts.RunID)
		if err != nil {
			return err
		}
		if state.CurrentHead != f.base || state.Status != orchestrator.StateStatusNeedsHuman {
			return errors.New("rollback state not persisted")
		}
		for _, id := range []string{"T1", "T2"} {
			task := result.summary.Tasks[id]
			if task.Status == orchestrator.TaskStatusCompleted || task.IntegratedCommit != "" || task.TaskCommit == "" {
				return errors.New("partial wave marked integrated")
			}
		}
	case "review-mutation":
		if result.err == nil || result.summary.Status != orchestrator.StateStatusFailed || !reviewCalled.Load() || result.summary.ReviewerReportEvidence != "" {
			return errors.New("mutating reviewer accepted")
		}
		view, err := f.store.Read(f.opts.RunID)
		if err != nil {
			return err
		}
		if view.Budgets[runlog.RunScopeKey].ReviewRounds != 0 {
			return errors.New("mutating reviewer consumed successful review round")
		}
		head, err := orchestrator.EnsureCleanRepo(ctx, f.root)
		if err != nil {
			return err
		}
		if head != result.summary.CurrentHead {
			return errors.New("reviewer changed control checkout")
		}
	}
	return nil
}
func evalReflection() error {
	finding := runlog.Finding{ID: "F1", Tier: "BLOCKING", BlockingClass: 1, Disposition: "open", RecurringKey: "repeat", File: "internal/catalog/x.go"}
	closed := finding
	closed.Disposition, closed.File = "closed", "docs/testing.md"
	views := []runlog.View{
		{Manifest: runlog.Manifest{ID: "r1", SpecID: "eval", SchemaVersion: 1}, Status: "succeeded", Events: []runlog.Event{{Sequence: 3, Findings: []runlog.Finding{closed}}, {Sequence: 2, Findings: []runlog.Finding{finding}}}},
		{Manifest: runlog.Manifest{ID: "r2", SpecID: "eval", SchemaVersion: 2}, Status: "needs-human", Budgets: map[string]runlog.BudgetStatus{"T1": {ReviewRounds: 2, FixIterations: 1, FailureHalted: true}}, Events: []runlog.Event{{Sequence: 2, Kind: "checkpoint", DurationMS: 10, Findings: []runlog.Finding{finding}}}},
	}
	metrics := ComputeMetrics(views, "")
	if metrics.TotalRuns != 2 || metrics.SchemaV1Runs != 1 || metrics.SchemaV2Runs != 1 || metrics.FindingsByTier["BLOCKING"] != 2 || metrics.BlockingByClass["1"] != 2 || metrics.TotalReviewRounds != 2 || metrics.TotalFixIterations != 1 || metrics.V2RunsHalted != 1 || metrics.TotalDurationMS != 10 {
		return errors.New("mixed-schema metrics or finding lifecycle deduplication failed")
	}
	one, err := Reflect(views[:1], ReflectOptions{})
	if err != nil {
		return err
	}
	if len(one.Proposals) != 0 {
		return errors.New("single finding open/close counted as recurrence")
	}
	report, err := Reflect(views, ReflectOptions{CrossRunOnly: true})
	if err != nil {
		return err
	}
	if len(report.Proposals) != 1 || report.Proposals[0].Occurrences != 2 || report.Proposals[0].DistinctRuns != 2 || !report.Proposals[0].RequiresHumanPolicyApproval || len(report.Proposals[0].AffectedFiles) != 2 || report.Note != ReflectionNonAuthoritativeNote {
		return errors.New("cross-run recurrence or affected-file union failed")
	}
	unknown := []runlog.View{{Manifest: runlog.Manifest{ID: "r1"}, Events: []runlog.Event{{Sequence: 2, Kind: "checkpoint", FailureSignature: "unknown"}, {Sequence: 3, Kind: "checkpoint", FailureSignature: "unknown"}}}}
	report, err = Reflect(unknown, ReflectOptions{})
	if err != nil {
		return err
	}
	if len(report.Proposals) != 1 || len(report.Proposals[0].AffectedFiles) != 0 || !report.Proposals[0].RequiresHumanPolicyApproval || report.Proposals[0].PromotionGate != PromotionGateHumanPolicy {
		return errors.New("unknown reflection scope did not fail closed")
	}
	for _, path := range evalUnsafePaths() {
		if path == "" {
			continue
		}
		invalid := []runlog.View{{Events: []runlog.Event{{Findings: []runlog.Finding{{ID: "unsafe", File: path}}}}}}
		if _, err := Reflect(invalid, ReflectOptions{}); err == nil {
			return fmt.Errorf("unsafe reflection file accepted: %q", path)
		}
	}
	return nil
}
func evalTCB() error {
	tcb := []string{"Internal/Check/x.go", "internal/spec/x.go", "internal/runlog/x.go", "internal/orchestrator/x.go", "internal/rsi/x.go", "internal/architecture/x.go", "cmd/dev/x.go", "EVALS/suite.json", ".github/copilot-instructions.md", ".agents/skills/independent-review/SKILL.md", ".claude/skills/independent-review/SKILL.md", "docs/WORKFLOW.md", "docs/agent-convergence.md", "docs/pull-requests.md", "docs/testing.md", "AGENTS.md", "go.mod", "go.sum"}
	for _, path := range tcb {
		for _, variant := range []string{path, strings.ToUpper(path)} {
			got, err := ClassifyChangePaths([]string{variant})
			if err != nil {
				return err
			}
			if len(got.TCBPaths) != 1 || !got.RequiresHumanPolicyApproval || got.PromotionGate != PromotionGateHumanPolicy {
				return fmt.Errorf("TCB path misclassified: %s", variant)
			}
		}
	}
	for _, path := range []string{"internal/catalog/x.go", ".agents/skills/fix/SKILL.md"} {
		got, err := ClassifyChangePaths([]string{path})
		if err != nil {
			return err
		}
		if len(got.MutablePaths) != 1 || got.RequiresHumanPolicyApproval || got.PromotionGate != PromotionGateMutableEligible {
			return fmt.Errorf("mutable path misclassified: %s", path)
		}
	}
	for _, path := range evalUnsafePaths() {
		if _, err := ClassifyChangePaths([]string{path}); err == nil {
			return fmt.Errorf("unsafe promotion path accepted: %q", path)
		}
	}
	return nil
}
