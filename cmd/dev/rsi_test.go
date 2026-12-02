package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"my-bilibili/internal/rsi"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

func rsiCLI(t *testing.T, root string, args ...string) ([]byte, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := execute(context.Background(), root, args, &out, &errOut)
	return out.Bytes(), err
}

func rsiCLIJSON(t *testing.T, data []byte, value any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		t.Fatalf("decode CLI JSON: %v\n%s", err, data)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("extra CLI output: %v\n%s", err, data)
	}
}

func rsiCLIWrite(t *testing.T, path string, value any) {
	t.Helper()
	var out bytes.Buffer
	if err := printJSON(&out, value); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rsiCLIStart(t *testing.T, store *runlog.Store, specID string) runlog.Manifest {
	t.Helper()
	definition := spec.Definition{SchemaVersion: 1, SpecID: specID, Tasks: []spec.Task{{
		ID: "T1", Title: "Offline fixture", WritePaths: []string{"internal/catalog"},
		Acceptance: []string{"TEST-AC-01"}, Checks: []string{"go test ./..."},
	}}}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := store.Start(spec.Snapshot{
		Path: "specs/" + specID, Markdown: []byte("### TEST-AC-01\nObservable fixture outcome.\n"),
		Definition: definition, TaskJSON: data,
	}, runlog.Source{Commit: strings.Repeat("a", 40)})
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestMetricsCLI(t *testing.T) {
	root := testRepository(t)
	store, err := runlog.New(root)
	if err != nil {
		t.Fatal(err)
	}
	legacy := rsiCLIStart(t, store, "legacy")
	legacy.SchemaVersion = 1
	rsiCLIWrite(t, filepath.Join(root, ".agent", "runs", legacy.ID, "manifest.json"), legacy)
	if err := store.Note(legacy.ID, "implementation", "Legacy note", nil, legacy.Source); err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(legacy.ID, "failed", "Legacy failure", nil, legacy.Source); err != nil {
		t.Fatal(err)
	}
	current := rsiCLIStart(t, store, "current")
	for _, opts := range []runlog.NoteOptions{
		{Phase: "review", Message: "Open", TaskID: "T1", ReviewRound: 1, DurationMS: 7,
			Findings: []runlog.Finding{{ID: "F1", Tier: "BLOCKING", BlockingClass: 4}}},
		{Phase: "validation", Message: "Fix", TaskID: "T1", FixIteration: 1, DurationMS: 11, FailureSignature: "test:failure"},
		{Phase: "review", Message: "Close", TaskID: "T1", ReviewRound: 2, DurationMS: 13,
			Findings: []runlog.Finding{{ID: "F1", Tier: "BLOCKING", BlockingClass: 4, Disposition: "closed"}}},
	} {
		if err := store.NoteWithOptions(current.ID, opts, current.Source); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.HumanOverride(current.ID, "T1", "Explicit fixture direction", runlog.HumanOverride{ExtraFixIterations: 1}, nil, current.Source); err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(current.ID, "needs-human", "Independent review pending", nil, current.Source); err != nil {
		t.Fatal(err)
	}
	want := rsi.MetricsReport{
		TotalRuns: 2, SchemaV1Runs: 1, SchemaV2Runs: 1,
		StatusCounts: map[string]int{"failed": 1, "needs-human": 1}, V2RunsWithFixes: 1,
		TotalReviewRounds: 2, TotalFixIterations: 1, TotalHumanOverrides: 1, TotalDurationMS: 31,
		MeanReviewRoundsPerV2Run: 2, MeanFixIterationsPerV2Run: 1,
		FindingsByTier: map[string]int{"BLOCKING": 1}, BlockingByClass: map[string]int{"4": 1},
		TopFailureSignatures: []rsi.FailureBucket{{Signature: "test:failure", Count: 1, DistinctRuns: 1}},
		BySpec: []rsi.SpecMetrics{
			{SpecID: "current", TotalRuns: 1, NeedsHuman: 1, TotalReviewRounds: 2, TotalFixIterations: 1},
			{SpecID: "legacy", TotalRuns: 1, Failed: 1},
		},
	}
	for _, filter := range []string{"", "current", "legacy", "missing"} {
		t.Run("filter="+filter, func(t *testing.T) {
			args := []string{"metrics"}
			if filter != "" {
				args = append(args, "--spec", filter)
			}
			data, err := rsiCLI(t, root, args...)
			if err != nil {
				t.Fatal(err)
			}
			expected := want
			switch filter {
			case "current":
				expected.SpecFilter, expected.TotalRuns, expected.SchemaV1Runs = filter, 1, 0
				expected.StatusCounts = map[string]int{"needs-human": 1}
				expected.BySpec = want.BySpec[:1]
			case "legacy", "missing":
				expected = rsi.MetricsReport{SpecFilter: filter, StatusCounts: map[string]int{}, FindingsByTier: map[string]int{},
					BlockingByClass: map[string]int{}, TopFailureSignatures: []rsi.FailureBucket{}, BySpec: []rsi.SpecMetrics{}}
				if filter == "legacy" {
					expected.TotalRuns, expected.SchemaV1Runs = 1, 1
					expected.StatusCounts["failed"] = 1
					expected.BySpec = want.BySpec[1:]
				}
			}
			// Comparing raw JSON objects also catches missing or unexpected field names.
			var got, expectedJSON map[string]any
			rsiCLIJSON(t, data, &got)
			encoded, err := json.Marshal(expected)
			if err != nil {
				t.Fatal(err)
			}
			rsiCLIJSON(t, encoded, &expectedJSON)
			if !reflect.DeepEqual(got, expectedJSON) {
				t.Fatalf("metrics JSON=%s; want %s", data, encoded)
			}
		})
	}
}

func TestReflectCLI(t *testing.T) {
	root := testRepository(t)
	store, err := runlog.New(root)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		manifest := rsiCLIStart(t, store, "reflection")
		findings := []runlog.Finding{{ID: "F1", Tier: "ADVISORY", RecurringKey: "shared", File: "internal/catalog/x.go"}}
		if i == 0 {
			findings = append(findings,
				runlog.Finding{ID: "F2", Tier: "ADVISORY", RecurringKey: "solo", File: "internal/catalog/x.go"},
				runlog.Finding{ID: "F3", Tier: "ADVISORY", RecurringKey: "solo", File: "internal/catalog/x.go"})
		}
		if err := store.NoteWithOptions(manifest.ID, runlog.NoteOptions{
			Phase: "review", Message: "Recurrence", TaskID: "T1", ReviewRound: 1, Findings: findings,
		}, manifest.Source); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{{"default", nil, 2}, {"cross-run", []string{"--cross-run-only"}, 1},
		{"higher-minimum", []string{"--min-occurrences", "3"}, 0}, {"filtered", []string{"--spec", "missing"}, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := rsiCLI(t, root, append([]string{"reflect"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			var report rsi.ReflectionReport
			rsiCLIJSON(t, data, &report)
			if len(report.Proposals) != tc.want || report.Proposals == nil || report.Note != rsi.ReflectionNonAuthoritativeNote {
				t.Fatalf("reflection=%+v", report)
			}
			if tc.name == "default" || tc.name == "cross-run" {
				if report.MinOccurrences != 2 || report.RunsAnalyzed != 2 || report.CrossRunOnly != (tc.name == "cross-run") ||
					report.Proposals[0].Key != "shared" || report.Proposals[0].Occurrences != 2 || report.Proposals[0].DistinctRuns != 2 ||
					report.Proposals[0].PromotionGate != rsi.PromotionGateMutableEligible {
					t.Fatalf("defaults/recurrence lost: %+v", report)
				}
			}
		})
	}
	for _, minimum := range []string{"0", "-1"} {
		data, err := rsiCLI(t, root, "reflect", "--min-occurrences", minimum)
		if err == nil || !strings.Contains(err.Error(), "--min-occurrences must be positive") || len(data) != 0 {
			t.Fatalf("minimum %s: output=%s err=%v", minimum, data, err)
		}
	}
	path := filepath.Join(t.TempDir(), "reflection.json")
	data, err := rsiCLI(t, root, "reflect", "--out", path)
	if err != nil || len(data) != 0 {
		t.Fatalf("reflect --out: %s, %v", data, err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report rsi.ReflectionReport
	rsiCLIJSON(t, written, &report)
	if len(report.Proposals) != 2 {
		t.Fatalf("written reflection=%+v", report)
	}
	t.Run("symlink-output", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "link.json")
		rsiCLISymlink(t, path, link)
		data, err := rsiCLI(t, root, "reflect", "--out", link)
		if err == nil || !strings.Contains(err.Error(), "without symlinks") || len(data) != 0 {
			t.Fatalf("symlink accepted: %s, %v", data, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(after, written) {
			t.Fatalf("symlink referent changed: %v", err)
		}
	})
}

func rsiCLISymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink privilege unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

func rsiCLIEvalRepo(t *testing.T, kind string) string {
	t.Helper()
	root := testRepository(t)
	rsiCLIWrite(t, filepath.Join(root, "evals", "suite.json"), rsi.EvalSuite{
		SchemaVersion: 1, SuiteID: "cli-fixture", Cases: []rsi.EvalCase{{
			ID: "C1", Title: "Offline guard", Kind: kind, Weight: 1, Required: true,
		}},
	})
	gitCommand(t, root, "add", "-A")
	gitCommand(t, root, "commit", "--quiet", "-m", "Offline baseline")
	return root
}

func rsiCLIEvalBaseline(t *testing.T, root string) (string, rsi.EvalReport) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "baseline.json")
	data, err := rsiCLI(t, root, "eval", "--out", path)
	if err != nil {
		t.Fatalf("baseline eval: %v\n%s", err, data)
	}
	var report rsi.EvalReport
	rsiCLIJSON(t, data, &report)
	if report.SourceDirty || !report.AllRequiredPassed {
		t.Fatalf("baseline not clean/passing: %+v", report)
	}
	return path, report
}

func rsiCLICheckDecision(t *testing.T, data []byte, err error, want string) rsi.ABComparison {
	t.Helper()
	var comparison rsi.ABComparison
	rsiCLIJSON(t, data, &comparison)
	wantError := want == rsi.DecisionRejectDirty || want == rsi.DecisionRejectRegression
	if comparison.Decision != want || (err != nil) != wantError || comparison.AutonomousPromotionAllowed {
		t.Fatalf("comparison=%+v err=%v; want %s (error=%t)", comparison, err, want, wantError)
	}
	return comparison
}

func TestEvalCLI(t *testing.T) {
	t.Run("preflight", func(t *testing.T) {
		root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
		baselinePath, baseline := rsiCLIEvalBaseline(t, root)
		output := filepath.Join(t.TempDir(), "output.json")
		if err := os.WriteFile(output, []byte("preserve me"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, want string
			args       []string
		}{
			{"base-without-compare", "--base requires --compare", []string{"--base", "HEAD"}},
			{"head-unsupported", "flag provided but not defined", []string{"--head", "HEAD"}},
			{"flag-like-base", "cannot start with '-'", []string{"--compare", baselinePath, "--base", "-x"}},
			{"invalid-base", "resolve commit", []string{"--compare", baselinePath, "--base", "missing-revision"}},
			{"invalid-baseline", "load baseline", []string{"--compare", output}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				args := append([]string{"eval", "--suite", "missing-suite.json", "--out", output}, tc.args...)
				data, err := rsiCLI(t, root, args...)
				if err == nil || !strings.Contains(err.Error(), tc.want) || len(data) != 0 {
					t.Fatalf("preflight ran suite or accepted flags: %s, %v", data, err)
				}
				after, err := os.ReadFile(output)
				if err != nil || string(after) != "preserve me" {
					t.Fatalf("preflight clobbered output: %s, %v", after, err)
				}
			})
		}
		t.Run("symlink-output-before-suite", func(t *testing.T) {
			link := filepath.Join(t.TempDir(), "link.json")
			rsiCLISymlink(t, output, link)
			data, err := rsiCLI(t, root, "eval", "--suite", "missing-suite.json", "--out", link)
			if err == nil || !strings.Contains(err.Error(), "without symlinks") || len(data) != 0 {
				t.Fatalf("symlink preflight: %s, %v", data, err)
			}
			after, err := os.ReadFile(output)
			if err != nil || string(after) != "preserve me" {
				t.Fatalf("symlink referent clobbered: %s, %v", after, err)
			}
		})
		t.Run("nonregular-output-before-suite", func(t *testing.T) {
			data, err := rsiCLI(t, root, "eval", "--suite", "missing-suite.json", "--out", t.TempDir())
			if err == nil || !strings.Contains(err.Error(), "regular file") || len(data) != 0 {
				t.Fatalf("nonregular preflight: %s, %v", data, err)
			}
		})
		t.Run("base-cannot-hide-tcb-commit", func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Changed TCB\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitCommand(t, root, "add", "AGENTS.md")
			gitCommand(t, root, "commit", "--quiet", "-m", "TCB candidate")
			data, err := rsiCLI(t, root, "eval", "--suite", "missing-suite.json", "--compare", baselinePath, "--base", "HEAD", "--out", output)
			if err == nil || !strings.Contains(err.Error(), "must match the baseline source commit") || len(data) != 0 {
				t.Fatalf("mismatched base accepted/evaluated: %s, %v", data, err)
			}
			after, err := os.ReadFile(output)
			if err != nil || string(after) != "preserve me" {
				t.Fatalf("mismatch clobbered output: %s, %v", after, err)
			}
		})
		t.Run("unborn-baseline-rejected", func(t *testing.T) {
			baseline.SourceCommit, baseline.SourceDirty = "unborn", true
			rsiCLIWrite(t, baselinePath, baseline)
			data, err := rsiCLI(t, root, "eval", "--suite", "missing-suite.json", "--compare", baselinePath, "--base", "HEAD")
			if err == nil || !strings.Contains(err.Error(), "must match the baseline source commit") || len(data) != 0 {
				t.Fatalf("unborn baseline: %s, %v", data, err)
			}
		})
	})
	t.Run("real-six-required-cases", func(t *testing.T) {
		root, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "eval.json")
		data, err := rsiCLI(t, root, "eval", "--out", path)
		if err != nil {
			t.Fatalf("real offline eval: %v\n%s", err, data)
		}
		var report rsi.EvalReport
		rsiCLIJSON(t, data, &report)
		if report.PassedCases != 6 || report.TotalCases != 6 || !report.AllRequiredPassed || report.Score != 6 || report.PassRate != 1 {
			t.Fatalf("real eval=%+v", report)
		}
		for _, result := range report.Results {
			if !result.Required || !result.Passed {
				t.Fatalf("required case=%+v", result)
			}
		}
		written, err := rsi.LoadEvalReport(path)
		if err != nil || !reflect.DeepEqual(written, report) {
			t.Fatalf("written eval=%+v, %v", written, err)
		}
	})
	t.Run("unknown-scope", func(t *testing.T) {
		root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
		path, _ := rsiCLIEvalBaseline(t, root)
		data, err := rsiCLI(t, root, "eval", "--compare", path)
		cmp := rsiCLICheckDecision(t, data, err, rsi.DecisionNeedsHumanPolicy)
		if !cmp.RequiresHumanPolicyApproval || !cmp.Promotable {
			t.Fatalf("unknown scope bypassed policy: %+v", cmp)
		}
	})
	for _, tc := range []struct {
		name, decision string
		mutablePaths   []string
	}{
		{"unchanged", rsi.DecisionNeedsHumanPolicy, []string{}},
		{"mutable-commit", rsi.DecisionEligibleForReview, []string{"internal/catalog/change.txt"}},
	} {
		t.Run("comparison-output-excluded-from-scope/"+tc.name, func(t *testing.T) {
			root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
			path, baseline := rsiCLIEvalBaseline(t, root)
			if len(tc.mutablePaths) != 0 {
				changedPath := tc.mutablePaths[0]
				rsiCLIWrite(t, filepath.Join(root, filepath.FromSlash(changedPath)), "candidate")
				gitCommand(t, root, "add", changedPath)
				gitCommand(t, root, "commit", "--quiet", "-m", "Offline mutable candidate")
			}
			output := filepath.Join(root, "candidate-report.json")
			data, err := rsiCLI(t, root, "eval", "--compare", path, "--base", baseline.SourceCommit, "--out", output)
			cmp := rsiCLICheckDecision(t, data, err, tc.decision)
			if len(cmp.Classification.TCBPaths) != 0 || !reflect.DeepEqual(cmp.Classification.MutablePaths, tc.mutablePaths) {
				t.Fatalf("output contaminated source classification: %+v", cmp.Classification)
			}
			written, err := rsi.LoadEvalReport(output)
			if err != nil || written.SourceDirty || written.SourceCommit != cmp.CandidateCommit || !written.AllRequiredPassed {
				t.Fatalf("candidate report not persisted from clean source: %+v, %v", written, err)
			}
		})
	}
	for _, tc := range []struct{ name, path, decision string }{
		{"mutable-only", "internal/catalog/change.txt", rsi.DecisionEligibleForReview},
		{"tcb", "internal/check/change.txt", rsi.DecisionNeedsHumanPolicy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
			path, baseline := rsiCLIEvalBaseline(t, root)
			rsiCLIWrite(t, filepath.Join(root, filepath.FromSlash(tc.path)), "candidate")
			gitCommand(t, root, "add", "-A")
			gitCommand(t, root, "commit", "--quiet", "-m", "Offline candidate")
			data, err := rsiCLI(t, root, "eval", "--compare", path, "--base", baseline.SourceCommit)
			cmp := rsiCLICheckDecision(t, data, err, tc.decision)
			paths := cmp.Classification.MutablePaths
			if tc.name == "tcb" {
				paths = cmp.Classification.TCBPaths
			}
			if !reflect.DeepEqual(paths, []string{tc.path}) || cmp.BaselineCommit != baseline.SourceCommit || cmp.CandidateCommit == baseline.SourceCommit {
				t.Fatalf("diff not bound to baseline/live candidate: %+v", cmp)
			}
		})
	}
	t.Run("same-baseline-and-output-path", func(t *testing.T) {
		root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
		path, baseline := rsiCLIEvalBaseline(t, root)
		rsiCLIWrite(t, filepath.Join(root, "new.txt"), "candidate")
		gitCommand(t, root, "add", "new.txt")
		gitCommand(t, root, "commit", "--quiet", "-m", "New source identity")
		data, err := rsiCLI(t, root, "eval", "--compare", path, "--out", path)
		cmp := rsiCLICheckDecision(t, data, err, rsi.DecisionNeedsHumanPolicy)
		written, err := rsi.LoadEvalReport(path)
		if err != nil || cmp.BaselineCommit != baseline.SourceCommit || cmp.CandidateCommit == cmp.BaselineCommit || written.SourceCommit != cmp.CandidateCommit || written.SourceDirty {
			t.Fatalf("baseline was overwritten before read: %+v written=%+v err=%v", cmp, written, err)
		}
	})
	for _, dirty := range []string{"candidate", "baseline"} {
		t.Run("dirty-"+dirty, func(t *testing.T) {
			root := rsiCLIEvalRepo(t, "tcb_promotion_guard")
			path, baseline := rsiCLIEvalBaseline(t, root)
			if dirty == "baseline" {
				baseline.SourceDirty = true
				rsiCLIWrite(t, path, baseline)
			} else {
				rsiCLIWrite(t, filepath.Join(root, "dirty.txt"), "dirty candidate")
			}
			output := filepath.Join(t.TempDir(), "dirty-report.json")
			data, err := rsiCLI(t, root, "eval", "--compare", path, "--base", baseline.SourceCommit, "--out", output)
			cmp := rsiCLICheckDecision(t, data, err, rsi.DecisionRejectDirty)
			if written, err := rsi.LoadEvalReport(output); err != nil || written.SourceCommit != cmp.CandidateCommit || written.SourceDirty != (dirty == "candidate") {
				t.Fatalf("dirty comparison report not persisted: %+v, %v", written, err)
			}
		})
	}
	t.Run("required-failure-and-regression", func(t *testing.T) {
		root := rsiCLIEvalRepo(t, "workflow_integrity")
		path, baseline := rsiCLIEvalBaseline(t, root)
		if err := os.Remove(filepath.Join(root, "STATUS.md")); err != nil {
			t.Fatal(err)
		}
		gitCommand(t, root, "add", "-A")
		gitCommand(t, root, "commit", "--quiet", "-m", "Break workflow fixture")
		output := filepath.Join(t.TempDir(), "failed.json")
		data, err := rsiCLI(t, root, "eval", "--out", output)
		var report rsi.EvalReport
		rsiCLIJSON(t, data, &report)
		if err == nil || report.AllRequiredPassed || report.PassedCases != 0 || report.SourceDirty {
			t.Fatalf("required failure=%+v err=%v", report, err)
		}
		if written, err := rsi.LoadEvalReport(output); err != nil || written.AllRequiredPassed {
			t.Fatalf("failure report not persisted: %+v, %v", written, err)
		}
		if err := os.Remove(output); err != nil {
			t.Fatal(err)
		}
		data, err = rsiCLI(t, root, "eval", "--compare", path, "--base", baseline.SourceCommit, "--out", output)
		cmp := rsiCLICheckDecision(t, data, err, rsi.DecisionRejectRegression)
		if !reflect.DeepEqual(cmp.RegressedCases, []string{"C1"}) || cmp.ScoreDelta != -1 || cmp.PassRateDelta != -1 || cmp.Promotable {
			t.Fatalf("regression details=%+v", cmp)
		}
		if written, err := rsi.LoadEvalReport(output); err != nil || written.SourceCommit != cmp.CandidateCommit || written.AllRequiredPassed {
			t.Fatalf("regression comparison report not persisted: %+v, %v", written, err)
		}
	})
}

// Introduce the symlink during encoding to discriminate the pre-rename recheck.
type rsiSymlinkDuringJSON struct{ target, link string }

func (value rsiSymlinkDuringJSON) MarshalJSON() ([]byte, error) {
	if err := os.Symlink(value.target, value.link); err != nil {
		return nil, err
	}
	return []byte(`{"report":"candidate"}`), nil
}

func TestRSIAtomicJSON(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "original.json")
	if err := os.WriteFile(target, []byte("preserved"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("encoding-failure-preserves-output", func(t *testing.T) {
		if err := writeRSIJSON(target, make(chan int)); err == nil {
			t.Fatal("invalid JSON value accepted")
		}
		after, err := os.ReadFile(target)
		if err != nil || string(after) != "preserved" {
			t.Fatalf("encoding failure clobbered target: %s, %v", after, err)
		}
	})
	t.Run("late-symlink-rejected", func(t *testing.T) {
		probe := filepath.Join(dir, "probe")
		rsiCLISymlink(t, target, probe)
		if err := os.Remove(probe); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "late.json")
		if err := writeRSIJSON(link, rsiSymlinkDuringJSON{target: target, link: link}); err == nil || !strings.Contains(err.Error(), "without symlinks") {
			t.Fatalf("late symlink accepted: %v", err)
		}
		after, err := os.ReadFile(target)
		if err != nil || string(after) != "preserved" {
			t.Fatalf("late symlink changed referent: %s, %v", after, err)
		}
	})
	leftovers, err := filepath.Glob(filepath.Join(dir, ".rsi-*.json"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary output not cleaned: %v, %v", leftovers, err)
	}
}
