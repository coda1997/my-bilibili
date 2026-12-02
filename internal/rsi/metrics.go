package rsi

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"my-bilibili/internal/runlog"
)

type FailureBucket struct {
	Signature    string `json:"signature"`
	Count        int    `json:"count"`
	DistinctRuns int    `json:"distinct_runs"`
}

type SpecMetrics struct {
	SpecID             string `json:"spec_id"`
	TotalRuns          int    `json:"total_runs"`
	Succeeded          int    `json:"succeeded"`
	Failed             int    `json:"failed"`
	NeedsHuman         int    `json:"needs_human"`
	Running            int    `json:"running"`
	TotalReviewRounds  int    `json:"total_review_rounds"`
	TotalFixIterations int    `json:"total_fix_iterations"`
	HaltedTaskScopes   int    `json:"halted_task_scopes"`
}

type MetricsReport struct {
	SpecFilter                string          `json:"spec_filter,omitempty"`
	TotalRuns                 int             `json:"total_runs"`
	SchemaV1Runs              int             `json:"schema_v1_runs"`
	SchemaV2Runs              int             `json:"schema_v2_runs"`
	StatusCounts              map[string]int  `json:"status_counts"`
	V2RunsZeroFixes           int             `json:"v2_runs_zero_fixes"`
	V2RunsWithFixes           int             `json:"v2_runs_with_fixes"`
	V2RunsHalted              int             `json:"v2_runs_halted"`
	TotalReviewRounds         int             `json:"total_review_rounds"`
	TotalFixIterations        int             `json:"total_fix_iterations"`
	TotalHumanOverrides       int             `json:"total_human_overrides"`
	HaltedTaskScopes          int             `json:"halted_task_scopes"`
	OpenBlockingCount         int             `json:"open_blocking_count"`
	TotalDurationMS           int64           `json:"total_duration_ms"`
	MeanReviewRoundsPerV2Run  float64         `json:"mean_review_rounds_per_v2_run"`
	MeanFixIterationsPerV2Run float64         `json:"mean_fix_iterations_per_v2_run"`
	FindingsByTier            map[string]int  `json:"findings_by_tier"`
	BlockingByClass           map[string]int  `json:"blocking_by_class"`
	TopFailureSignatures      []FailureBucket `json:"top_failure_signatures"`
	BySpec                    []SpecMetrics   `json:"by_spec"`
}

type findingIdentity struct {
	runID     string
	findingID string
}

// ComputeMetrics aggregates already loaded views without changing their events or budgets.
func ComputeMetrics(views []runlog.View, specFilter string) MetricsReport {
	report := MetricsReport{
		SpecFilter:           specFilter,
		StatusCounts:         map[string]int{},
		FindingsByTier:       map[string]int{},
		BlockingByClass:      map[string]int{},
		TopFailureSignatures: []FailureBucket{},
		BySpec:               []SpecMetrics{},
	}
	bySpec := make(map[string]*SpecMetrics)
	findings := make(map[findingIdentity]runlog.Finding)
	type failureStats struct {
		count int
		runs  map[string]bool
	}
	failures := make(map[string]*failureStats)
	v2ReviewRounds, v2FixIterations := 0, 0
	for _, view := range views {
		if specFilter != "" && view.Manifest.SpecID != specFilter {
			continue
		}
		report.TotalRuns++
		report.StatusCounts[view.Status]++
		sm := bySpec[view.Manifest.SpecID]
		if sm == nil {
			sm = &SpecMetrics{SpecID: view.Manifest.SpecID}
			bySpec[sm.SpecID] = sm
		}
		sm.TotalRuns++
		switch view.Status {
		case "succeeded":
			sm.Succeeded++
		case "failed":
			sm.Failed++
		case "needs-human":
			sm.NeedsHuman++
		case "running":
			sm.Running++
		}

		reviewRounds, fixIterations := 0, 0
		withFixes, halted := false, false
		for _, budget := range view.Budgets {
			reviewRounds += budget.ReviewRounds
			fixIterations += budget.FixIterations
			withFixes = withFixes || budget.FixIterations > 0
			if budget.FailureHalted {
				halted = true
				report.HaltedTaskScopes++
				sm.HaltedTaskScopes++
			}
			report.OpenBlockingCount += len(budget.OpenBlocking)
		}
		report.TotalReviewRounds += reviewRounds
		report.TotalFixIterations += fixIterations
		sm.TotalReviewRounds += reviewRounds
		sm.TotalFixIterations += fixIterations
		switch view.Manifest.SchemaVersion {
		case 1:
			report.SchemaV1Runs++
		case 2:
			report.SchemaV2Runs++
			v2ReviewRounds += reviewRounds
			v2FixIterations += fixIterations
			if withFixes {
				report.V2RunsWithFixes++
			} else {
				report.V2RunsZeroFixes++
			}
			if halted {
				report.V2RunsHalted++
			}
		}

		for _, event := range sortedEvents(view.Events) {
			if event.Kind == "human-override" {
				report.TotalHumanOverrides++
			}
			if event.Kind == "checkpoint" {
				report.TotalDurationMS += event.DurationMS
				if event.FailureSignature != "" {
					stats := failures[event.FailureSignature]
					if stats == nil {
						stats = &failureStats{runs: map[string]bool{}}
						failures[event.FailureSignature] = stats
					}
					stats.count++
					stats.runs[view.Manifest.ID] = true
				}
			}
			for _, finding := range event.Findings {
				id := findingIdentity{runID: view.Manifest.ID, findingID: finding.ID}
				findings[id] = finding
			}
		}
	}
	if report.SchemaV2Runs > 0 {
		report.MeanReviewRoundsPerV2Run = float64(v2ReviewRounds) / float64(report.SchemaV2Runs)
		report.MeanFixIterationsPerV2Run = float64(v2FixIterations) / float64(report.SchemaV2Runs)
	}
	for _, finding := range findings {
		report.FindingsByTier[finding.Tier]++
		if finding.Tier == "BLOCKING" {
			report.BlockingByClass[strconv.Itoa(finding.BlockingClass)]++
		}
	}
	for signature, stats := range failures {
		report.TopFailureSignatures = append(report.TopFailureSignatures, FailureBucket{
			Signature: signature, Count: stats.count, DistinctRuns: len(stats.runs),
		})
	}
	sort.Slice(report.TopFailureSignatures, func(i, j int) bool {
		a, b := report.TopFailureSignatures[i], report.TopFailureSignatures[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.DistinctRuns != b.DistinctRuns {
			return a.DistinctRuns > b.DistinctRuns
		}
		return a.Signature < b.Signature
	})
	for _, sm := range bySpec {
		report.BySpec = append(report.BySpec, *sm)
	}
	sort.Slice(report.BySpec, func(i, j int) bool { return report.BySpec[i].SpecID < report.BySpec[j].SpecID })
	return report
}

func CollectMetrics(store *runlog.Store, specFilter string) (MetricsReport, error) {
	views, err := collectViews(store)
	if err != nil {
		return MetricsReport{}, err
	}
	return ComputeMetrics(views, specFilter), nil
}

// Read every run before applying filters so integrity failures cannot be hidden.
func collectViews(store *runlog.Store) ([]runlog.View, error) {
	if store == nil {
		return nil, errors.New("run store is nil")
	}
	summaries, err := store.List()
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	views := make([]runlog.View, 0, len(summaries))
	for _, summary := range summaries {
		view, err := store.Read(summary.Manifest.ID)
		if err != nil {
			return nil, fmt.Errorf("read run %s: %w", summary.Manifest.ID, err)
		}
		views = append(views, view)
	}
	return views, nil
}

func sortedEvents(events []runlog.Event) []runlog.Event {
	copyEvents := append([]runlog.Event(nil), events...)
	sort.SliceStable(copyEvents, func(i, j int) bool { return copyEvents[i].Sequence < copyEvents[j].Sequence })
	return copyEvents
}
