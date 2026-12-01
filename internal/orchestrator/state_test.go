package orchestrator

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func stateTestValue() State {
	return State{
		SchemaVersion: 1, RunID: "20261201T120000Z-012345abcdef",
		SpecID: "0032-go-dag-orchestrator", SpecPath: "specs/0032-go-dag-orchestrator",
		SpecSHA256: strings.Repeat("a", 64), TasksSHA256: strings.Repeat("b", 64),
		BaseCommit: strings.Repeat("c", 40), CurrentHead: strings.Repeat("d", 40),
		Status: StateStatusRunning,
		Tasks: map[string]TaskState{"ORC-002": {
			Status: TaskStatusCompleted, Wave: 0, WorktreeRel: ".agent/worktrees/task",
			TaskCommit: strings.Repeat("e", 40), IntegratedCommit: strings.Repeat("f", 40),
			Attempts: 2, LastFailureSignature: "prior-failure",
		}},
		ReviewPacketEvidence: "evidence/review.md", UpdatedAt: time.Date(2026, 12, 1, 12, 0, 0, 123, time.UTC),
	}
}

func TestStateRoundTrip(t *testing.T) {
	root, st := t.TempDir(), stateTestValue()
	if exists, err := StateExists(root, st.RunID); err != nil || exists {
		t.Fatalf("initial StateExists = %v, %v", exists, err)
	}
	if _, err := LoadState(root, st.RunID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing LoadState = %v", err)
	}
	if err := SaveState(root, st); err != nil {
		t.Fatal(err)
	}
	if exists, err := StateExists(root, st.RunID); err != nil || !exists {
		t.Fatalf("StateExists = %v, %v", exists, err)
	}
	loaded, err := LoadState(root, st.RunID)
	if err != nil || !reflect.DeepEqual(loaded, st) {
		t.Fatalf("LoadState = %+v, %v; want %+v", loaded, err, st)
	}
	path, err := StatePath(root, st.RunID)
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(root)
	if path != filepath.Join(resolved, ".agent", "orchestrator", st.RunID+".json") {
		t.Fatalf("StatePath = %q", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	wantFields := []string{"schema_version", "run_id", "spec_id", "spec_path", "spec_sha256", "tasks_sha256", "base_commit", "current_head", "status", "tasks", "review_packet_evidence", "updated_at"}
	if len(fields) != len(wantFields) {
		t.Fatalf("state JSON fields = %s", raw)
	}
	for _, key := range wantFields {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing JSON field %q", key)
		}
	}
	for _, status := range []string{StateStatusAwaitingReview, StateStatusReviewed, StateStatusNeedsHuman, StateStatusFailed} {
		st.Status = status
		if err := SaveState(root, st); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadState(root, st.RunID)
		if err != nil || !reflect.DeepEqual(loaded, st) {
			t.Fatalf("replacement LoadState = %+v, %v", loaded, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("temporary state files remain: %v, %v", entries, err)
	}
}

func TestStateAtomicReplacement(t *testing.T) {
	root, st := t.TempDir(), stateTestValue()
	if err := SaveState(root, st); err != nil {
		t.Fatal(err)
	}
	// Concurrent readers must see either complete snapshot, never partial JSON.
	var wg sync.WaitGroup
	done, failures := make(chan struct{}), make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			loaded, err := LoadState(root, st.RunID)
			if err != nil {
				// A replacement between Lstat and Open is safely rejected by
				// the inode check; retrying reads is the caller's choice.
				if strings.Contains(err.Error(), "state changed") {
					continue
				}
				select {
				case failures <- err:
				default:
				}
				return
			}
			if loaded.Status != StateStatusRunning && loaded.Status != StateStatusReviewed {
				select {
				case failures <- errors.New("reader observed partial state"):
				default:
				}
				return
			}
		}
	}()
	for i := 0; i < 20; i++ {
		next := st
		if i%2 == 0 {
			next.Status = StateStatusReviewed
		}
		if err := SaveState(root, next); err != nil {
			close(done)
			wg.Wait()
			t.Fatal(err)
		}
	}
	close(done)
	wg.Wait()
	select {
	case err := <-failures:
		t.Fatal(err)
	default:
	}
}

func TestStateSymlinkAndNonRegularRejection(t *testing.T) {
	for _, kind := range []string{".agent", ".agent/orchestrator", "file", "dangling-file", "directory", "ancestor-file"} {
		t.Run(kind, func(t *testing.T) {
			root, st := t.TempDir(), stateTestValue()
			path, err := StatePath(root, st.RunID)
			if err != nil {
				t.Fatal(err)
			}
			target := path
			if strings.HasPrefix(kind, ".agent") {
				target = filepath.Join(root, filepath.FromSlash(kind))
			} else if kind == "ancestor-file" {
				target = filepath.Join(root, ".agent")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "directory":
				err = os.Mkdir(target, 0o700)
			case "ancestor-file":
				err = os.WriteFile(target, []byte("not a directory"), 0o600)
			default:
				destination := t.TempDir()
				if kind == "file" || kind == "dangling-file" {
					destination = filepath.Join(destination, "state.json")
					if kind == "file" {
						if err := os.WriteFile(destination, []byte("protected"), 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := os.Symlink(destination, target); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := StatePath(root, st.RunID); err == nil {
				t.Fatal("StatePath accepted unsafe path")
			}
			if _, err := StateExists(root, st.RunID); err == nil {
				t.Fatal("StateExists accepted unsafe path")
			}
			if _, err := LoadState(root, st.RunID); err == nil {
				t.Fatal("LoadState accepted unsafe path")
			}
			if err := SaveState(root, st); err == nil {
				t.Fatal("SaveState accepted unsafe path")
			}
		})
	}
}

func TestStateStrictJSON(t *testing.T) {
	for _, kind := range []string{"unknown", "unknown-task-field", "trailing-object", "trailing-garbage", "schema", "run-id", "null", "truncated", "invalid-status"} {
		t.Run(kind, func(t *testing.T) {
			root, st := t.TempDir(), stateTestValue()
			if err := SaveState(root, st); err != nil {
				t.Fatal(err)
			}
			path, _ := StatePath(root, st.RunID)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data := string(raw)
			switch kind {
			case "unknown":
				data = strings.Replace(data, `"schema_version":1`, `"schema_version":1,"surprise":true`, 1)
			case "unknown-task-field":
				data = strings.Replace(data, `"wave":0`, `"wave":0,"surprise":true`, 1)
			case "trailing-object":
				data += "{}"
			case "trailing-garbage":
				data += "garbage"
			case "schema":
				data = strings.Replace(data, `"schema_version":1`, `"schema_version":2`, 1)
			case "run-id":
				data = strings.Replace(data, st.RunID, "20261201T120000Z-ffffffffffff", 1)
			case "null":
				data = "null"
			case "truncated":
				data = "{"
			case "invalid-status":
				data = strings.Replace(data, `"status":"running"`, `"status":"approved"`, 1)
			}
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadState(root, st.RunID); err == nil {
				t.Fatalf("accepted %s JSON: %s", kind, data)
			}
		})
	}
}

func TestStateInvalidRunID(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"", "../escape", "20261201T120000Z-ABCDEF012345", "20261201T120000Z-012345abcde", "20261201T120000Z-012345abcdef.json", "20261201T120000Z-012345abcdef\n"} {
		if _, err := StatePath(root, id); err == nil {
			t.Fatalf("accepted run ID %q", id)
		}
		if _, err := StateExists(root, id); err == nil {
			t.Fatalf("StateExists accepted run ID %q", id)
		}
		if _, err := LoadState(root, id); err == nil {
			t.Fatalf("LoadState accepted run ID %q", id)
		}
		st := stateTestValue()
		st.RunID = id
		if err := SaveState(root, st); err == nil {
			t.Fatalf("SaveState accepted run ID %q", id)
		}
	}
}

func TestStateInvalidSavePreservesSnapshot(t *testing.T) {
	for _, kind := range []string{"schema", "status", "task-status", "wave", "attempts", "task-id"} {
		t.Run(kind, func(t *testing.T) {
			root, good := t.TempDir(), stateTestValue()
			if err := SaveState(root, good); err != nil {
				t.Fatal(err)
			}
			bad := stateTestValue()
			task := bad.Tasks["ORC-002"]
			switch kind {
			case "schema":
				bad.SchemaVersion = 2
			case "status":
				bad.Status = "approved"
			case "task-status":
				task.Status = "unknown"
			case "wave":
				task.Wave = -1
			case "attempts":
				task.Attempts = -1
			case "task-id":
				bad.Tasks[""] = task
			}
			bad.Tasks["ORC-002"] = task
			if err := SaveState(root, bad); err == nil {
				t.Fatal("saved invalid state")
			}
			loaded, err := LoadState(root, good.RunID)
			if err != nil || !reflect.DeepEqual(loaded, good) {
				t.Fatalf("failed save changed persisted state: %+v, %v", loaded, err)
			}
		})
	}
}
