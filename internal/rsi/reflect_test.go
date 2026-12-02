package rsi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"my-bilibili/internal/runlog"
)

func TestReflectDefaultsThresholdsAndCrossRunOnly(t *testing.T) {
	views := []runlog.View{{
		Manifest: runlog.Manifest{ID: "r1", SpecID: "s1", SchemaVersion: 2},
		Events: []runlog.Event{
			{Sequence: 2, Findings: []runlog.Finding{{ID: "F1", RecurringKey: "one", File: "internal/catalog/x.go"}}},
			{Sequence: 3, Findings: []runlog.Finding{{ID: "F2", RecurringKey: "one", File: "internal/catalog/x.go"}}},
		},
	}}
	if got, err := Reflect(views, ReflectOptions{MinOccurrences: -1}); err == nil || !reflect.DeepEqual(got, ReflectionReport{}) {
		t.Fatalf("negative minimum = %+v, %v", got, err)
	}
	for _, minimum := range []int{0, 1, 2} {
		got, err := Reflect(views, ReflectOptions{MinOccurrences: minimum})
		if err != nil || len(got.Proposals) != 1 || got.RunsAnalyzed != 1 || got.Note != ReflectionNonAuthoritativeNote {
			t.Fatalf("minimum %d = %+v, %v", minimum, got, err)
		}
		wantMinimum := minimum
		if minimum == 0 {
			wantMinimum = 2
		}
		if got.MinOccurrences != wantMinimum || got.Proposals[0].Occurrences != 2 || got.Proposals[0].DistinctRuns != 1 ||
			got.Proposals[0].PromotionGate != PromotionGateMutableEligible || got.Proposals[0].RequiresHumanPolicyApproval {
			t.Fatalf("minimum %d = %+v", minimum, got)
		}
	}
	for _, opts := range []ReflectOptions{{MinOccurrences: 3}, {CrossRunOnly: true}} {
		got, err := Reflect(views, opts)
		if err != nil || got.Proposals == nil || len(got.Proposals) != 0 {
			t.Fatalf("threshold should suppress proposal: %+v, %v", got, err)
		}
	}
	views = append(views, runlog.View{
		Manifest: runlog.Manifest{ID: "r2", SpecID: "s2", SchemaVersion: 2},
		Events:   []runlog.Event{{Sequence: 2, Findings: []runlog.Finding{{ID: "F1", RecurringKey: "one", File: "internal/app/x.go"}}}},
	})
	got, err := Reflect(views, ReflectOptions{CrossRunOnly: true})
	if err != nil || len(got.Proposals) != 1 || got.Proposals[0].Occurrences != 3 || got.Proposals[0].DistinctRuns != 2 || !got.CrossRunOnly {
		t.Fatalf("cross-run proposal = %+v, %v", got, err)
	}
	got, err = Reflect(views, ReflectOptions{MinOccurrences: 3, CrossRunOnly: true})
	if err != nil || len(got.Proposals) != 0 {
		t.Fatalf("cross-run threshold must require 3 distinct runs: %+v, %v", got, err)
	}
	for _, filter := range []string{"s1", "s2", "missing"} {
		got, err := Reflect(views, ReflectOptions{SpecFilter: filter, CrossRunOnly: true})
		wantRuns := 1
		if filter == "missing" {
			wantRuns = 0
		}
		if err != nil || got.SpecFilter != filter || got.RunsAnalyzed != wantRuns || len(got.Proposals) != 0 {
			t.Fatalf("filter %q = %+v, %v", filter, got, err)
		}
	}
	for _, views := range [][]runlog.View{nil, {}} {
		got, err := Reflect(views, ReflectOptions{})
		if err != nil || got.Proposals == nil || len(got.Proposals) != 0 || got.Note != ReflectionNonAuthoritativeNote {
			t.Fatalf("empty reflection = %+v, %v", got, err)
		}
		assertJSONKeys(t, got, "spec_filter", "runs_analyzed", "min_occurrences", "cross_run_only", "proposals", "note")
	}
}

func TestReflectFindingLifecycleDeduplicationAndAllFileUnion(t *testing.T) {
	at := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	views := []runlog.View{
		{
			Manifest: runlog.Manifest{ID: "r2", SpecID: "s2", Source: runlog.Source{Commit: "manifest-r2"}},
			Events: []runlog.Event{
				{Sequence: 3, TaskID: "closed-task", Source: runlog.Source{Commit: "closed-commit"}, At: at.Add(time.Minute), Findings: []runlog.Finding{
					{ID: "F1", RecurringKey: "same", File: "internal/catalog/y.go", Disposition: "closed"},
				}},
				{Sequence: 2, TaskID: "T2", Source: runlog.Source{Commit: "event-r2"}, At: at, Findings: []runlog.Finding{
					{ID: "F1", RecurringKey: "same", File: "internal/catalog/x.go", Disposition: "open"},
				}},
			},
		},
		{
			Manifest: runlog.Manifest{ID: "r1", SpecID: "s1", Source: runlog.Source{Commit: "manifest-r1"}},
			Events: []runlog.Event{
				{Sequence: 5, Source: runlog.Source{Commit: "later"}, Findings: []runlog.Finding{
					// No RecurringKey: still belongs to the same finding's file union.
					{ID: "F1", File: "docs/testing.md", Disposition: "closed"},
				}},
				{Sequence: 4, Findings: []runlog.Finding{
					{ID: "F1", RecurringKey: "same", File: "internal/check/x.go", Disposition: "closed"},
				}},
				{Sequence: 2, TaskID: "T1", Source: runlog.Source{Commit: "event-r1"}, At: at, Findings: []runlog.Finding{
					{ID: "F1", RecurringKey: "same", File: "internal/catalog/x.go", Disposition: "open"},
				}},
				{Sequence: 3, Findings: []runlog.Finding{
					{ID: "F1", RecurringKey: "same", File: "internal/catalog/x.go"},
					{ID: "unrelated", File: "go.sum"},
				}},
			},
		},
	}
	before, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Reflect(views, ReflectOptions{CrossRunOnly: true})
	if err != nil || len(got.Proposals) != 1 {
		t.Fatalf("reflection = %+v, %v", got, err)
	}
	proposal := got.Proposals[0]
	wantFiles := []string{"docs/testing.md", "internal/catalog/x.go", "internal/catalog/y.go", "internal/check/x.go"}
	wantEvidence := []Occurrence{
		{RunID: "r1", SpecID: "s1", EventSequence: 2, TaskID: "T1", SourceCommit: "event-r1", FindingID: "F1", File: "internal/catalog/x.go", At: at},
		{RunID: "r2", SpecID: "s2", EventSequence: 2, TaskID: "T2", SourceCommit: "event-r2", FindingID: "F1", File: "internal/catalog/x.go", At: at},
	}
	if proposal.Occurrences != 2 || proposal.DistinctRuns != 2 || proposal.Kind != "recurring_finding" || proposal.Key != "same" ||
		!reflect.DeepEqual(proposal.AffectedFiles, wantFiles) || !reflect.DeepEqual(proposal.Evidence, wantEvidence) ||
		!proposal.RequiresHumanPolicyApproval || proposal.PromotionGate != PromotionGateHumanPolicy || proposal.RecommendedAction == "" {
		t.Fatalf("proposal = %+v; files = %v; evidence = %+v", proposal, wantFiles, wantEvidence)
	}
	after, err := json.Marshal(views)
	if err != nil || string(after) != string(before) {
		t.Fatalf("Reflect mutated caller: %s -> %s, %v", before, after, err)
	}
	// Open+close transitions in one run must not meet the default occurrence threshold.
	oneRun, err := Reflect(views[1:], ReflectOptions{})
	if err != nil || len(oneRun.Proposals) != 0 {
		t.Fatalf("single finding lifecycle counted twice: %+v, %v", oneRun, err)
	}
	assertJSONKeys(t, proposal, "proposal_id", "kind", "key", "occurrences", "distinct_runs", "affected_files", "promotion_gate", "requires_human_policy_approval", "recommended_action", "evidence")
	assertJSONKeys(t, proposal.Evidence[0], "run_id", "spec_id", "event_sequence", "task_id", "source_commit", "finding_id", "file", "at")
}

func TestReflectInvalidFilesFailClosedEvenWithoutRecurrence(t *testing.T) {
	for _, path := range unsafeRSIPaths() {
		if path == "" {
			continue // An unknown file is permitted but its proposal requires human approval.
		}
		t.Run(path, func(t *testing.T) {
			views := []runlog.View{{
				Manifest: runlog.Manifest{ID: "r1", SpecID: "s1"},
				Events:   []runlog.Event{{Sequence: 2, Findings: []runlog.Finding{{ID: "F1", File: path}}}},
			}}
			if got, err := Reflect(views, ReflectOptions{MinOccurrences: 100}); err == nil || !reflect.DeepEqual(got, ReflectionReport{}) {
				t.Fatalf("accepted invalid ungrouped file %q: %+v, %v", path, got, err)
			}
			if got, err := Reflect(views, ReflectOptions{SpecFilter: "excluded"}); err != nil || got.RunsAnalyzed != 0 {
				t.Fatalf("excluded view inspected: %+v, %v", got, err)
			}
		})
	}
	views := []runlog.View{{
		Manifest: runlog.Manifest{ID: "r1"},
		Events: []runlog.Event{
			{Sequence: 2, Findings: []runlog.Finding{{ID: "F1", RecurringKey: "key", File: "internal/catalog/x.go"}}},
			{Sequence: 3, Findings: []runlog.Finding{{ID: "F2", RecurringKey: "key", File: "internal/catalog/x.go"}}},
			{Sequence: 4, Findings: []runlog.Finding{{ID: "F1", RecurringKey: "key", File: "../go.mod"}}},
		},
	}}
	if _, err := Reflect(views, ReflectOptions{}); err == nil {
		t.Fatal("accepted invalid later update to a deduplicated finding")
	}
}

func TestReflectFailuresDeduplicateEventsAndUnknownScope(t *testing.T) {
	at := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	views := []runlog.View{{
		Manifest: runlog.Manifest{ID: "r1", SpecID: "s1", SchemaVersion: 1},
		Events: []runlog.Event{
			{Sequence: 3, Kind: "checkpoint", FailureSignature: "failure", TaskID: "T1", Source: rsiTestSource, At: at},
			{Sequence: 2, Kind: "checkpoint", FailureSignature: "failure", TaskID: "T1", Source: rsiTestSource, At: at},
			{Sequence: 2, Kind: "checkpoint", FailureSignature: "failure", TaskID: "T1", Source: rsiTestSource, At: at},
			{Sequence: 4, Kind: "human-override", FailureSignature: "ignored"},
			{Sequence: 5, Kind: "finished", FailureSignature: "ignored"},
			{Sequence: 6, Findings: []runlog.Finding{{ID: "F1", RecurringKey: "unknown"}, {ID: "F2", RecurringKey: "unknown"}}},
		},
	}}
	got, err := Reflect(views, ReflectOptions{})
	if err != nil || len(got.Proposals) != 2 {
		t.Fatalf("reflection = %+v, %v", got, err)
	}
	for _, proposal := range got.Proposals {
		if proposal.Occurrences != 2 || proposal.DistinctRuns != 1 || proposal.AffectedFiles == nil || len(proposal.AffectedFiles) != 0 ||
			!proposal.RequiresHumanPolicyApproval || proposal.PromotionGate != PromotionGateHumanPolicy {
			t.Fatalf("unknown scope did not fail closed: %+v", proposal)
		}
	}
	wantEvidence := []Occurrence{
		{RunID: "r1", SpecID: "s1", EventSequence: 2, TaskID: "T1", SourceCommit: rsiTestSource.Commit, At: at},
		{RunID: "r1", SpecID: "s1", EventSequence: 3, TaskID: "T1", SourceCommit: rsiTestSource.Commit, At: at},
	}
	if got.Proposals[0].Kind != "recurring_failure" || !reflect.DeepEqual(got.Proposals[0].Evidence, wantEvidence) {
		t.Fatalf("failure evidence = %+v", got.Proposals[0])
	}
	cross, err := Reflect(views, ReflectOptions{CrossRunOnly: true})
	if err != nil || len(cross.Proposals) != 0 {
		t.Fatalf("single-run failures passed cross-run threshold: %+v, %v", cross, err)
	}
	// A failure checkpoint's observed finding files supply known affected scope.
	views[0].Events[0].Findings = []runlog.Finding{{ID: "F3", File: "internal/catalog/x.go"}}
	views[0].Events[1].Findings = []runlog.Finding{{ID: "F4", File: "internal/catalog/y.go"}}
	known, err := Reflect(views, ReflectOptions{})
	if err != nil || !reflect.DeepEqual(known.Proposals[0].AffectedFiles, []string{"internal/catalog/x.go", "internal/catalog/y.go"}) ||
		known.Proposals[0].RequiresHumanPolicyApproval || known.Proposals[0].PromotionGate != PromotionGateMutableEligible {
		t.Fatalf("known failure scope = %+v, %v", known, err)
	}
}

func TestReflectDeterministicIDsAndAllSortingKeys(t *testing.T) {
	views := []runlog.View{
		{Manifest: runlog.Manifest{ID: "r2"}, Events: []runlog.Event{
			{Sequence: 2, Kind: "checkpoint", FailureSignature: "alpha", Findings: []runlog.Finding{{ID: "F1", RecurringKey: "alpha"}, {ID: "F2", RecurringKey: "zeta"}}},
			{Sequence: 3, Kind: "checkpoint", FailureSignature: "beta"},
		}},
		{Manifest: runlog.Manifest{ID: "r1"}, Events: []runlog.Event{
			{Sequence: 5, Kind: "checkpoint", FailureSignature: "zeta", Findings: []runlog.Finding{{ID: "F5", RecurringKey: "zeta"}}},
			{Sequence: 4, Kind: "checkpoint", FailureSignature: "solo"},
			{Sequence: 3, Kind: "checkpoint", FailureSignature: "solo"},
			{Sequence: 2, Kind: "checkpoint", FailureSignature: "beta", Findings: []runlog.Finding{{ID: "F2", RecurringKey: "alpha"}}},
			{Sequence: 1, Kind: "checkpoint", FailureSignature: "alpha", Findings: []runlog.Finding{{ID: "F1", RecurringKey: "zeta"}}},
		}},
	}
	got, err := Reflect(views, ReflectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"recurring_finding:zeta", "recurring_failure:alpha", "recurring_failure:beta", "recurring_finding:alpha", "recurring_failure:solo"}
	order := make([]string, 0, len(got.Proposals))
	for _, proposal := range got.Proposals {
		order = append(order, proposal.Kind+":"+proposal.Key)
	}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("proposal order = %v; want %v", order, wantOrder)
	}
	// Fixed known SHA-256 prefix, independently computed from the contract input.
	if got.Proposals[1].ProposalID != "R8-9cbed097" {
		t.Fatalf("recurring_failure:alpha ID = %s", got.Proposals[1].ProposalID)
	}
	permuted := []runlog.View{views[1], views[0]}
	for i := range permuted {
		permuted[i].Events = append([]runlog.Event(nil), permuted[i].Events...)
		for a, b := 0, len(permuted[i].Events)-1; a < b; a, b = a+1, b-1 {
			permuted[i].Events[a], permuted[i].Events[b] = permuted[i].Events[b], permuted[i].Events[a]
		}
	}
	again, err := Reflect(permuted, ReflectOptions{})
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("input order changed reflection: %+v -> %+v, %v", got, again, err)
	}
}

func TestReflectCollectStoreAndIntegrity(t *testing.T) {
	if _, err := CollectReflection(nil, ReflectOptions{}); err == nil {
		t.Fatal("accepted nil store")
	}
	store, root := newRSITestStore(t)
	empty, err := CollectReflection(store, ReflectOptions{})
	if err != nil || empty.Proposals == nil || empty.RunsAnalyzed != 0 || empty.Note != ReflectionNonAuthoritativeNote {
		t.Fatalf("empty store = %+v, %v", empty, err)
	}
	if _, err := CollectReflection(store, ReflectOptions{MinOccurrences: -1}); err == nil {
		t.Fatal("collector accepted negative minimum")
	}
	first := startRSITestRun(t, store, "s1")
	second := startRSITestRun(t, store, "s2")
	for _, manifest := range []runlog.Manifest{first, second} {
		if err := store.NoteWithOptions(manifest.ID, runlog.NoteOptions{
			Phase: "review", TaskID: "T1", Message: "Open recurring finding", ReviewRound: 1,
			Findings: []runlog.Finding{{ID: "F1", Tier: "BLOCKING", BlockingClass: 1, RecurringKey: "shared", File: "internal/catalog/x.go"}},
		}, rsiTestSource); err != nil {
			t.Fatal(err)
		}
		if err := store.NoteWithOptions(manifest.ID, runlog.NoteOptions{
			Phase: "review", TaskID: "T1", Message: "Close recurring finding", ReviewRound: 2,
			Findings: []runlog.Finding{{ID: "F1", Tier: "BLOCKING", BlockingClass: 1, Disposition: "closed", File: "internal/check/x.go"}},
		}, rsiTestSource); err != nil {
			t.Fatal(err)
		}
		if err := store.Finish(manifest.ID, "needs-human", "Review pending", nil, rsiTestSource); err != nil {
			t.Fatal(err)
		}
	}
	views := readRSITestRuns(t, store, first.ID, second.ID)
	for _, opts := range []ReflectOptions{{}, {CrossRunOnly: true}, {SpecFilter: "s1"}, {SpecFilter: "missing"}} {
		got, err := CollectReflection(store, opts)
		want, reflectErr := Reflect(views, opts)
		if err != nil || reflectErr != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("collector %+v = %+v, %v; want %+v, %v", opts, got, err, want, reflectErr)
		}
	}
	got, err := CollectReflection(store, ReflectOptions{})
	if err != nil || len(got.Proposals) != 1 || got.Proposals[0].Occurrences != 2 || !got.Proposals[0].RequiresHumanPolicyApproval {
		t.Fatalf("real store recurrence = %+v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agent", "runs", first.ID, "inputs", "tasks.json"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := CollectReflection(store, ReflectOptions{SpecFilter: "s2"}); err == nil || !reflect.DeepEqual(got, ReflectionReport{}) {
		t.Fatalf("accepted excluded tampered run: %+v, %v", got, err)
	}
}
