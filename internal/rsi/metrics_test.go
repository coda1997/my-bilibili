package rsi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

func TestMetricsMixedSchemasBudgetsAndLatestFindings(t *testing.T) {
	views := []runlog.View{
		{
			Manifest: runlog.Manifest{ID: "legacy", SpecID: "z", SchemaVersion: 1}, Status: "succeeded",
			// Synthetic v1 budgets discriminate v2-only mean numerators; real v1 stores omit budgets.
			Budgets: map[string]runlog.BudgetStatus{"T1": {ReviewRounds: 10, FixIterations: 20}},
			Events:  []runlog.Event{{Sequence: 1, Kind: "checkpoint", DurationMS: 5}},
		},
		{
			Manifest: runlog.Manifest{ID: "v2-failed", SpecID: "a", SchemaVersion: 2}, Status: "failed",
			Budgets: map[string]runlog.BudgetStatus{
				"T1":               {ReviewRounds: 2, FixIterations: 3, FailureHalted: true, OpenBlocking: []string{"F2"}},
				"T2":               {FixIterations: 1, FailureHalted: true, OpenBlocking: []string{"X", "Y"}},
				runlog.RunScopeKey: {ReviewRounds: 1},
			},
			Events: []runlog.Event{
				{Sequence: 4, Kind: "checkpoint", TaskID: "T2", DurationMS: 1 << 33, Findings: []runlog.Finding{
					{ID: "F1", Tier: "BLOCKING", BlockingClass: 7, Disposition: "closed"},
					{ID: "F2", Tier: "BLOCKING", BlockingClass: 5},
					{ID: "F3", Tier: "ADVISORY"},
				}},
				{Sequence: 2, Kind: "checkpoint", TaskID: "T1", DurationMS: 11, FailureSignature: "failure", Findings: []runlog.Finding{
					{ID: "F1", Tier: "BLOCKING", BlockingClass: 1},
					{ID: "F2", Tier: "ADVISORY"},
					{ID: "F3", Tier: "BLOCKING", BlockingClass: 3, Disposition: "closed"},
				}},
				{Sequence: 3, Kind: "human-override", DurationMS: 999, FailureSignature: "ignored"},
				{Sequence: 1, Kind: "started", DurationMS: 999, FailureSignature: "ignored"},
			},
		},
		{
			Manifest: runlog.Manifest{ID: "v2-human", SpecID: "z", SchemaVersion: 2}, Status: "needs-human",
			Budgets: map[string]runlog.BudgetStatus{"T1": {ReviewRounds: 1}},
			Events: []runlog.Event{
				{Sequence: 2, Kind: "checkpoint", DurationMS: 7, FailureSignature: "failure", Findings: []runlog.Finding{{ID: "F1", Tier: "ADVISORY"}}},
				{Sequence: 3, Kind: "human-override"},
			},
		},
		{Manifest: runlog.Manifest{ID: "v2-running", SpecID: "a", SchemaVersion: 2}, Status: "running"},
		{Manifest: runlog.Manifest{ID: "legacy-failed", SpecID: "a", SchemaVersion: 1}, Status: "failed"},
	}
	before, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	got := ComputeMetrics(views, "")
	want := MetricsReport{
		TotalRuns: 5, SchemaV1Runs: 2, SchemaV2Runs: 3,
		StatusCounts:    map[string]int{"succeeded": 1, "failed": 2, "needs-human": 1, "running": 1},
		V2RunsZeroFixes: 2, V2RunsWithFixes: 1, V2RunsHalted: 1,
		TotalReviewRounds: 14, TotalFixIterations: 24, TotalHumanOverrides: 2,
		HaltedTaskScopes: 2, OpenBlockingCount: 3, TotalDurationMS: (1 << 33) + 23,
		MeanReviewRoundsPerV2Run: 4.0 / 3, MeanFixIterationsPerV2Run: 4.0 / 3,
		FindingsByTier: map[string]int{"BLOCKING": 2, "ADVISORY": 2}, BlockingByClass: map[string]int{"7": 1, "5": 1},
		TopFailureSignatures: []FailureBucket{{Signature: "failure", Count: 2, DistinctRuns: 2}},
		BySpec: []SpecMetrics{
			{SpecID: "a", TotalRuns: 3, Failed: 2, Running: 1, TotalReviewRounds: 3, TotalFixIterations: 4, HaltedTaskScopes: 2},
			{SpecID: "z", TotalRuns: 2, Succeeded: 1, NeedsHuman: 1, TotalReviewRounds: 11, TotalFixIterations: 20},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("metrics = %+v; want %+v", got, want)
	}
	after, err := json.Marshal(views)
	if err != nil || string(after) != string(before) {
		t.Fatalf("ComputeMetrics mutated caller's views: %s -> %s, %v", before, after, err)
	}
	filtered := ComputeMetrics(views, "z")
	if filtered.SpecFilter != "z" || filtered.TotalRuns != 2 || filtered.SchemaV1Runs != 1 || filtered.SchemaV2Runs != 1 ||
		filtered.TotalReviewRounds != 11 || filtered.TotalFixIterations != 20 || filtered.MeanReviewRoundsPerV2Run != 1 ||
		filtered.MeanFixIterationsPerV2Run != 0 || len(filtered.BySpec) != 1 || filtered.BySpec[0].SpecID != "z" ||
		!reflect.DeepEqual(filtered.FindingsByTier, map[string]int{"ADVISORY": 1}) || filtered.TotalDurationMS != 12 {
		t.Fatalf("filtered metrics = %+v", filtered)
	}
	assertJSONKeys(t, got,
		"total_runs", "schema_v1_runs", "schema_v2_runs", "status_counts", "v2_runs_zero_fixes", "v2_runs_with_fixes", "v2_runs_halted",
		"total_review_rounds", "total_fix_iterations", "total_human_overrides", "halted_task_scopes", "open_blocking_count", "total_duration_ms",
		"mean_review_rounds_per_v2_run", "mean_fix_iterations_per_v2_run", "findings_by_tier", "blocking_by_class", "top_failure_signatures", "by_spec")
	assertJSONKeys(t, filtered.BySpec[0], "spec_id", "total_runs", "succeeded", "failed", "needs_human", "running", "total_review_rounds", "total_fix_iterations", "halted_task_scopes")
	assertJSONKeys(t, got.TopFailureSignatures[0], "signature", "count", "distinct_runs")
	encoded, _ := json.Marshal(filtered)
	if !strings.Contains(string(encoded), `"spec_filter":"z"`) {
		t.Fatalf("missing spec_filter: %s", encoded)
	}
}

func TestMetricsFailureBucketsSortAllTieBreakers(t *testing.T) {
	views := []runlog.View{
		{Manifest: runlog.Manifest{ID: "r1", SchemaVersion: 2}, Events: []runlog.Event{
			{Kind: "checkpoint", FailureSignature: "zeta"}, {Kind: "checkpoint", FailureSignature: "zeta"},
			{Kind: "checkpoint", FailureSignature: "zeta"}, {Kind: "checkpoint", FailureSignature: "zeta"},
			{Kind: "checkpoint", FailureSignature: "gamma"}, {Kind: "checkpoint", FailureSignature: "gamma"},
			{Kind: "checkpoint", FailureSignature: "alpha"}, {Kind: "checkpoint", FailureSignature: "beta"},
		}},
		{Manifest: runlog.Manifest{ID: "r2", SchemaVersion: 1}, Events: []runlog.Event{
			{Kind: "checkpoint", FailureSignature: "beta"}, {Kind: "checkpoint", FailureSignature: "alpha"},
		}},
	}
	got := ComputeMetrics(views, "").TopFailureSignatures
	want := []FailureBucket{{"zeta", 4, 1}, {"alpha", 2, 2}, {"beta", 2, 2}, {"gamma", 2, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failure buckets = %+v; want %+v", got, want)
	}
}

func TestMetricsBlockingClassesUseNumericStringKeys(t *testing.T) {
	findings := []runlog.Finding{}
	want := map[string]int{}
	for class := 1; class <= 7; class++ {
		key := strconv.Itoa(class)
		findings = append(findings, runlog.Finding{ID: "F" + key, Tier: "BLOCKING", BlockingClass: class})
		want[key] = 1
	}
	findings = append(findings, runlog.Finding{ID: "advisory", Tier: "ADVISORY"})
	got := ComputeMetrics([]runlog.View{{
		Manifest: runlog.Manifest{ID: "r1", SchemaVersion: 2},
		Events:   []runlog.Event{{Sequence: 2, Kind: "checkpoint", Findings: findings}},
	}}, "")
	if !reflect.DeepEqual(got.BlockingByClass, want) || !reflect.DeepEqual(got.FindingsByTier, map[string]int{"BLOCKING": 7, "ADVISORY": 1}) {
		t.Fatalf("class distribution = %+v", got)
	}
}

func TestMetricsEmptyJSONAndNoV2Means(t *testing.T) {
	for _, views := range [][]runlog.View{nil, {}} {
		got := ComputeMetrics(views, "")
		if got.StatusCounts == nil || got.FindingsByTier == nil || got.BlockingByClass == nil || got.TopFailureSignatures == nil || got.BySpec == nil {
			t.Fatalf("nil JSON collection: %+v", got)
		}
		data, err := json.Marshal(got)
		if err != nil || strings.Contains(string(data), "null") || strings.Contains(string(data), "spec_filter") {
			t.Fatalf("empty JSON = %s, %v", data, err)
		}
	}
	views := []runlog.View{{Manifest: runlog.Manifest{SpecID: "legacy", SchemaVersion: 1}, Budgets: map[string]runlog.BudgetStatus{"T1": {ReviewRounds: 9, FixIterations: 8}}}}
	got := ComputeMetrics(views, "")
	if got.MeanReviewRoundsPerV2Run != 0 || got.MeanFixIterationsPerV2Run != 0 || got.TotalReviewRounds != 9 || got.TotalFixIterations != 8 {
		t.Fatalf("v1-only metrics = %+v", got)
	}
	got = ComputeMetrics(views, "missing")
	if got.TotalRuns != 0 || len(got.BySpec) != 0 || got.SpecFilter != "missing" {
		t.Fatalf("unmatched filter = %+v", got)
	}
}

func TestMetricsCollectStoreAndIntegrity(t *testing.T) {
	if _, err := CollectMetrics(nil, ""); err == nil {
		t.Fatal("accepted nil store")
	}
	store, root := newRSITestStore(t)
	if got, err := CollectMetrics(store, ""); err != nil || !reflect.DeepEqual(got, ComputeMetrics(nil, "")) {
		t.Fatalf("empty store = %+v, %v", got, err)
	}
	legacy := startRSITestRun(t, store, "legacy")
	writeRSITestJSON(t, filepath.Join(root, ".agent", "runs", legacy.ID, "manifest.json"), runlog.Manifest{
		SchemaVersion: 1, ID: legacy.ID, CreatedAt: legacy.CreatedAt, SpecID: legacy.SpecID,
		SpecPath: legacy.SpecPath, SpecSHA256: legacy.SpecSHA256, TasksSHA256: legacy.TasksSHA256, Source: legacy.Source,
	})
	if err := store.Note(legacy.ID, "implementation", "Legacy note", nil, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(legacy.ID, "failed", "Legacy failure", nil, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	current := startRSITestRun(t, store, "current")
	if err := store.NoteWithOptions(current.ID, runlog.NoteOptions{
		Phase: "review", Message: "Review", TaskID: "T1", ReviewRound: 2, DurationMS: 23,
		Findings: []runlog.Finding{{ID: "F1", Tier: "BLOCKING", BlockingClass: 4}},
	}, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	if err := store.NoteWithOptions(current.ID, runlog.NoteOptions{
		Phase: "validation", Message: "Fix", TaskID: "T1", FixIteration: 1, FailureSignature: "test:failure",
	}, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	if err := store.HumanOverride(current.ID, "T1", "Human direction", runlog.HumanOverride{ExtraFixIterations: 1}, nil, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(current.ID, "needs-human", "Review pending", nil, rsiTestSource); err != nil {
		t.Fatal(err)
	}
	views := readRSITestRuns(t, store, legacy.ID, current.ID)
	for _, filter := range []string{"", "legacy", "current", "missing"} {
		got, err := CollectMetrics(store, filter)
		if err != nil || !reflect.DeepEqual(got, ComputeMetrics(views, filter)) {
			t.Fatalf("CollectMetrics(%q) = %+v, %v", filter, got, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".agent", "runs", legacy.ID, "inputs", "spec.md"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := CollectMetrics(store, "current"); err == nil || !reflect.DeepEqual(got, MetricsReport{}) {
		t.Fatalf("accepted excluded tampered run: %+v, %v", got, err)
	}
}

var rsiTestSource = runlog.Source{Commit: strings.Repeat("a", 40)}

func newRSITestStore(t *testing.T) (*runlog.Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := runlog.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return store, root
}

func startRSITestRun(t *testing.T, store *runlog.Store, specID string) runlog.Manifest {
	t.Helper()
	def := spec.Definition{SchemaVersion: 1, SpecID: specID, Tasks: []spec.Task{
		{ID: "T1", Title: "Fixture task", WritePaths: []string{"internal/catalog"}, Acceptance: []string{"TEST-AC-01"}, Checks: []string{"go test ./..."}},
	}}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := store.Start(spec.Snapshot{
		Path: "specs/" + specID, Markdown: []byte("### TEST-AC-01\nObservable fixture outcome.\n"), TaskJSON: data, Definition: def,
	}, rsiTestSource)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func readRSITestRuns(t *testing.T, store *runlog.Store, ids ...string) []runlog.View {
	t.Helper()
	views := make([]runlog.View, 0, len(ids))
	for _, id := range ids {
		view, err := store.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		views = append(views, view)
	}
	return views
}

func writeRSITestJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertJSONKeys(t *testing.T, value any, want ...string) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(object))
	for key := range object {
		got = append(got, key)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON fields = %v; want %v; JSON = %s", got, want, data)
	}
}
