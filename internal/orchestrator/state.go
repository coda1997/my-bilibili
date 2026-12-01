package orchestrator

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const (
	StateStatusRunning        = "running"
	StateStatusAwaitingReview = "awaiting-independent-review"
	StateStatusReviewed       = "reviewed"
	StateStatusNeedsHuman     = "needs-human"
	StateStatusFailed         = "failed"
	TaskStatusPending         = "pending"
	TaskStatusRunning         = "running"
	TaskStatusCompleted       = "completed"
	TaskStatusHalted          = "halted"
	TaskStatusFailed          = "failed"
)

type TaskState struct {
	Status               string `json:"status"`
	Wave                 int    `json:"wave"`
	WorktreeRel          string `json:"worktree_rel"`
	TaskCommit           string `json:"task_commit"`
	IntegratedCommit     string `json:"integrated_commit"`
	Attempts             int    `json:"attempts"`
	LastFailureSignature string `json:"last_failure_signature"`
}

type State struct {
	SchemaVersion        int                  `json:"schema_version"`
	RunID                string               `json:"run_id"`
	SpecID               string               `json:"spec_id"`
	SpecPath             string               `json:"spec_path"`
	SpecSHA256           string               `json:"spec_sha256"`
	TasksSHA256          string               `json:"tasks_sha256"`
	BaseCommit           string               `json:"base_commit"`
	CurrentHead          string               `json:"current_head"`
	Status               string               `json:"status"`
	Tasks                map[string]TaskState `json:"tasks"`
	ReviewPacketEvidence string               `json:"review_packet_evidence"`
	UpdatedAt            time.Time            `json:"updated_at"`
}

var stateRunIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$`)

func StatePath(root, runID string) (string, error) {
	if !stateRunIDPattern.MatchString(runID) {
		return "", errors.New("invalid orchestrator run ID")
	}
	path, err := gitCheckedPath(root, ".agent/orchestrator/"+runID+".json", false)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return "", errors.New("orchestrator state must be a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return path, nil
}

func StateExists(root, runID string) (bool, error) {
	path, err := StatePath(root, runID)
	if err != nil {
		return false, err
	}
	_, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func LoadState(root, runID string) (State, error) {
	path, err := StatePath(root, runID)
	if err != nil {
		return State{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return State{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return State{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return State{}, err
	}
	if !info.Mode().IsRegular() || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return State{}, errors.New("orchestrator state changed or is not a regular file")
	}
	var st State
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&st); err != nil {
		return State{}, fmt.Errorf("decode orchestrator state: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return State{}, errors.New("orchestrator state must contain exactly one JSON object")
	}
	if st.RunID != runID {
		return State{}, errors.New("orchestrator state run ID mismatch")
	}
	if err := stateValidate(st); err != nil {
		return State{}, err
	}
	return st, nil
}

func SaveState(root string, st State) error {
	if err := stateValidate(st); err != nil {
		return err
	}
	path, err := StatePath(root, st.RunID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if _, err := StatePath(root, st.RunID); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(st); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	if _, err := StatePath(root, st.RunID); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func stateValidate(st State) error {
	if st.SchemaVersion != 1 || !stateRunIDPattern.MatchString(st.RunID) {
		return errors.New("invalid orchestrator state schema or run ID")
	}
	switch st.Status {
	case StateStatusRunning, StateStatusAwaitingReview, StateStatusReviewed, StateStatusNeedsHuman, StateStatusFailed:
	default:
		return fmt.Errorf("invalid orchestrator state status %q", st.Status)
	}
	for id, task := range st.Tasks {
		if id == "" || task.Wave < 0 || task.Attempts < 0 {
			return fmt.Errorf("invalid orchestrator task state %q", id)
		}
		switch task.Status {
		case TaskStatusPending, TaskStatusRunning, TaskStatusCompleted, TaskStatusHalted, TaskStatusFailed:
		default:
			return fmt.Errorf("invalid task status %q", task.Status)
		}
	}
	return nil
}
