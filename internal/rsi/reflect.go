package rsi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"

	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

const ReflectionNonAuthoritativeNote = "Proposals are non-authoritative R8 recommendations; they never authorize implementation, policy change, or merge."

type ReflectOptions struct {
	MinOccurrences int
	SpecFilter     string
	CrossRunOnly   bool
}

type Occurrence struct {
	RunID         string    `json:"run_id"`
	SpecID        string    `json:"spec_id"`
	EventSequence int       `json:"event_sequence"`
	TaskID        string    `json:"task_id"`
	SourceCommit  string    `json:"source_commit"`
	FindingID     string    `json:"finding_id"`
	File          string    `json:"file"`
	At            time.Time `json:"at"`
}

type StructuralProposal struct {
	ProposalID                  string       `json:"proposal_id"`
	Kind                        string       `json:"kind"`
	Key                         string       `json:"key"`
	Occurrences                 int          `json:"occurrences"`
	DistinctRuns                int          `json:"distinct_runs"`
	AffectedFiles               []string     `json:"affected_files"`
	PromotionGate               string       `json:"promotion_gate"`
	RequiresHumanPolicyApproval bool         `json:"requires_human_policy_approval"`
	RecommendedAction           string       `json:"recommended_action"`
	Evidence                    []Occurrence `json:"evidence"`
}

type ReflectionReport struct {
	SpecFilter     string               `json:"spec_filter"`
	RunsAnalyzed   int                  `json:"runs_analyzed"`
	MinOccurrences int                  `json:"min_occurrences"`
	CrossRunOnly   bool                 `json:"cross_run_only"`
	Proposals      []StructuralProposal `json:"proposals"`
	Note           string               `json:"note"`
}

type occurrenceIdentity struct {
	findingIdentity
	sequence int // Findings use their ID; failures use the event sequence.
}

type proposalGroup struct {
	kind     string
	key      string
	seen     map[occurrenceIdentity]bool
	runs     map[string]bool
	files    map[string]bool
	evidence []Occurrence
}

func newProposalGroup(kind, key string) *proposalGroup {
	return &proposalGroup{
		kind: kind, key: key,
		seen: map[occurrenceIdentity]bool{}, runs: map[string]bool{},
		files: map[string]bool{}, evidence: []Occurrence{},
	}
}

func (g *proposalGroup) add(id occurrenceIdentity, evidence Occurrence) {
	if !g.seen[id] {
		g.seen[id] = true
		g.runs[id.runID] = true
		g.evidence = append(g.evidence, evidence)
	}
}

// Reflect links recurrence evidence and recommends structural changes without authorizing them.
func Reflect(views []runlog.View, opts ReflectOptions) (ReflectionReport, error) {
	if opts.MinOccurrences < 0 {
		return ReflectionReport{}, errors.New("min occurrences cannot be negative")
	}
	if opts.MinOccurrences == 0 {
		opts.MinOccurrences = 2
	}
	report := ReflectionReport{
		SpecFilter: opts.SpecFilter, MinOccurrences: opts.MinOccurrences,
		CrossRunOnly: opts.CrossRunOnly, Proposals: []StructuralProposal{},
		Note: ReflectionNonAuthoritativeNote,
	}
	copyViews := append([]runlog.View(nil), views...)
	sort.SliceStable(copyViews, func(i, j int) bool { return copyViews[i].Manifest.ID < copyViews[j].Manifest.ID })
	findingGroups := make(map[string]*proposalGroup)
	failureGroups := make(map[string]*proposalGroup)
	// Files are indexed independently of RecurringKey: a later update may omit it.
	findingFiles := make(map[findingIdentity]map[string]bool)
	for _, view := range copyViews {
		if opts.SpecFilter != "" && view.Manifest.SpecID != opts.SpecFilter {
			continue
		}
		report.RunsAnalyzed++
		for _, event := range sortedEvents(view.Events) {
			evidence := Occurrence{
				RunID: view.Manifest.ID, SpecID: view.Manifest.SpecID,
				EventSequence: event.Sequence, TaskID: event.TaskID,
				SourceCommit: event.Source.Commit, At: event.At,
			}
			for _, finding := range event.Findings {
				if finding.File != "" && !spec.ValidPath(finding.File) {
					return ReflectionReport{}, fmt.Errorf("run %s finding %s has unsafe file path %q", view.Manifest.ID, finding.ID, finding.File)
				}
				id := findingIdentity{runID: view.Manifest.ID, findingID: finding.ID}
				if finding.File != "" {
					if findingFiles[id] == nil {
						findingFiles[id] = map[string]bool{}
					}
					findingFiles[id][finding.File] = true
				}
				if finding.RecurringKey != "" {
					group := findingGroups[finding.RecurringKey]
					if group == nil {
						group = newProposalGroup("recurring_finding", finding.RecurringKey)
						findingGroups[finding.RecurringKey] = group
					}
					findingEvidence := evidence
					findingEvidence.FindingID, findingEvidence.File = finding.ID, finding.File
					group.add(occurrenceIdentity{findingIdentity: id}, findingEvidence)
				}
			}
			if event.Kind == "checkpoint" && event.FailureSignature != "" {
				group := failureGroups[event.FailureSignature]
				if group == nil {
					group = newProposalGroup("recurring_failure", event.FailureSignature)
					failureGroups[event.FailureSignature] = group
				}
				group.add(occurrenceIdentity{
					findingIdentity: findingIdentity{runID: view.Manifest.ID}, sequence: event.Sequence,
				}, evidence)
				for _, finding := range event.Findings {
					if finding.File != "" {
						group.files[finding.File] = true
					}
				}
			}
		}
	}
	for _, group := range findingGroups {
		for id := range group.seen {
			for file := range findingFiles[id.findingIdentity] {
				group.files[file] = true
			}
		}
	}
	for _, groups := range []map[string]*proposalGroup{findingGroups, failureGroups} {
		for _, group := range groups {
			if len(group.evidence) < opts.MinOccurrences || opts.CrossRunOnly && len(group.runs) < opts.MinOccurrences {
				continue
			}
			files := make([]string, 0, len(group.files))
			for file := range group.files {
				files = append(files, file)
			}
			sort.Strings(files)
			digest := sha256.Sum256([]byte(group.kind + ":" + group.key))
			proposal := StructuralProposal{
				ProposalID: "R8-" + hex.EncodeToString(digest[:])[:8],
				Kind:       group.kind, Key: group.key,
				Occurrences: len(group.evidence), DistinctRuns: len(group.runs),
				AffectedFiles: files, Evidence: group.evidence,
				RequiresHumanPolicyApproval: true, PromotionGate: PromotionGateHumanPolicy,
				RecommendedAction: "Propose one structural fix for the linked recurrence, preserving evidence and obtaining the required review and approval.",
			}
			if len(files) > 0 {
				classification, err := ClassifyChangePaths(files)
				if err != nil {
					return ReflectionReport{}, err
				}
				proposal.RequiresHumanPolicyApproval = classification.RequiresHumanPolicyApproval
				proposal.PromotionGate = classification.PromotionGate
			}
			report.Proposals = append(report.Proposals, proposal)
		}
	}
	sort.Slice(report.Proposals, func(i, j int) bool {
		a, b := report.Proposals[i], report.Proposals[j]
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		if a.DistinctRuns != b.DistinctRuns {
			return a.DistinctRuns > b.DistinctRuns
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Key < b.Key
	})
	return report, nil
}

func CollectReflection(store *runlog.Store, opts ReflectOptions) (ReflectionReport, error) {
	views, err := collectViews(store)
	if err != nil {
		return ReflectionReport{}, err
	}
	return Reflect(views, opts)
}
