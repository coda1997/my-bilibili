package orchestrator

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

func packetTestRequest(t *testing.T) PacketRequest {
	t.Helper()
	snapshot := spec.Snapshot{
		Path: "specs/packet-test",
		Markdown: []byte("# Packet test\n\nPreamble excluded.\n\n" +
			"### TEST-AC-02\nSecond criterion.\n\n#### Details\nKeep this nested heading.\n\n" +
			"## Separate section\nUnrelated prose excluded.\n\n" +
			"### TEST-AC-01\t \r\nFirst criterion.  \r\n\r\n- Preserve spacing and 中文.\r\n"),
		Definition: spec.Definition{SchemaVersion: 1, SpecID: "packet-test", Tasks: []spec.Task{
			{ID: "T2", Title: "Second task", DependsOn: []string{"T1"}, WritePaths: []string{"internal/z.go", "internal/b.go"}, Acceptance: []string{"TEST-AC-02", "TEST-AC-01"}, Checks: []string{"go test ./internal/b", "go test ./internal/z"}},
			{ID: "T1", Title: "First task", WritePaths: []string{"internal/a.go"}, Acceptance: []string{"TEST-AC-01"}, Checks: []string{"go test ./internal/a"}},
		}},
	}
	packetTestEncode(t, &snapshot)
	return PacketRequest{Snapshot: snapshot, TaskID: "T2", Role: "implementation", BaseCommit: strings.Repeat("a", 40)}
}

func packetTestEncode(t *testing.T, snapshot *spec.Snapshot) {
	t.Helper()
	data, err := json.Marshal(snapshot.Definition)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.TaskJSON = data
}

func packetTestContains(t *testing.T, packet string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(packet, fragment) {
			t.Errorf("packet missing %q:\n%s", fragment, packet)
		}
	}
}

func TestBuildPacketImplementation(t *testing.T) {
	req := packetTestRequest(t)
	req.RunID = "20261201T080000Z-012345abcdef"
	req.WorktreePath = "/nonexistent/worktree with spaces"
	req.ReviewRound, req.FixIteration = 2, 1
	req.DependencyCommits = map[string]string{"T2": strings.Repeat("c", 64), "T1": strings.Repeat("b", 40)}
	req.FailureContext = "Previous scope check failed.\nKeep the change within declared paths."
	req.PriorFindings = []runlog.Finding{{ID: "CR-01", Tier: "BLOCKING", BlockingClass: 4, Severity: "P1", File: "internal/b.go", RecurringKey: "scope", Disposition: "open"}}
	packet, err := BuildPacket(req)
	if err != nil {
		t.Fatal(err)
	}
	packetTestContains(t, packet,
		"- Spec ID: packet-test", "- Spec path: specs/packet-test", "- Role: implementation", "- Task: T2",
		fmt.Sprintf("- Spec SHA-256: %x", sha256.Sum256(req.Snapshot.Markdown)),
		fmt.Sprintf("- Tasks SHA-256: %x", sha256.Sum256(req.Snapshot.TaskJSON)),
		"- Run ID: "+req.RunID, "- Base commit: "+req.BaseCommit,
		`- Worktree path (display only): "/nonexistent/worktree with spaces"`,
		"- Review round: 2\n- Fix iteration: 1", `### T2`, `Title: "Second task"`,
		"write_paths:\n\n- \"internal/b.go\"\n- \"internal/z.go\"", "depends_on:\n\n- \"T1\"",
		"go test ./internal/b", "go test ./internal/z",
		"No commit/push/PR/merge/policy approval authority is granted by this packet.",
		"Workers must only edit declared write_paths", "must never modify .agent/runs/, .agent/orchestrator/, or frozen inputs",
		"Observed vs inferred", "Contract relied on", "Reviewers are strictly read-only and must not mutate candidate files.",
		"## Dependency commits\n\n- T1: "+strings.Repeat("b", 40)+"\n- T2: "+strings.Repeat("c", 64),
		req.FailureContext,
	)
	findings, err := json.MarshalIndent(req.PriorFindings, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	packetTestContains(t, packet, "## Prior findings\n\n```json\n"+string(findings)+"\n```")
	if strings.Contains(packet, "### T1\n") || strings.Contains(packet, "internal/a.go") || strings.Contains(packet, "Head commit:") {
		t.Fatal("single-task packet included another task's scope or a head commit")
	}
}

func TestBuildPacketReviewSingleTaskAndRunWide(t *testing.T) {
	for _, taskID := range []string{"T1", ""} {
		t.Run("task="+taskID, func(t *testing.T) {
			req := packetTestRequest(t)
			req.Role, req.TaskID = "code-review", taskID
			req.BaseCommit, req.HeadCommit = strings.Repeat("1", 64), strings.Repeat("f", 40)
			req.ReviewRound = 1
			packet, err := BuildPacket(req)
			if err != nil {
				t.Fatal(err)
			}
			packetTestContains(t, packet, "- Role: code-review", "- Base commit: "+req.BaseCommit, "- Head commit: "+req.HeadCommit,
				"Reviewers are strictly read-only and must not mutate candidate files.", "grant reviewers no edit authority", "### T1\n", `"internal/a.go"`)
			if taskID != "" {
				if strings.Contains(packet, "### T2\n") || strings.Contains(packet, "### TEST-AC-02") {
					t.Fatal("single-task review included unrelated task or acceptance")
				}
				return
			}
			packetTestContains(t, packet, "run-wide review (all declared tasks)", "### T2\n", `"internal/b.go"`, `"internal/z.go"`, "### TEST-AC-01", "### TEST-AC-02")
			if strings.Index(packet, "### T1\n") > strings.Index(packet, "### T2\n") ||
				strings.Index(packet, "### TEST-AC-01") > strings.Index(packet, "### TEST-AC-02") {
				t.Fatal("run-wide task or acceptance sections are not sorted")
			}
			if strings.Count(packet, "### TEST-AC-01") != 1 {
				t.Fatal("run-wide review duplicated shared acceptance section")
			}
		})
	}
}

func TestBuildPacketVerbatimAcceptance(t *testing.T) {
	req := packetTestRequest(t)
	packet, err := BuildPacket(req)
	if err != nil {
		t.Fatal(err)
	}
	first := "### TEST-AC-01\t \r\nFirst criterion.  \r\n\r\n- Preserve spacing and 中文.\r\n"
	second := "### TEST-AC-02\nSecond criterion.\n\n#### Details\nKeep this nested heading.\n\n"
	want := "## Acceptance criteria (verbatim)\n\n" + first + "\n\n" + second
	if !strings.HasSuffix(packet, want) {
		t.Fatalf("verbatim acceptance suffix differs:\n%q\nwant:\n%q", packet, want)
	}
	for _, excluded := range []string{"Preamble excluded.", "Separate section", "Unrelated prose excluded."} {
		if strings.Contains(packet, excluded) {
			t.Errorf("included unrelated text %q", excluded)
		}
	}
}

func TestBuildPacketAcceptanceSectionBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name, text, want string
	}{
		{"next h3", "intro\n### TEST-AC-01\nKeep\n### OTHER-AC-02\nDrop", "### TEST-AC-01\nKeep\n"},
		{"next h2", "### TEST-AC-01\nKeep\n## End\nDrop", "### TEST-AC-01\nKeep\n"},
		{"h4 stays", "### TEST-AC-01\n#### Nested\nKeep", "### TEST-AC-01\n#### Nested\nKeep"},
		{"EOF heading", "### TEST-AC-01", "### TEST-AC-01"},
		{"CRLF", "### TEST-AC-01 \t\r\nKeep \r\n## End\r\n", "### TEST-AC-01 \t\r\nKeep \r\n"},
		{"heading prefix", "### TEST-AC-010\nWrong\n### TEST-AC-01\nRight", "### TEST-AC-01\nRight"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			section, err := packetExtractACSection([]byte(tt.text), "TEST-AC-01")
			if err != nil || section != tt.want {
				t.Fatalf("section = %q, %v; want %q", section, err, tt.want)
			}
		})
	}
	if _, err := packetExtractACSection([]byte("### TEST-AC-010\nWrong"), "TEST-AC-01"); err == nil {
		t.Fatal("accepted missing exact AC heading")
	}
}

func TestBuildPacketRejectsInvalidRequests(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*PacketRequest)
		want string
	}{
		{"role", func(r *PacketRequest) { r.Role = "controller" }, "invalid role"},
		{"empty role", func(r *PacketRequest) { r.Role = "" }, "invalid role"},
		{"missing task", func(r *PacketRequest) { r.TaskID = "" }, "requires task_id"},
		{"unknown task", func(r *PacketRequest) { r.TaskID = "unknown" }, "unknown task_id"},
		{"unknown review task", func(r *PacketRequest) { r.Role = "code-review"; r.TaskID = "unknown" }, "unknown task_id"},
		{"run id", func(r *PacketRequest) { r.RunID = "20261201T080000Z-ABCDEF012345" }, "invalid run_id"},
		{"empty base", func(r *PacketRequest) { r.BaseCommit = "" }, "base_commit"},
		{"flag base", func(r *PacketRequest) { r.BaseCommit = "--help" }, "base_commit"},
		{"symbolic base", func(r *PacketRequest) { r.BaseCommit = "HEAD" }, "base_commit"},
		{"uppercase base", func(r *PacketRequest) { r.BaseCommit = strings.Repeat("A", 40) }, "base_commit"},
		{"short base", func(r *PacketRequest) { r.BaseCommit = strings.Repeat("a", 39) }, "base_commit"},
		{"long base", func(r *PacketRequest) { r.BaseCommit = strings.Repeat("a", 65) }, "base_commit"},
		{"base with newline", func(r *PacketRequest) { r.BaseCommit += "\n" }, "base_commit"},
		{"implementation head", func(r *PacketRequest) { r.HeadCommit = strings.Repeat("b", 40) }, "head_commit must be empty"},
		{"missing review head", func(r *PacketRequest) { r.Role = "code-review" }, "head_commit"},
		{"flag review head", func(r *PacketRequest) { r.Role = "code-review"; r.HeadCommit = "--all" }, "head_commit"},
		{"review failure context", func(r *PacketRequest) {
			r.Role = "code-review"
			r.HeadCommit = strings.Repeat("b", 40)
			r.FailureContext = "previous failure"
		}, "failure_context"},
		{"negative review round", func(r *PacketRequest) { r.ReviewRound = -1 }, "non-negative"},
		{"negative fix iteration", func(r *PacketRequest) { r.FixIteration = -1 }, "non-negative"},
		{"unknown dependency", func(r *PacketRequest) { r.DependencyCommits = map[string]string{"unknown": strings.Repeat("b", 40)} }, "unknown dependency"},
		{"empty dependency id", func(r *PacketRequest) { r.DependencyCommits = map[string]string{"": strings.Repeat("b", 40)} }, "unknown dependency"},
		{"invalid dependency SHA", func(r *PacketRequest) { r.DependencyCommits = map[string]string{"T1": "--help"} }, "dependency T1 requires"},
		{"mismatched TaskJSON", func(r *PacketRequest) { r.Snapshot.Definition.Tasks[0].Title = "Changed" }, "does not match"},
		{"unknown JSON field", func(r *PacketRequest) {
			r.Snapshot.TaskJSON = append([]byte(`{"extra":true,`), r.Snapshot.TaskJSON[1:]...)
		}, "unknown field"},
		{"multiple JSON objects", func(r *PacketRequest) { r.Snapshot.TaskJSON = append(r.Snapshot.TaskJSON, []byte(` {}`)...) }, "exactly one"},
		{"trailing garbage", func(r *PacketRequest) { r.Snapshot.TaskJSON = append(r.Snapshot.TaskJSON, '!') }, "exactly one"},
		{"missing AC heading", func(r *PacketRequest) {
			r.Snapshot.Markdown = []byte(strings.Replace(string(r.Snapshot.Markdown), "### TEST-AC-02", "### TEST-AC-020", 1))
		}, "acceptance"},
		{"invalid spec path", func(r *PacketRequest) { r.Snapshot.Path = "../packet-test" }, "snapshot path"},
		{"invalid spec", func(r *PacketRequest) { r.Snapshot.Definition.SchemaVersion = 2; packetTestEncode(t, &r.Snapshot) }, "schema_version"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := packetTestRequest(t)
			tt.edit(&req)
			packet, err := BuildPacket(req)
			if err == nil || !strings.Contains(err.Error(), tt.want) || packet != "" {
				t.Fatalf("BuildPacket = %q, %v; want empty packet and %q", packet, err, tt.want)
			}
		})
	}
}

func TestBuildPacketSHAAndRunIDValidation(t *testing.T) {
	for _, sha := range []string{strings.Repeat("a", 40), strings.Repeat("0", 64)} {
		req := packetTestRequest(t)
		req.Role, req.HeadCommit, req.BaseCommit = "code-review", sha, sha
		req.DependencyCommits = map[string]string{"T1": sha}
		if _, err := BuildPacket(req); err != nil {
			t.Fatalf("valid SHA %q: %v", sha, err)
		}
	}
	for _, sha := range []string{"", strings.Repeat("b", 41), strings.Repeat("B", 64), strings.Repeat("g", 40), " " + strings.Repeat("b", 40), strings.Repeat("b", 64) + "\n"} {
		t.Run("sha="+sha, func(t *testing.T) {
			for _, field := range []string{"base", "head", "dependency"} {
				req := packetTestRequest(t)
				switch field {
				case "base":
					req.BaseCommit = sha
				case "head":
					req.Role, req.HeadCommit = "code-review", sha
				case "dependency":
					req.DependencyCommits = map[string]string{"T1": sha}
				}
				if _, err := BuildPacket(req); err == nil {
					t.Errorf("accepted %s SHA %q", field, sha)
				}
			}
		})
	}
	for _, id := range []string{"20261201T080000Z-012345abcde", "20261201T080000Z-012345abcdef0", "20261201t080000Z-012345abcdef", "20261201T080000Z-012345abcdeg", "20261201T080000Z-012345abcdef\n"} {
		req := packetTestRequest(t)
		req.RunID = id
		if _, err := BuildPacket(req); err == nil {
			t.Errorf("accepted run id %q", id)
		}
	}
}

func TestBuildPacketDeterministicAndPreservesInputs(t *testing.T) {
	req := packetTestRequest(t)
	req.Role, req.TaskID, req.HeadCommit = "code-review", "", strings.Repeat("b", 64)
	req.DependencyCommits = map[string]string{"T2": strings.Repeat("c", 40), "T1": strings.Repeat("d", 40)}
	req.PriorFindings = []runlog.Finding{{ID: "CR-02", Tier: "ADVISORY"}, {ID: "CR-01", Tier: "ADVISORY"}}
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	want, err := BuildPacket(req)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if i%2 == 0 {
			req.DependencyCommits = map[string]string{"T1": strings.Repeat("d", 40), "T2": strings.Repeat("c", 40)}
		} else {
			req.DependencyCommits = map[string]string{"T2": strings.Repeat("c", 40), "T1": strings.Repeat("d", 40)}
		}
		got, err := BuildPacket(req)
		if err != nil || got != want {
			t.Fatalf("packet differs across identical requests: %v", err)
		}
	}
	after, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("BuildPacket mutated its inputs")
	}
}
