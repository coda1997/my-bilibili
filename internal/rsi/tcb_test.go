package rsi

import (
	"reflect"
	"strings"
	"testing"
)

func TestClassifyChangePathsCanonicalBoundary(t *testing.T) {
	subtrees := []string{
		"internal/check", "internal/spec", "internal/runlog", "internal/orchestrator",
		"internal/rsi", "internal/architecture", "cmd/dev", "evals", ".github",
		".agents/skills/independent-review", ".claude/skills/independent-review",
		".agents/skills/verify-my-bilibili", ".claude/skills/verify-my-bilibili",
		".agents/skills/my-bilibili-architecture", ".claude/skills/my-bilibili-architecture",
	}
	files := []string{
		"AGENTS.md", ".claude/settings.json", ".claude/settings.local.json",
		"docs/workflow.md", "docs/agent-convergence.md", "docs/pull-requests.md",
		"docs/testing.md", "go.mod", "go.sum",
		".github/copilot-instructions.md", ".agents/skills/independent-review/SKILL.md",
		".claude/skills/independent-review/SKILL.md", ".agents/skills/verify-my-bilibili/SKILL.md",
		".claude/skills/verify-my-bilibili/SKILL.md", ".agents/skills/my-bilibili-architecture/SKILL.md",
		".claude/skills/my-bilibili-architecture/SKILL.md", "evals/suite.json",
	}
	for _, subtree := range subtrees {
		files = append(files, subtree, subtree+"/nested/x.go")
	}
	for _, path := range files {
		for _, variant := range []string{path, strings.ToUpper(path)} {
			t.Run(variant, func(t *testing.T) {
				got, err := ClassifyChangePaths([]string{variant})
				want := ChangeClassification{
					TCBPaths: []string{variant}, MutablePaths: []string{},
					RequiresHumanPolicyApproval: true, PromotionGate: PromotionGateHumanPolicy,
				}
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("ClassifyChangePaths(%q) = %+v, %v; want %+v", variant, got, err, want)
				}
			})
		}
	}
	// Prefix lookalikes and children of exact-file rules remain mutable.
	mutable := []string{
		"internal/catalog/x.go", ".agents/skills/fix/SKILL.md", "docs/templates/spec.md",
		"specs/0033/spec.md", "internal/checker/x.go", "cmd/developer/x.go", "evalsuite.json",
		".github-extra/x", ".agents/skills/independent-review-extra/SKILL.md",
		".claude/skills/independent-review-extra/SKILL.md",
		".agents/skills/verify-my-bilibili-extra/SKILL.md",
		".claude/skills/verify-my-bilibili-extra/SKILL.md",
		".agents/skills/my-bilibili-architecture-extra/SKILL.md",
		".claude/skills/my-bilibili-architecture-extra/SKILL.md",
		".claude/settings.json/x", ".claude/settings.local.json/x",
		"docs/testing.md/x", "go.mod.backup",
	}
	for _, subtree := range subtrees {
		mutable = append(mutable, subtree+"-extra/x.go")
	}
	for _, path := range mutable {
		t.Run(path, func(t *testing.T) {
			got, err := ClassifyChangePaths([]string{path})
			if err != nil || got.RequiresHumanPolicyApproval || got.PromotionGate != PromotionGateMutableEligible ||
				!reflect.DeepEqual(got.TCBPaths, []string{}) || !reflect.DeepEqual(got.MutablePaths, []string{path}) {
				t.Fatalf("mutable %q = %+v, %v", path, got, err)
			}
		})
	}
}

func TestClassifyChangePathsMixedSortedUniqueAndEmpty(t *testing.T) {
	paths := []string{"internal/catalog/z.go", "go.mod", "AGENTS.md", "go.mod", "internal/catalog/a.go", "internal/catalog/z.go"}
	before := append([]string(nil), paths...)
	got, err := ClassifyChangePaths(paths)
	want := ChangeClassification{
		TCBPaths: []string{"AGENTS.md", "go.mod"}, MutablePaths: []string{"internal/catalog/a.go", "internal/catalog/z.go"},
		RequiresHumanPolicyApproval: true, PromotionGate: PromotionGateHumanPolicy,
	}
	if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(paths, before) {
		t.Fatalf("classification = %+v, %v; paths = %v; want %+v", got, err, paths, want)
	}
	assertJSONKeys(t, got, "tcb_paths", "mutable_paths", "requires_human_policy_approval", "promotion_gate")
	for _, paths := range [][]string{nil, {}} {
		got, err := ClassifyChangePaths(paths)
		if err != nil || got.TCBPaths == nil || got.MutablePaths == nil || got.RequiresHumanPolicyApproval || got.PromotionGate != PromotionGateMutableEligible {
			t.Fatalf("empty classification = %+v, %v", got, err)
		}
	}
}

func TestClassifyChangePathsRejectsUnsafePaths(t *testing.T) {
	for _, path := range unsafeRSIPaths() {
		t.Run(path, func(t *testing.T) {
			got, err := ClassifyChangePaths([]string{"internal/catalog/x.go", path, "go.mod"})
			if err == nil || !reflect.DeepEqual(got, ChangeClassification{}) {
				t.Fatalf("unsafe %q produced a partial classification: %+v, %v", path, got, err)
			}
		})
	}
}

func unsafeRSIPaths() []string {
	return []string{
		"", ".", "..", "../go.mod", "/go.mod", "internal/../go.mod", "internal/./x.go",
		`internal\check\x.go`, "C:/go.mod", "a//b", "a/", "a/*", "a/[b]", "a/?.go",
		"a/CON.txt", "a/nul", "a/x.", "a/ x.go", "a/x.go ", "a/x\n.go", "a/\x00.go",
	}
}
