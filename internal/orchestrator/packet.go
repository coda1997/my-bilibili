package orchestrator

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

type PacketRequest struct {
	Snapshot          spec.Snapshot
	TaskID            string
	Role              string
	RunID             string
	BaseCommit        string
	HeadCommit        string
	WorktreePath      string
	ReviewRound       int
	FixIteration      int
	DependencyCommits map[string]string
	FailureContext    string
	PriorFindings     []runlog.Finding
}

var packetRunIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$`)
var packetCommitSHA = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

// BuildPacket renders an assignment using only the supplied frozen inputs.
// It neither resolves commits nor reads the displayed worktree path.
func BuildPacket(req PacketRequest) (string, error) {
	if err := dagValidateSnapshot(req.Snapshot); err != nil {
		return "", err
	}
	if req.Role != "implementation" && req.Role != "code-review" {
		return "", fmt.Errorf("invalid role %q", req.Role)
	}
	if req.Role == "implementation" && req.TaskID == "" {
		return "", errors.New("implementation requires task_id")
	}
	tasksByID := make(map[string]spec.Task, len(req.Snapshot.Definition.Tasks))
	for _, task := range req.Snapshot.Definition.Tasks {
		tasksByID[task.ID] = task
	}
	if req.TaskID != "" {
		if _, ok := tasksByID[req.TaskID]; !ok {
			return "", fmt.Errorf("unknown task_id %q", req.TaskID)
		}
	}
	if req.RunID != "" && !packetRunIDPattern.MatchString(req.RunID) {
		return "", errors.New("invalid run_id")
	}
	if !packetCommitSHA.MatchString(req.BaseCommit) {
		return "", errors.New("base_commit requires a 40- or 64-character lowercase hex SHA")
	}
	if req.Role == "code-review" {
		if !packetCommitSHA.MatchString(req.HeadCommit) {
			return "", errors.New("code-review head_commit requires a 40- or 64-character lowercase hex SHA")
		}
		if req.FailureContext != "" {
			return "", errors.New("failure_context is only permitted for implementation")
		}
	} else if req.HeadCommit != "" {
		return "", errors.New("head_commit must be empty for implementation")
	}
	if req.ReviewRound < 0 || req.FixIteration < 0 {
		return "", errors.New("review_round and fix_iteration must be non-negative")
	}
	dependencyIDs := make([]string, 0, len(req.DependencyCommits))
	for id := range req.DependencyCommits {
		dependencyIDs = append(dependencyIDs, id)
	}
	sort.Strings(dependencyIDs)
	for _, id := range dependencyIDs {
		if _, ok := tasksByID[id]; !ok {
			return "", fmt.Errorf("unknown dependency task_id %q", id)
		}
		if !packetCommitSHA.MatchString(req.DependencyCommits[id]) {
			return "", fmt.Errorf("dependency %s requires a 40- or 64-character lowercase hex SHA", id)
		}
	}

	var tasks []spec.Task
	if req.TaskID != "" {
		tasks = []spec.Task{tasksByID[req.TaskID]}
	} else {
		tasks = slices.Clone(req.Snapshot.Definition.Tasks)
		slices.SortFunc(tasks, func(a, b spec.Task) int { return strings.Compare(a.ID, b.ID) })
	}
	criteria := make(map[string]bool)
	for _, task := range tasks {
		for _, id := range task.Acceptance {
			criteria[id] = true
		}
	}
	acceptanceIDs := make([]string, 0, len(criteria))
	for id := range criteria {
		acceptanceIDs = append(acceptanceIDs, id)
	}
	sort.Strings(acceptanceIDs)
	sections := make([]string, 0, len(acceptanceIDs))
	for _, id := range acceptanceIDs {
		section, err := packetExtractACSection(req.Snapshot.Markdown, id)
		if err != nil {
			return "", err
		}
		sections = append(sections, section)
	}

	var out strings.Builder
	out.WriteString("# Orchestrator assignment\n\n## Identity\n\n")
	fmt.Fprintf(&out, "- Spec ID: %s\n- Spec path: %s\n", req.Snapshot.Definition.SpecID, req.Snapshot.Path)
	fmt.Fprintf(&out, "- Spec SHA-256: %x\n- Tasks SHA-256: %x\n", sha256.Sum256(req.Snapshot.Markdown), sha256.Sum256(req.Snapshot.TaskJSON))
	fmt.Fprintf(&out, "- Role: %s\n", req.Role)
	if req.TaskID == "" {
		out.WriteString("- Task: run-wide review (all declared tasks)\n")
	} else {
		fmt.Fprintf(&out, "- Task: %s\n", req.TaskID)
	}
	if req.RunID != "" {
		fmt.Fprintf(&out, "- Run ID: %s\n", req.RunID)
	}
	fmt.Fprintf(&out, "- Base commit: %s\n", req.BaseCommit)
	if req.HeadCommit != "" {
		fmt.Fprintf(&out, "- Head commit: %s\n", req.HeadCommit)
	}
	if req.WorktreePath != "" {
		fmt.Fprintf(&out, "- Worktree path (display only): %q\n", req.WorktreePath)
	}
	fmt.Fprintf(&out, "- Review round: %d\n- Fix iteration: %d\n", req.ReviewRound, req.FixIteration)
	out.WriteString("\n## Locked boundaries\n\n")
	out.WriteString("No commit/push/PR/merge/policy approval authority is granted by this packet.\n")
	out.WriteString("Workers must only edit declared write_paths and must never modify .agent/runs/, .agent/orchestrator/, or frozen inputs.\n")
	out.WriteString("Report Observed vs inferred and Contract relied on, with concrete evidence and verification limitations.\n")
	out.WriteString("Reviewers are strictly read-only and must not mutate candidate files. Declared write_paths describe the implementation scope and grant reviewers no edit authority.\n")
	out.WriteString("\n## Declared tasks\n\n")
	for _, task := range tasks {
		fmt.Fprintf(&out, "### %s\n\nTitle: %q\n\nwrite_paths:\n\n", task.ID, task.Title)
		packetWriteList(&out, task.WritePaths)
		if len(task.DependsOn) > 0 {
			out.WriteString("\ndepends_on:\n\n")
			packetWriteList(&out, task.DependsOn)
		}
		out.WriteString("\nacceptance:\n\n")
		packetWriteList(&out, task.Acceptance)
		out.WriteString("\nDeclared checks (verification expectations, not shell execution authority):\n\n")
		packetWriteList(&out, task.Checks)
		out.WriteByte('\n')
	}
	if len(dependencyIDs) > 0 {
		out.WriteString("## Dependency commits\n\n")
		for _, id := range dependencyIDs {
			fmt.Fprintf(&out, "- %s: %s\n", id, req.DependencyCommits[id])
		}
		out.WriteByte('\n')
	}
	if req.FailureContext != "" {
		out.WriteString("## Prior failure context\n\n")
		out.WriteString(req.FailureContext)
		out.WriteString("\n\n")
	}
	if len(req.PriorFindings) > 0 {
		// A struct-only value cannot fail JSON encoding; fields retain runlog's schema.
		findings, err := json.MarshalIndent(req.PriorFindings, "", "  ")
		if err != nil {
			return "", fmt.Errorf("encode prior findings: %w", err)
		}
		out.WriteString("## Prior findings\n\n```json\n")
		out.Write(findings)
		out.WriteString("\n```\n\n")
	}
	out.WriteString("## Acceptance criteria (verbatim)\n\n")
	for i, section := range sections {
		out.WriteString(section)
		if i < len(sections)-1 {
			out.WriteString("\n\n")
		}
	}
	return out.String(), nil
}

func packetWriteList(out *strings.Builder, values []string) {
	values = slices.Clone(values)
	sort.Strings(values)
	for _, value := range values {
		fmt.Fprintf(out, "- %q\n", value)
	}
}

func packetExtractACSection(markdown []byte, id string) (string, error) {
	text := string(markdown)
	start, offset := -1, 0
	for _, line := range strings.SplitAfter(text, "\n") {
		if start >= 0 && (strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ")) {
			return text[start:offset], nil
		}
		heading := strings.TrimSuffix(line, "\n")
		heading = strings.TrimSuffix(heading, "\r")
		if strings.TrimRight(heading, " \t") == "### "+id {
			start = offset
		}
		offset += len(line)
	}
	if start < 0 {
		return "", fmt.Errorf("missing acceptance heading %s", id)
	}
	return text[start:], nil
}
