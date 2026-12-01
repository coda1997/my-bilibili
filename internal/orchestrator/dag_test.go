package orchestrator

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"my-bilibili/internal/spec"
)

func dagTestSnapshot(t *testing.T) spec.Snapshot {
	t.Helper()
	// Deliberately reverse declaration order, and include a root independent of
	// the diamond so a serial ready-queue traversal would produce wrong waves.
	snapshot := spec.Snapshot{
		Path:     "specs/test",
		Markdown: []byte("# Test\n\n### TEST-AC-01\nObservable outcome.\n"),
		Definition: spec.Definition{SchemaVersion: 1, SpecID: "test", Tasks: []spec.Task{
			{ID: "D", DependsOn: []string{"C", "B"}},
			{ID: "C", DependsOn: []string{"A"}},
			{ID: "B", DependsOn: []string{"A"}},
			{ID: "Z"},
			{ID: "A"},
		}},
	}
	for i := range snapshot.Definition.Tasks {
		task := &snapshot.Definition.Tasks[i]
		task.Title = "Task " + task.ID
		task.WritePaths = []string{"internal/" + strings.ToLower(task.ID)}
		task.Acceptance = []string{"TEST-AC-01"}
		task.Checks = []string{"go test ./..."}
	}
	dagTestEncode(t, &snapshot)
	return snapshot
}

func dagTestEncode(t *testing.T, snapshot *spec.Snapshot) {
	t.Helper()
	data, err := json.Marshal(snapshot.Definition)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.TaskJSON = data
}

func TestBuildPlanDiamondOrderingAndDigests(t *testing.T) {
	snapshot := dagTestSnapshot(t)
	wantWaves := []Wave{{Index: 0, TaskIDs: []string{"A", "Z"}}, {Index: 1, TaskIDs: []string{"B", "C"}}, {Index: 2, TaskIDs: []string{"D"}}}
	plan, err := BuildPlan(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Waves, wantWaves) {
		t.Fatalf("waves = %+v, want %+v", plan.Waves, wantWaves)
	}
	want := fmt.Sprintf(`{"spec_id":"test","spec_path":"specs/test","spec_sha256":"%x","tasks_sha256":"%x","waves":[{"index":0,"task_ids":["A","Z"]},{"index":1,"task_ids":["B","C"]},{"index":2,"task_ids":["D"]}]}`, sha256.Sum256(snapshot.Markdown), sha256.Sum256(snapshot.TaskJSON))
	for range 20 {
		got, err := BuildPlan(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("plan JSON = %s, want %s", data, want)
		}
	}

	// Hash raw frozen bytes, including otherwise insignificant whitespace.
	snapshot.Markdown = append(snapshot.Markdown, '\n')
	snapshot.TaskJSON = append(snapshot.TaskJSON, ' ', '\n')
	changed, err := BuildPlan(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if changed.SpecSHA256 == plan.SpecSHA256 || changed.TasksSHA256 == plan.TasksSHA256 {
		t.Fatal("digests did not bind exact frozen bytes")
	}
}

func TestBuildPlanRejectsInvalidSnapshots(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*spec.Snapshot)
		want string
	}{
		{"empty JSON", func(s *spec.Snapshot) { s.TaskJSON = nil }, "decode"},
		{"unknown field", func(s *spec.Snapshot) { s.TaskJSON = append([]byte(`{"extra":true,`), s.TaskJSON[1:]...) }, "unknown field"},
		{"unknown task field", func(s *spec.Snapshot) {
			s.TaskJSON = []byte(strings.Replace(string(s.TaskJSON), `"id":"D"`, `"id":"D","extra":true`, 1))
		}, "unknown field"},
		{"trailing object", func(s *spec.Snapshot) { s.TaskJSON = append(s.TaskJSON, []byte(` {}`)...) }, "exactly one"},
		{"trailing scalar", func(s *spec.Snapshot) { s.TaskJSON = append(s.TaskJSON, []byte(` true`)...) }, "exactly one"},
		{"trailing malformed data", func(s *spec.Snapshot) { s.TaskJSON = append(s.TaskJSON, '!') }, "exactly one"},
		{"array", func(s *spec.Snapshot) { s.TaskJSON = []byte(`[]`) }, "decode"},
		{"null", func(s *spec.Snapshot) { s.TaskJSON = []byte(`null`) }, "does not match"},
		{"mismatched definition", func(s *spec.Snapshot) { s.Definition.Tasks[0].Title = "Changed" }, "does not match"},
		{"cycle", func(s *spec.Snapshot) { s.Definition.Tasks[4].DependsOn = []string{"D"}; dagTestEncode(t, s) }, "cycle"},
		{"unknown dependency", func(s *spec.Snapshot) { s.Definition.Tasks[0].DependsOn = []string{"missing"}; dagTestEncode(t, s) }, "unknown task"},
		{"duplicate dependency", func(s *spec.Snapshot) { s.Definition.Tasks[0].DependsOn = []string{"B", "B"}; dagTestEncode(t, s) }, "duplicate dependency"},
		{"overlap", func(s *spec.Snapshot) { s.Definition.Tasks[1].WritePaths = []string{"internal/b"}; dagTestEncode(t, s) }, "overlap"},
		{"case insensitive subtree", func(s *spec.Snapshot) {
			s.Definition.Tasks[1].WritePaths = []string{"INTERNAL/B/child.go"}
			dagTestEncode(t, s)
		}, "overlap"},
		{"bad schema", func(s *spec.Snapshot) { s.Definition.SchemaVersion = 2; dagTestEncode(t, s) }, "schema_version"},
		{"empty tasks", func(s *spec.Snapshot) { s.Definition.Tasks = nil; dagTestEncode(t, s) }, "nonempty tasks"},
		{"missing acceptance", func(s *spec.Snapshot) { s.Markdown = []byte("# No AC") }, "acceptance headings"},
		{"invalid write path", func(s *spec.Snapshot) { s.Definition.Tasks[0].WritePaths = []string{"../outside"}; dagTestEncode(t, s) }, "unsafe write path"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := dagTestSnapshot(t)
			tt.edit(&snapshot)
			plan, err := BuildPlan(snapshot)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !reflect.DeepEqual(plan, Plan{}) {
				t.Fatalf("BuildPlan = %+v, %v; want zero plan and %q", plan, err, tt.want)
			}
		})
	}
}

func TestBuildPlanInvalidSpecPath(t *testing.T) {
	for _, path := range []string{"", ".", "../test", "/tmp/test", "specs//test", `specs\test`, "specs/CON", "specs/test\nnext"} {
		t.Run(path, func(t *testing.T) {
			snapshot := dagTestSnapshot(t)
			snapshot.Path = path
			if _, err := BuildPlan(snapshot); err == nil || !strings.Contains(err.Error(), "snapshot path") {
				t.Fatalf("accepted path %q: %v", path, err)
			}
		})
	}
}

func TestBuildPlanDefinitionEquality(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*spec.Definition)
	}{
		{"schema", func(d *spec.Definition) { d.SchemaVersion++ }},
		{"spec id", func(d *spec.Definition) { d.SpecID = "other" }},
		{"task count", func(d *spec.Definition) { d.Tasks = d.Tasks[:4] }},
		{"task order", func(d *spec.Definition) { d.Tasks[0], d.Tasks[1] = d.Tasks[1], d.Tasks[0] }},
		{"id", func(d *spec.Definition) { d.Tasks[0].ID = "other" }},
		{"title", func(d *spec.Definition) { d.Tasks[0].Title = "other" }},
		{"dependencies", func(d *spec.Definition) { d.Tasks[0].DependsOn = []string{"B", "C"} }},
		{"paths", func(d *spec.Definition) { d.Tasks[0].WritePaths = []string{"other"} }},
		{"acceptance", func(d *spec.Definition) { d.Tasks[0].Acceptance = []string{"OTHER-AC-01"} }},
		{"checks", func(d *spec.Definition) { d.Tasks[0].Checks = []string{"other"} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := dagTestSnapshot(t)
			tt.edit(&snapshot.Definition)
			if _, err := BuildPlan(snapshot); err == nil || !strings.Contains(err.Error(), "does not match") {
				t.Fatalf("definition mismatch not rejected: %v", err)
			}
		})
	}
	t.Run("nil and empty slices are equal", func(t *testing.T) {
		snapshot := dagTestSnapshot(t)
		snapshot.Definition.Tasks[4].DependsOn = []string{}
		if _, err := BuildPlan(snapshot); err != nil {
			t.Fatal(err)
		}
	})
}

func TestBuildPlanWaveScopeInvariant(t *testing.T) {
	for _, tt := range []struct {
		left, right string
		overlap     bool
	}{
		{"internal/a", "INTERNAL/A", true},
		{"internal/a", "INTERNAL/A/file.go", true},
		{"internal/a/file.go", "INTERNAL/A", true},
		{"internal/a", "internal/ab", false},
		{"internal/a/one.go", "internal/a/two.go", false},
	} {
		t.Run(tt.left+"/"+tt.right, func(t *testing.T) {
			tasks := map[string]spec.Task{
				"A": {WritePaths: []string{"unrelated/a", tt.left}},
				"B": {WritePaths: []string{"unrelated/b", tt.right}},
			}
			// Exercise the explicit guard independently of spec.Validate.
			err := dagValidateWave([]string{"A", "B"}, tasks)
			if (err != nil) != tt.overlap {
				t.Fatalf("wave overlap = %v, want %v", err, tt.overlap)
			}
		})
	}
}

func TestBuildPlanOrderedOverlapAndInputPreservation(t *testing.T) {
	snapshot := dagTestSnapshot(t)
	snapshot.Definition.Tasks[0].WritePaths = []string{"INTERNAL/A/subtree"}
	dagTestEncode(t, &snapshot)
	before, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(snapshot); err != nil {
		t.Fatalf("transitively ordered overlap rejected: %v", err)
	}
	after, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("BuildPlan mutated its input")
	}
}
