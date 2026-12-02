package rsi

import (
	"fmt"
	"sort"
	"strings"

	"my-bilibili/internal/spec"
)

const (
	PromotionGateHumanPolicy     = "requires-human-policy-approval"
	PromotionGateMutableEligible = "mutable-layer-eligible"
)

type ChangeClassification struct {
	TCBPaths                    []string `json:"tcb_paths"`
	MutablePaths                []string `json:"mutable_paths"`
	RequiresHumanPolicyApproval bool     `json:"requires_human_policy_approval"`
	PromotionGate               string   `json:"promotion_gate"`
}

// ClassifyChangePaths applies the canonical trust boundary to literal repository paths.
func ClassifyChangePaths(paths []string) (ChangeClassification, error) {
	report := ChangeClassification{
		TCBPaths:      []string{},
		MutablePaths:  []string{},
		PromotionGate: PromotionGateMutableEligible,
	}
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if !spec.ValidPath(path) {
			return ChangeClassification{}, fmt.Errorf("unsafe change path %q", path)
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		if isTCBPath(path) {
			report.TCBPaths = append(report.TCBPaths, path)
		} else {
			report.MutablePaths = append(report.MutablePaths, path)
		}
	}
	sort.Strings(report.TCBPaths)
	sort.Strings(report.MutablePaths)
	report.RequiresHumanPolicyApproval = len(report.TCBPaths) > 0
	if report.RequiresHumanPolicyApproval {
		report.PromotionGate = PromotionGateHumanPolicy
	}
	return report, nil
}

func isTCBPath(path string) bool {
	path = strings.ToLower(path)
	for _, prefix := range []string{
		"internal/check", "internal/spec", "internal/runlog", "internal/orchestrator",
		"internal/rsi", "internal/architecture", "cmd/dev", "evals", ".github",
		".agents/skills/independent-review", ".claude/skills/independent-review",
		".agents/skills/verify-my-bilibili", ".claude/skills/verify-my-bilibili",
		".agents/skills/my-bilibili-architecture", ".claude/skills/my-bilibili-architecture",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	switch path {
	case "agents.md", ".claude/settings.json", ".claude/settings.local.json",
		"docs/workflow.md", "docs/agent-convergence.md", "docs/pull-requests.md",
		"docs/testing.md", "go.mod", "go.sum":
		return true
	default:
		return false
	}
}
