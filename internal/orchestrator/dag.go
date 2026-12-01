package orchestrator

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"my-bilibili/internal/spec"
)

type Wave struct {
	Index   int      `json:"index"`
	TaskIDs []string `json:"task_ids"`
}

type Plan struct {
	SpecID      string `json:"spec_id"`
	SpecPath    string `json:"spec_path"`
	SpecSHA256  string `json:"spec_sha256"`
	TasksSHA256 string `json:"tasks_sha256"`
	Waves       []Wave `json:"waves"`
}

// BuildPlan validates frozen inputs and layers tasks into their earliest waves.
// It does not read or modify the filesystem or Git state.
func BuildPlan(snapshot spec.Snapshot) (Plan, error) {
	if err := dagValidateSnapshot(snapshot); err != nil {
		return Plan{}, err
	}

	tasks := make(map[string]spec.Task, len(snapshot.Definition.Tasks))
	indegree := make(map[string]int, len(snapshot.Definition.Tasks))
	dependents := make(map[string][]string, len(snapshot.Definition.Tasks))
	var ready []string
	for _, task := range snapshot.Definition.Tasks {
		tasks[task.ID] = task
		indegree[task.ID] = len(task.DependsOn)
		if len(task.DependsOn) == 0 {
			ready = append(ready, task.ID)
		}
		for _, dep := range task.DependsOn {
			dependents[dep] = append(dependents[dep], task.ID)
		}
	}

	plan := Plan{
		SpecID:      snapshot.Definition.SpecID,
		SpecPath:    snapshot.Path,
		SpecSHA256:  fmt.Sprintf("%x", sha256.Sum256(snapshot.Markdown)),
		TasksSHA256: fmt.Sprintf("%x", sha256.Sum256(snapshot.TaskJSON)),
	}
	planned := 0
	for len(ready) > 0 {
		sort.Strings(ready)
		if err := dagValidateWave(ready, tasks); err != nil {
			return Plan{}, err
		}
		plan.Waves = append(plan.Waves, Wave{Index: len(plan.Waves), TaskIDs: ready})
		planned += len(ready)
		var next []string
		for _, id := range ready {
			for _, dependent := range dependents[id] {
				indegree[dependent]--
				if indegree[dependent] == 0 {
					next = append(next, dependent)
				}
			}
		}
		ready = next
	}
	if planned != len(tasks) {
		return Plan{}, errors.New("task graph has a cycle")
	}
	return plan, nil
}

func dagValidateSnapshot(snapshot spec.Snapshot) error {
	decoded, err := dagDecodeStrictDefinition(snapshot.TaskJSON)
	if err != nil {
		return err
	}
	if !dagDefinitionsEqual(decoded, snapshot.Definition) {
		return errors.New("snapshot TaskJSON does not match Definition")
	}
	if err := spec.Validate(snapshot.Definition, snapshot.Markdown); err != nil {
		return err
	}
	if !spec.ValidPath(snapshot.Path) {
		return errors.New("invalid snapshot path")
	}
	return nil
}

func dagDecodeStrictDefinition(data []byte) (spec.Definition, error) {
	var def spec.Definition
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&def); err != nil {
		return spec.Definition{}, fmt.Errorf("decode frozen tasks.json: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return spec.Definition{}, errors.New("frozen tasks.json must contain exactly one JSON object")
	}
	return def, nil
}

// Match runlog's equality rules, including equivalence of nil and empty slices.
func dagDefinitionsEqual(a, b spec.Definition) bool {
	if a.SchemaVersion != b.SchemaVersion || a.SpecID != b.SpecID || len(a.Tasks) != len(b.Tasks) {
		return false
	}
	for i := range a.Tasks {
		ta, tb := a.Tasks[i], b.Tasks[i]
		if ta.ID != tb.ID || ta.Title != tb.Title ||
			!slices.Equal(ta.DependsOn, tb.DependsOn) ||
			!slices.Equal(ta.WritePaths, tb.WritePaths) ||
			!slices.Equal(ta.Acceptance, tb.Acceptance) ||
			!slices.Equal(ta.Checks, tb.Checks) {
			return false
		}
	}
	return true
}

func dagValidateWave(ids []string, tasks map[string]spec.Task) error {
	for i, left := range ids {
		for _, right := range ids[i+1:] {
			for _, a := range tasks[left].WritePaths {
				for _, b := range tasks[right].WritePaths {
					a, b := strings.ToLower(a), strings.ToLower(b)
					if a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
						return fmt.Errorf("same-wave tasks %s and %s overlap at %s / %s", left, right, a, b)
					}
				}
			}
		}
	}
	return nil
}
