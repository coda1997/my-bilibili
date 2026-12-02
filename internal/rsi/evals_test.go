package rsi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"my-bilibili/internal/runlog"
)

func evalTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}
func evalTestJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func evalTestWrite(t *testing.T, root, path string, data []byte) string {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return filename
}
func evalTestSuite() EvalSuite {
	return EvalSuite{SchemaVersion: 1, SuiteID: "test-suite", Cases: []EvalCase{{ID: "C1", Title: "TCB", Category: "tcb-guard", Kind: "tcb_promotion_guard", Weight: 2, Required: true}}}
}
func evalTestReport() EvalReport {
	report := EvalReport{SchemaVersion: 1, SuiteID: "test-suite", SuiteSHA256: strings.Repeat("b", 64), SourceCommit: strings.Repeat("a", 40), DurationMS: 3, Results: []EvalCaseResult{
		{ID: "C1", Title: "One", Category: "tcb-guard", Kind: "tcb_promotion_guard", Weight: 2, Required: true, Passed: true, DurationMS: 1},
		{ID: "C2", Title: "Two", Category: "r8-reflection", Kind: "r8_reflection_guard", Weight: 3, Passed: true, DurationMS: 2},
	}}
	evalTestSummarize(&report)
	return report
}
func evalTestSummarize(report *EvalReport) {
	report.TotalCases = len(report.Results)
	report.PassedCases, report.Score, report.MaxScore = 0, 0, 0
	report.AllRequiredPassed = true
	for _, r := range report.Results {
		report.MaxScore += r.Weight
		if r.Passed {
			report.PassedCases++
			report.Score += r.Weight
		} else if r.Required {
			report.AllRequiredPassed = false
		}
	}
	report.PassRate = 0
	if report.TotalCases > 0 {
		report.PassRate = float64(report.PassedCases) / float64(report.TotalCases)
	}
}
func TestLoadEvalSuiteRealManifest(t *testing.T) {
	root := evalTestRoot(t)
	suite, digest, err := LoadEvalSuite(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if suite.SchemaVersion != 1 || suite.SuiteID != "my-bilibili-workflow-evals-v1" || len(suite.Cases) != 6 {
		t.Fatalf("suite: %+v", suite)
	}
	kinds := []string{"workflow_integrity", "write_scope_guard", "r4_convergence_guard", "dag_orchestration_guard", "r8_reflection_guard", "tcb_promotion_guard"}
	categories := []string{"workflow-integrity", "write-scope", "r4-convergence", "dag-orchestration", "r8-reflection", "tcb-guard"}
	for i, c := range suite.Cases {
		if c.ID != "EVAL-00"+string(rune('1'+i)) || c.Kind != kinds[i] || c.Category != categories[i] || c.Weight != 1 || !c.Required {
			t.Fatalf("case %d: %+v", i, c)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, DefaultEvalSuitePath))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data)
	if digest != hex.EncodeToString(want[:]) {
		t.Fatalf("digest %q", digest)
	}
	assertJSONKeys(t, suite, "schema_version", "suite_id", "cases")
	assertJSONKeys(t, suite.Cases[0], "id", "title", "category", "kind", "weight", "required")
}
func TestLoadEvalSuiteRejectsInvalidJSONAndMetadata(t *testing.T) {
	mutations := map[string]func(*EvalSuite){
		"schema":          func(s *EvalSuite) { s.SchemaVersion = 2 },
		"empty-suite-id":  func(s *EvalSuite) { s.SuiteID = " \t" },
		"empty-id":        func(s *EvalSuite) { s.Cases[0].ID = " " },
		"empty-title":     func(s *EvalSuite) { s.Cases[0].Title = "\n" },
		"unknown-kind":    func(s *EvalSuite) { s.Cases[0].Kind = "shell_command" },
		"duplicate-id":    func(s *EvalSuite) { s.Cases = append(s.Cases, s.Cases[0]) },
		"zero-weight":     func(s *EvalSuite) { s.Cases[0].Weight = 0 },
		"negative-weight": func(s *EvalSuite) { s.Cases[0].Weight = -1 },
		"empty-cases":     func(s *EvalSuite) { s.Cases = []EvalCase{} },
		"overflow-weight": func(s *EvalSuite) {
			s.Cases[0].Weight = math.MaxInt
			other := s.Cases[0]
			other.ID = "C2"
			s.Cases = append(s.Cases, other)
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			suite := evalTestSuite()
			mutate(&suite)
			root := t.TempDir()
			evalTestWrite(t, root, DefaultEvalSuitePath, evalTestJSON(t, suite))
			if got, hash, err := LoadEvalSuite(root, ""); err == nil || hash != "" || !reflect.DeepEqual(got, EvalSuite{}) {
				t.Fatalf("accepted: %+v %s %v", got, hash, err)
			}
		})
	}
	valid := evalTestJSON(t, evalTestSuite())
	for name, data := range map[string][]byte{
		"unknown-field":        append([]byte(`{"command":"unsafe",`), valid[1:]...),
		"nested-unknown-field": bytes.Replace(valid, []byte(`"id":"C1"`), []byte(`"id":"C1","command":"unsafe"`), 1),
		"trailing-object":      append(append([]byte{}, valid...), []byte(" {}")...),
		"trailing-token":       append(append([]byte{}, valid...), []byte(" true")...),
		"malformed-trailing":   append(append([]byte{}, valid...), []byte(" !")...),
		"null":                 []byte("null"), "array": []byte("[]"), "empty": nil,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			evalTestWrite(t, root, DefaultEvalSuitePath, data)
			if _, _, err := LoadEvalSuite(root, ""); err == nil {
				t.Fatal("accepted invalid JSON")
			}
		})
	}
	for _, path := range evalUnsafePaths() {
		t.Run("path-"+path, func(t *testing.T) {
			if _, _, err := LoadEvalSuite(t.TempDir(), path); path != "" && err == nil {
				t.Fatal("accepted unsafe suite path")
			}
		})
	}
}
func TestLoadEvalSuiteFileGuards(t *testing.T) {
	for _, kind := range []string{"directory", "oversize", "symlink-file", "symlink-parent", "non-directory-parent", "missing"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := DefaultEvalSuitePath
			switch kind {
			case "directory":
				if err := os.MkdirAll(filepath.Join(root, path), 0o700); err != nil {
					t.Fatal(err)
				}
			case "oversize":
				evalTestWrite(t, root, path, bytes.Repeat([]byte(" "), MaxEvalFileBytes+1))
			case "symlink-file":
				target := evalTestWrite(t, root, "target.json", evalTestJSON(t, evalTestSuite()))
				if err := os.MkdirAll(filepath.Join(root, "evals"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(root, path)); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "symlink-parent":
				target := t.TempDir()
				evalTestWrite(t, target, "suite.json", evalTestJSON(t, evalTestSuite()))
				if err := os.Symlink(target, filepath.Join(root, "evals")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "non-directory-parent":
				evalTestWrite(t, root, "evals", []byte("not a directory"))
			}
			if _, _, err := LoadEvalSuite(root, path); err == nil {
				t.Fatal("accepted invalid file")
			}
		})
	}
	t.Run("exact-limit", func(t *testing.T) {
		root := t.TempDir()
		data := evalTestJSON(t, evalTestSuite())
		data = append(data, bytes.Repeat([]byte(" "), MaxEvalFileBytes-len(data))...)
		evalTestWrite(t, root, DefaultEvalSuitePath, data)
		if _, _, err := LoadEvalSuite(root, ""); err != nil {
			t.Fatal(err)
		}
	})
}
func TestRunEvalSuite(t *testing.T) {
	source := runlog.Source{Commit: "eb00335959e2778c5ee5b0e6760a9799d0d5132c", Dirty: true}
	report, err := RunEvalSuite(context.Background(), evalTestRoot(t), "", source)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range report.Results {
		if !r.Passed || r.Error != "" {
			t.Errorf("%s failed: %s", r.ID, r.Error)
		}
	}
	if !report.AllRequiredPassed || report.TotalCases != 6 || report.PassedCases != 6 || report.Score != 6 || report.MaxScore != 6 || report.PassRate != 1 || report.SourceCommit != source.Commit || !report.SourceDirty {
		t.Fatalf("report: %+v", report)
	}
	if err := ValidateEvalReport(report); err != nil {
		t.Fatal(err)
	}
	assertJSONKeys(t, report, "schema_version", "suite_id", "suite_sha256", "source_commit", "source_dirty", "passed_cases", "total_cases", "score", "max_score", "pass_rate", "all_required_passed", "duration_ms", "results")
	assertJSONKeys(t, report.Results[0], "id", "title", "category", "kind", "weight", "required", "passed", "duration_ms")
}
func TestRunEvalSuiteSourceCancellationAndFailedCases(t *testing.T) {
	root := t.TempDir()
	suite := evalTestSuite()
	suite.Cases = append([]EvalCase{{ID: "failure", Title: "missing workflow", Kind: "workflow_integrity", Weight: 1, Required: true}}, suite.Cases...)
	evalTestWrite(t, root, DefaultEvalSuitePath, evalTestJSON(t, suite))
	for _, source := range []runlog.Source{{}, {Commit: "unborn"}, {Commit: strings.Repeat("A", 40)}, {Commit: strings.Repeat("a", 39)}, {Commit: strings.Repeat("g", 64)}} {
		if _, err := RunEvalSuite(context.Background(), root, "", source); err == nil {
			t.Fatal("accepted invalid source")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunEvalSuite(ctx, root, "", runlog.Source{Commit: "unborn", Dirty: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	for _, source := range []runlog.Source{{Commit: "unborn", Dirty: true}, {Commit: strings.Repeat("a", 64)}} {
		report, err := RunEvalSuite(context.Background(), root, "", source)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Results) != 2 || report.Results[0].Passed || report.Results[0].Error == "" || !report.Results[1].Passed || report.Results[1].Error != "" || report.AllRequiredPassed || report.PassedCases != 1 || report.Score != 2 || report.MaxScore != 3 || report.PassRate != 0.5 {
			t.Fatalf("failed case report: %+v", report)
		}
		assertJSONKeys(t, report.Results[0], "id", "title", "category", "kind", "weight", "required", "passed", "duration_ms", "error")
	}
}
func TestLoadEvalReportRoundTripAndFileGuards(t *testing.T) {
	report := evalTestReport()
	root := t.TempDir()
	path := evalTestWrite(t, root, "report.json", evalTestJSON(t, report))
	got, err := LoadEvalReport(path)
	if err != nil || !reflect.DeepEqual(got, report) {
		t.Fatalf("roundtrip: %+v %v", got, err)
	}
	for _, bad := range []string{"", " ", filepath.Join(root, "missing"), root} {
		if _, err := LoadEvalReport(bad); err == nil {
			t.Fatalf("accepted path %q", bad)
		}
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(path, link); err == nil {
		if _, err := LoadEvalReport(link); err == nil {
			t.Fatal("accepted symlink")
		}
	} else {
		t.Logf("symlink unavailable: %v", err)
	}
	large := evalTestWrite(t, root, "large.json", bytes.Repeat([]byte(" "), MaxEvalFileBytes+1))
	if _, err := LoadEvalReport(large); err == nil {
		t.Fatal("accepted oversized report")
	}
	data := evalTestJSON(t, report)
	padded := append(append([]byte{}, data...), bytes.Repeat([]byte(" "), MaxEvalFileBytes-len(data))...)
	if _, err := LoadEvalReport(evalTestWrite(t, root, "limit.json", padded)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{
		"unknown":        append([]byte(`{"unknown":0,`), data[1:]...),
		"nested-unknown": bytes.Replace(data, []byte(`"id":"C1"`), []byte(`"id":"C1","unknown":0`), 1),
		"trailing":       append(append([]byte{}, data...), []byte(" {}")...), "trailing-token": append(append([]byte{}, data...), []byte(" false")...), "null": []byte("null"), "array": []byte("[]"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadEvalReport(evalTestWrite(t, t.TempDir(), "bad.json", bad)); err == nil {
				t.Fatal("accepted invalid JSON")
			}
		})
	}
}
func TestValidateEvalReportRejectsEveryTamperedInvariant(t *testing.T) {
	mutations := map[string]func(*EvalReport){
		"schema": func(r *EvalReport) { r.SchemaVersion = 2 }, "suite-id": func(r *EvalReport) { r.SuiteID = " " },
		"empty-hash": func(r *EvalReport) { r.SuiteSHA256 = "" }, "short-hash": func(r *EvalReport) { r.SuiteSHA256 = strings.Repeat("b", 63) }, "upper-hash": func(r *EvalReport) { r.SuiteSHA256 = strings.Repeat("B", 64) }, "nonhex-hash": func(r *EvalReport) { r.SuiteSHA256 = strings.Repeat("z", 64) },
		"source": func(r *EvalReport) { r.SourceCommit = "bad" }, "upper-source": func(r *EvalReport) { r.SourceCommit = strings.Repeat("A", 40) }, "unborn-clean": func(r *EvalReport) { r.SourceCommit = "unborn" },
		"duration": func(r *EvalReport) { r.DurationMS = -1 }, "case-duration": func(r *EvalReport) { r.Results[0].DurationMS = -1 },
		"empty-results": func(r *EvalReport) { r.Results = nil; evalTestSummarize(r) }, "total": func(r *EvalReport) { r.TotalCases++ },
		"duplicate-id": func(r *EvalReport) { r.Results[1].ID = r.Results[0].ID }, "empty-id": func(r *EvalReport) { r.Results[0].ID = " " }, "empty-title": func(r *EvalReport) { r.Results[0].Title = "" }, "unknown-kind": func(r *EvalReport) { r.Results[0].Kind = "shell" }, "weight-zero": func(r *EvalReport) { r.Results[0].Weight = 0 }, "weight-negative": func(r *EvalReport) { r.Results[0].Weight = -1 }, "weight-overflow": func(r *EvalReport) { r.Results[0].Weight = math.MaxInt },
		"passed-cases": func(r *EvalReport) { r.PassedCases-- }, "score": func(r *EvalReport) { r.Score-- }, "max-score": func(r *EvalReport) { r.MaxScore++ }, "required": func(r *EvalReport) { r.AllRequiredPassed = false }, "pass-rate": func(r *EvalReport) { r.PassRate = 0.7 },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			report := evalTestReport()
			mutate(&report)
			if err := ValidateEvalReport(report); err == nil {
				t.Fatalf("accepted tampered report: %+v", report)
			}
			if _, err := LoadEvalReport(evalTestWrite(t, t.TempDir(), "report.json", evalTestJSON(t, report))); err == nil {
				t.Fatal("loader accepted tampered report")
			}
			if _, err := CompareEvalReports(report, evalTestReport(), []string{"internal/catalog/x.go"}); err == nil {
				t.Fatal("comparator accepted invalid baseline")
			}
			if _, err := CompareEvalReports(evalTestReport(), report, []string{"internal/catalog/x.go"}); err == nil {
				t.Fatal("comparator accepted invalid candidate")
			}
		})
	}
	for _, rate := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		report := evalTestReport()
		report.PassRate = rate
		if err := ValidateEvalReport(report); err == nil {
			t.Fatal("accepted nonfinite rate")
		}
	}
}
func TestValidateEvalReportValidSourcesAndOptionalCases(t *testing.T) {
	for _, source := range []runlog.Source{{Commit: strings.Repeat("a", 40)}, {Commit: strings.Repeat("b", 64), Dirty: true}, {Commit: "unborn", Dirty: true}} {
		report := evalTestReport()
		report.SourceCommit, report.SourceDirty = source.Commit, source.Dirty
		report.Results[1].Passed = false
		report.Results[1].Error = "failed optional case"
		evalTestSummarize(&report)
		if !report.AllRequiredPassed || report.Score != 2 || report.MaxScore != 5 || report.PassRate != 0.5 {
			t.Fatal("bad fixture")
		}
		report.PassRate += 0.5e-9
		if err := ValidateEvalReport(report); err != nil {
			t.Fatal(err)
		}
		report.PassRate += 2e-9
		if err := ValidateEvalReport(report); err == nil {
			t.Fatal("accepted rate beyond tolerance")
		}
	}
}
func TestCompareEvalReportsDecisionsAndPrecedence(t *testing.T) {
	tests := []struct {
		name               string
		paths              []string
		change             func(*EvalReport, *EvalReport)
		decision           string
		policy, promotable bool
	}{
		{name: "mutable", paths: []string{"internal/catalog/x.go"}, decision: DecisionEligibleForReview, promotable: true},
		{name: "tcb", paths: []string{"EVALS/suite.json"}, decision: DecisionNeedsHumanPolicy, policy: true, promotable: true},
		{name: "unknown", decision: DecisionNeedsHumanPolicy, policy: true, promotable: true},
		{name: "explicit-empty", paths: []string{}, decision: DecisionNeedsHumanPolicy, policy: true, promotable: true},
		{name: "required-failure", paths: []string{"internal/catalog/x.go"}, change: func(b, c *EvalReport) { b.Results[0].Passed = false; c.Results[0].Passed = false }, decision: DecisionRejectRegression},
		{name: "optional-regression", paths: []string{"internal/catalog/x.go"}, change: func(_, c *EvalReport) { c.Results[1].Passed = false }, decision: DecisionRejectRegression},
		{name: "dirty-baseline", paths: []string{"internal/catalog/x.go"}, change: func(b, _ *EvalReport) { b.SourceDirty = true }, decision: DecisionRejectDirty},
		{name: "dirty-candidate", paths: []string{"internal/catalog/x.go"}, change: func(_, c *EvalReport) { c.SourceDirty = true }, decision: DecisionRejectDirty},
		{name: "regression-over-dirty", paths: []string{"AGENTS.md"}, change: func(b, c *EvalReport) { b.SourceDirty = true; c.SourceDirty = true; c.Results[1].Passed = false }, decision: DecisionRejectRegression, policy: true},
		{name: "dirty-over-policy", paths: []string{"AGENTS.md"}, change: func(b, _ *EvalReport) { b.SourceDirty = true }, decision: DecisionRejectDirty, policy: true},
		{name: "dirty-over-unknown", change: func(_, c *EvalReport) { c.SourceDirty = true }, decision: DecisionRejectDirty, policy: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			baseline, candidate := evalTestReport(), evalTestReport()
			candidate.SourceCommit = strings.Repeat("c", 40)
			if test.change != nil {
				test.change(&baseline, &candidate)
			}
			evalTestSummarize(&baseline)
			evalTestSummarize(&candidate)
			got, err := CompareEvalReports(baseline, candidate, test.paths)
			if err != nil {
				t.Fatal(err)
			}
			if got.Decision != test.decision || got.Promotable != test.promotable || got.RequiresHumanPolicyApproval != test.policy || got.AutonomousPromotionAllowed || got.Reason == "" || got.RegressedCases == nil || got.ImprovedCases == nil || got.BaselineCommit != baseline.SourceCommit || got.CandidateCommit != candidate.SourceCommit || got.SuiteSHA256 != baseline.SuiteSHA256 || got.SuiteID != baseline.SuiteID {
				t.Fatalf("comparison: %+v", got)
			}
			gate := PromotionGateMutableEligible
			if test.policy {
				gate = PromotionGateHumanPolicy
			}
			if got.PromotionGate != gate || got.Classification.PromotionGate != gate || got.Classification.RequiresHumanPolicyApproval != test.policy {
				t.Fatalf("classification: %+v", got)
			}
			if got.ScoreDelta != candidate.Score-baseline.Score || got.PassRateDelta != candidate.PassRate-baseline.PassRate {
				t.Fatalf("deltas: %+v", got)
			}
			assertJSONKeys(t, got, "suite_id", "suite_sha256", "baseline_commit", "candidate_commit", "score_delta", "pass_rate_delta", "regressed_cases", "improved_cases", "classification", "requires_human_policy_approval", "promotion_gate", "promotable", "autonomous_promotion_allowed", "decision", "reason")
		})
	}
}
func TestCompareEvalReportsRejectsSuiteAndCaseDrift(t *testing.T) {
	for name, mutate := range map[string]func(*EvalReport){
		"suite-id": func(r *EvalReport) { r.SuiteID = "other" }, "suite-sha": func(r *EvalReport) { r.SuiteSHA256 = strings.Repeat("d", 64) }, "case-id": func(r *EvalReport) { r.Results[0].ID = "other" }, "case-count": func(r *EvalReport) { r.Results = r.Results[:1] }, "weight": func(r *EvalReport) { r.Results[0].Weight++ }, "required": func(r *EvalReport) { r.Results[0].Required = false },
	} {
		t.Run(name, func(t *testing.T) {
			baseline, candidate := evalTestReport(), evalTestReport()
			mutate(&candidate)
			evalTestSummarize(&candidate)
			if _, err := CompareEvalReports(baseline, candidate, []string{"internal/catalog/x.go"}); err == nil {
				t.Fatal("accepted drift")
			}
		})
	}
	for _, path := range evalUnsafePaths() {
		if _, err := CompareEvalReports(evalTestReport(), evalTestReport(), []string{path}); err == nil {
			t.Fatalf("accepted unsafe path %q", path)
		}
	}
}
func TestCompareEvalReportsSortedCasesAndImprovement(t *testing.T) {
	baseline := evalTestReport()
	baseline.Results[0].Required = false
	baseline.Results[0].Passed = false
	baseline.Results[0].Error = "failed"
	candidate := evalTestReport()
	candidate.Results[0].Required = false
	evalTestSummarize(&baseline)
	evalTestSummarize(&candidate)
	got, err := CompareEvalReports(baseline, candidate, []string{"internal/catalog/x.go"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Decision != DecisionEligibleForReview || got.ScoreDelta != 2 || got.PassRateDelta != 0.5 || !reflect.DeepEqual(got.ImprovedCases, []string{"C1"}) {
		t.Fatalf("improvement: %+v", got)
	}
	// Reordered result lists compare by ID; regressions remain sorted even when
	// compensated by heavier improvements so aggregate score alone would pass.
	baseline.Results = append(baseline.Results, EvalCaseResult{ID: "C0", Title: "Zero", Kind: "tcb_promotion_guard", Weight: 1, Passed: true})
	baseline.Results = append(baseline.Results, EvalCaseResult{ID: "C9", Title: "Nine", Kind: "tcb_promotion_guard", Weight: 1, Passed: true})
	baseline.Results[1].Passed = false
	candidate = baseline
	candidate.Results = append([]EvalCaseResult{}, baseline.Results...)
	candidate.Results[0].Passed = true
	candidate.Results[1].Passed = true
	candidate.Results[2].Passed = false
	candidate.Results[3].Passed = false
	candidate.Results = []EvalCaseResult{candidate.Results[3], candidate.Results[1], candidate.Results[2], candidate.Results[0]}
	evalTestSummarize(&baseline)
	evalTestSummarize(&candidate)
	got, err = CompareEvalReports(baseline, candidate, []string{"internal/catalog/x.go"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Decision != DecisionRejectRegression || got.ScoreDelta <= 0 || !reflect.DeepEqual(got.RegressedCases, []string{"C0", "C9"}) || !reflect.DeepEqual(got.ImprovedCases, []string{"C1", "C2"}) {
		t.Fatalf("sorted comparison: %+v", got)
	}
}
func TestRunEvalSuiteGitEnvironmentSanitization(t *testing.T) {
	env := []string{"PATH=/test", "HOME=/home", "GIT_DIR=/host", "git_work_tree=/host", "GIT_INDEX_FILE=/host/index", "GIT_COMMON_DIR=/host/common", "GIT_OBJECT_DIRECTORY=/host/objects", "GIT_ALTERNATE_OBJECT_DIRECTORIES=/host/alternate", "GIT_CONFIG_GLOBAL=/host/config", "GIT_CONFIG_NOSYSTEM=0", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/host/hooks", "GIT_AUTHOR_NAME=host"}
	original := append([]string{}, env...)
	got := evalGitEnv(env)
	want := []string{"PATH=/test", "HOME=/home", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(env, original) {
		t.Fatalf("env: %v", got)
	}
	// Local hooks/signing settings are persisted for orchestrator's own helpers.
	root, _, err := evalTempRepo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	for key, want := range map[string]string{"core.hooksPath": filepath.Join(root, ".git", "eval-empty-hooks"), "commit.gpgsign": "false", "user.name": "eval", "user.email": "eval@local.invalid"} {
		got, err := evalGit(context.Background(), root, "config", "--local", "--get", key)
		if err != nil || got != want {
			t.Fatalf("%s=%q %v", key, got, err)
		}
	}
}

func TestRunEvalSuiteInheritedGitEnvironment(t *testing.T) {
	const marker = "MY_BILIBILI_TEST_EVAL_HOSTILE_ENV"
	if os.Getenv(marker) == "1" {
		before := os.Environ()
		report, err := RunEvalSuite(context.Background(), evalTestRoot(t), "", runlog.Source{Commit: strings.Repeat("a", 40)})
		if err != nil || !report.AllRequiredPassed || report.PassedCases != 6 {
			t.Fatalf("hostile environment suite: %+v, %v", report, err)
		}
		if !reflect.DeepEqual(before, os.Environ()) {
			t.Fatal("eval suite mutated process environment")
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	global := evalTestWrite(t, root, "gitconfig", []byte("[core]\n hooksPath = /missing-eval-hooks\n[commit]\n gpgsign = true\n"))
	cmd := exec.Command(executable, "-test.run=^TestRunEvalSuiteInheritedGitEnvironment$", "-test.count=1")
	cmd.Env = evalGitEnv(os.Environ())
	cmd.Env = append(cmd.Env, marker+"=1", "GIT_DIR="+filepath.Join(root, "host.git"), "GIT_WORK_TREE="+root,
		"GIT_INDEX_FILE="+filepath.Join(root, "index"), "GIT_COMMON_DIR="+root,
		"GIT_OBJECT_DIRECTORY="+root, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+root,
		"GIT_CONFIG_GLOBAL="+global, "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=core.hooksPath",
		"GIT_CONFIG_VALUE_0=/missing-injected-hooks", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated hostile environment test: %v\n%s", err, output)
	}
}
