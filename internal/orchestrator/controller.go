package orchestrator

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"my-bilibili/internal/check"
	"my-bilibili/internal/runlog"
	"my-bilibili/internal/spec"
)

const (
	ReviewerModeHandoff = "handoff"
	ReviewerModeCommand = "command"
	DefaultWorktreeRoot = ".agent/worktrees"
)

type CheckFunc func(ctx context.Context, dir string, out io.Writer, race bool) error

type Controller struct {
	Root       string
	Store      *runlog.Store
	Worker     Runner
	Reviewer   Runner
	Check      CheckFunc
	gitAdminMu sync.Mutex
	stateMu    sync.Mutex
}

func NewController(root string, store *runlog.Store, worker, reviewer Runner, checkFn CheckFunc) *Controller {
	if checkFn == nil {
		checkFn = check.Run
	}
	return &Controller{Root: root, Store: store, Worker: worker, Reviewer: reviewer, Check: checkFn}
}

type RunOptions struct {
	SpecPath      string
	RunID         string
	MaxParallel   int
	WorktreeRoot  string
	ReviewerMode  string
	Timeout       time.Duration
	Resume        bool
	KeepWorktrees bool
	Race          bool
}

type RunSummary struct {
	RunID                  string               `json:"run_id"`
	SpecID                 string               `json:"spec_id"`
	SpecPath               string               `json:"spec_path"`
	Status                 string               `json:"status"`
	BaseCommit             string               `json:"base_commit"`
	CurrentHead            string               `json:"current_head"`
	WavesCompleted         int                  `json:"waves_completed"`
	ReviewPacketEvidence   string               `json:"review_packet_evidence"`
	ReviewerReportEvidence string               `json:"reviewer_report_evidence"`
	Message                string               `json:"message"`
	Tasks                  map[string]TaskState `json:"tasks"`
}

// NormalizeFailureSignature produces a stable, bounded runlog signature.
func NormalizeFailureSignature(raw string) string {
	normalized := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '_'
		}
		return r
	}, raw))
	if normalized == "" {
		return "unknown-failure"
	}
	if len(normalized) <= 200 {
		return normalized
	}
	end := 183
	for !utf8.RuneStart(normalized[end]) {
		end--
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(normalized)))
	return strings.TrimRightFunc(normalized[:end], unicode.IsSpace) + "-" + digest[:16]
}

func controllerBudget(view runlog.View, key string) runlog.BudgetStatus {
	if budget, ok := view.Budgets[key]; ok {
		return budget
	}
	return runlog.BudgetStatus{AllowedFixIterations: runlog.DefaultMaxFixIterations, AllowedReviewRounds: runlog.DefaultMaxReviewRounds}
}

func controllerNilRunner(r Runner) bool {
	if r == nil {
		return true
	}
	value := reflect.ValueOf(r)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}

func controllerIdentity(r Runner) (string, bool) {
	if identified, ok := r.(interface{ Identity() string }); ok {
		return identified.Identity(), true
	}
	if executable, ok := r.(*ExecRunner); ok {
		return executable.Spec.Identity(), true
	}
	return "", false
}

func (c *Controller) Execute(ctx context.Context, opts RunOptions) (RunSummary, error) {
	if c == nil || strings.TrimSpace(c.Root) == "" || c.Store == nil || controllerNilRunner(c.Worker) {
		return RunSummary{}, errors.New("controller requires root, store, and worker")
	}
	if opts.MaxParallel == 0 {
		opts.MaxParallel = 1
	}
	if opts.WorktreeRoot == "" {
		opts.WorktreeRoot = DefaultWorktreeRoot
	}
	if opts.ReviewerMode == "" {
		opts.ReviewerMode = ReviewerModeHandoff
	}
	if opts.MaxParallel < 1 || opts.Timeout < 0 || !spec.ValidPath(opts.SpecPath) || !stateRunIDPattern.MatchString(opts.RunID) {
		return RunSummary{}, errors.New("invalid spec path, run ID, parallelism, or timeout")
	}
	if _, err := ValidateWorktreeRoot(c.Root, opts.WorktreeRoot); err != nil {
		return RunSummary{}, err
	}
	switch opts.ReviewerMode {
	case ReviewerModeHandoff:
	case ReviewerModeCommand:
		if controllerNilRunner(c.Reviewer) {
			return RunSummary{}, errors.New("command review requires a reviewer")
		}
		workerID, workerOK := controllerIdentity(c.Worker)
		reviewerID, reviewerOK := controllerIdentity(c.Reviewer)
		if workerOK && reviewerOK && workerID == reviewerID {
			return RunSummary{}, errors.New("worker and reviewer command identities must differ")
		}
	default:
		return RunSummary{}, errors.New("invalid reviewer mode")
	}
	view, err := c.controllerRead(opts.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	if view.Status != "running" || view.Manifest.SchemaVersion != 2 {
		return RunSummary{}, errors.New("orchestration requires an open schema v2 run")
	}
	snapshot, err := spec.Load(c.Root, opts.SpecPath)
	if err != nil {
		return RunSummary{}, err
	}
	plan, err := BuildPlan(snapshot)
	if err != nil {
		return RunSummary{}, err
	}
	if plan.SpecID != view.Manifest.SpecID || plan.SpecSHA256 != view.Manifest.SpecSHA256 || plan.TasksSHA256 != view.Manifest.TasksSHA256 {
		return RunSummary{}, errors.New("current spec does not match frozen run inputs")
	}
	head, err := EnsureCleanRepo(ctx, c.Root)
	if err != nil {
		return RunSummary{}, err
	}
	st := State{SchemaVersion: 1, RunID: opts.RunID, SpecID: plan.SpecID, SpecPath: plan.SpecPath, SpecSHA256: plan.SpecSHA256, TasksSHA256: plan.TasksSHA256, BaseCommit: head, CurrentHead: head, Status: StateStatusRunning, Tasks: make(map[string]TaskState)}
	if opts.Resume {
		st, err = LoadState(c.Root, opts.RunID)
		if err != nil {
			return RunSummary{}, err
		}
		if st.RunID != opts.RunID || st.SpecID != plan.SpecID || st.SpecPath != plan.SpecPath || st.SpecSHA256 != plan.SpecSHA256 || st.TasksSHA256 != plan.TasksSHA256 || len(st.Tasks) != len(snapshot.Definition.Tasks) {
			return RunSummary{}, errors.New("resume state does not match frozen run")
		}
		ancestor, ancestryErr := IsAncestor(ctx, c.Root, st.CurrentHead, head)
		if ancestryErr != nil || !ancestor {
			return RunSummary{}, errors.Join(errors.New("control HEAD diverged from saved state"), ancestryErr)
		}
		allCompleted := true
		for _, wave := range plan.Waves {
			for _, id := range wave.TaskIDs {
				task, ok := st.Tasks[id]
				if !ok || task.Wave != wave.Index {
					return RunSummary{}, errors.New("resume task graph mismatch")
				}
				if task.Status != TaskStatusCompleted {
					allCompleted = false
					continue
				}
				ancestor, err := IsAncestor(ctx, c.Root, task.IntegratedCommit, head)
				if err != nil || !ancestor {
					return RunSummary{}, errors.Join(fmt.Errorf("completed task %s is not integrated in HEAD", id), err)
				}
			}
		}
		for id, budget := range view.Budgets {
			if budget.FailureHalted {
				st.Status = StateStatusNeedsHuman
				err := fmt.Errorf("R4 repeated-failure halt for %s requires human override", id)
				noteErr := c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: err.Error()})
				return c.controllerFinish(st, plan, err.Error(), errors.Join(err, noteErr))
			}
		}
		if allCompleted && st.CurrentHead == head && (st.Status == StateStatusReviewed || (st.Status == StateStatusAwaitingReview && opts.ReviewerMode == ReviewerModeHandoff)) {
			return c.controllerSummary(st, plan, view, ""), nil
		}
		for _, wave := range plan.Waves {
			for _, id := range wave.TaskIDs {
				if st.Tasks[id].Status != TaskStatusCompleted {
					if err := c.controllerRemove(ctx, opts, controllerTaskName(opts.RunID, id)); err != nil {
						return RunSummary{}, err
					}
				}
			}
		}
		st.CurrentHead, st.Status = head, StateStatusRunning
	} else {
		exists, err := StateExists(c.Root, opts.RunID)
		if err != nil {
			return RunSummary{}, err
		}
		if exists {
			return RunSummary{}, errors.New("orchestrator state exists; use resume")
		}
		for _, wave := range plan.Waves {
			for _, id := range wave.TaskIDs {
				st.Tasks[id] = TaskState{Status: TaskStatusPending, Wave: wave.Index}
			}
		}
	}
	if err := c.controllerSave(&st); err != nil {
		return RunSummary{}, err
	}
	tasks := make(map[string]spec.Task, len(snapshot.Definition.Tasks))
	for _, task := range snapshot.Definition.Tasks {
		tasks[task.ID] = task
	}
	for _, wave := range plan.Waves {
		if err := ctx.Err(); err != nil {
			return c.controllerFinish(st, plan, "execution canceled", err)
		}
		var pending []string
		for _, id := range wave.TaskIDs {
			if st.Tasks[id].Status != TaskStatusCompleted {
				pending = append(pending, id)
			}
		}
		if len(pending) == 0 {
			continue
		}
		waveBase := st.CurrentHead
		// Each goroutine owns its task value. Shared state and recorder I/O use stateMu.
		type outcome struct {
			id   string
			task TaskState
			err  error
		}
		results := make(chan outcome, len(pending))
		sem := make(chan struct{}, opts.MaxParallel)
		var workers sync.WaitGroup
	dispatch:
		for _, id := range pending {
			if ctx.Err() != nil {
				break
			}
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				break dispatch
			}
			if ctx.Err() != nil {
				<-sem
				break
			}
			c.stateMu.Lock()
			initial := st.Tasks[id]
			deps := make(map[string]string)
			for _, dep := range tasks[id].DependsOn {
				deps[dep] = st.Tasks[dep].IntegratedCommit
			}
			c.stateMu.Unlock()
			workers.Add(1)
			go func(id string, initial TaskState, deps map[string]string) {
				defer workers.Done()
				defer func() { <-sem }()
				task, err := c.controllerTask(ctx, opts, snapshot, tasks[id], waveBase, deps, initial, &st)
				results <- outcome{id: id, task: task, err: err}
			}(id, initial, deps)
		}
		workers.Wait()
		close(results)
		var waveErr error
		halted := false
		failed := false
		for result := range results {
			st.Tasks[result.id] = result.task
			waveErr = errors.Join(waveErr, result.err)
			halted = halted || result.task.Status == TaskStatusHalted
			failed = failed || result.task.Status == TaskStatusFailed
		}
		if ctx.Err() != nil || waveErr != nil {
			cleanupErr := c.controllerCleanup(opts, pending)
			if ctx.Err() != nil {
				waveErr = errors.Join(ctx.Err(), waveErr)
			} else if halted && !failed {
				st.Status = StateStatusNeedsHuman
			} else {
				st.Status = StateStatusFailed
			}
			var noteErr error
			if !halted {
				noteErr = c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: "Wave stopped before integration; inspect task evidence."})
			}
			return c.controllerFinish(st, plan, "wave stopped before integration", errors.Join(waveErr, cleanupErr, noteErr))
		}
		integrated := make(map[string]string)
		var integrationErr error
		failedTask := ""
		for _, id := range pending {
			c.gitAdminMu.Lock()
			integrated[id], integrationErr = CherryPickCommit(ctx, c.Root, st.Tasks[id].TaskCommit)
			c.gitAdminMu.Unlock()
			if integrationErr != nil {
				failedTask = id
				break
			}
		}
		var evidence []string
		if integrationErr == nil && len(pending) > 1 {
			path, checkErr, evidenceErr := c.controllerCheck(ctx, opts, c.Root, "wave-check-*.log")
			if path != "" {
				evidence = append(evidence, path)
			}
			integrationErr = errors.Join(checkErr, evidenceErr)
		}
		if integrationErr != nil {
			cleanupCtx, cancel := controllerCleanupContext()
			c.gitAdminMu.Lock()
			rollbackErr := ResetCheckoutHard(cleanupCtx, c.Root, waveBase)
			c.gitAdminMu.Unlock()
			cancel()
			if failedTask != "" {
				path, evidenceErr := c.controllerEvidence(opts.RunID, "integration-failure-*.log", []byte(integrationErr.Error()))
				integrationErr = errors.Join(integrationErr, evidenceErr)
				if path != "" {
					evidence = append(evidence, path)
				}
			}
			note := runlog.NoteOptions{Phase: "validation", Role: "controller", TaskID: failedTask, Message: "Wave integration failed; controller checkout rolled back to " + waveBase, Evidence: evidence}
			if failedTask != "" {
				note.FailureSignature = NormalizeFailureSignature("integration-conflict:" + failedTask)
			}
			noteErr := c.controllerNote(st, note)
			handoffErr := c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: "Wave halted after rollback to " + waveBase + "; task commits and worktrees retained for diagnosis."})
			st.Status, st.CurrentHead = StateStatusNeedsHuman, waveBase
			if rollbackErr != nil {
				st.Status = StateStatusFailed
			}
			// Integration failures retain the worktrees for diagnosis. Cancellation
			// instead follows the caller's explicit cleanup preference.
			var cleanupErr error
			if ctx.Err() != nil {
				cleanupErr = c.controllerCleanup(opts, pending)
			}
			return c.controllerFinish(st, plan, "wave integration rolled back", errors.Join(integrationErr, rollbackErr, noteErr, handoffErr, cleanupErr, ctx.Err()))
		}
		for _, id := range pending {
			task := st.Tasks[id]
			task.Status, task.IntegratedCommit = TaskStatusCompleted, integrated[id]
			st.Tasks[id] = task
			st.CurrentHead = integrated[id]
		}
		if err := c.controllerSave(&st); err != nil {
			st.Status = StateStatusFailed
			return c.controllerFinish(st, plan, "save integrated wave", err)
		}
		if err := c.controllerCleanup(opts, pending); err != nil {
			st.Status = StateStatusFailed
			return c.controllerFinish(st, plan, "clean completed worktrees", err)
		}
	}
	return c.controllerReview(ctx, opts, snapshot, plan, st)
}

func controllerTaskName(runID, taskID string) string { return "orch-" + runID + "-" + taskID }

func (c *Controller) controllerTask(ctx context.Context, opts RunOptions, snapshot spec.Snapshot, task spec.Task, base string, deps map[string]string, ts TaskState, st *State) (TaskState, error) {
	name := controllerTaskName(opts.RunID, task.ID)
	ts.WorktreeRel = opts.WorktreeRoot + "/" + name
	failureContext := ts.LastFailureSignature
	halt := func() (TaskState, error) {
		ts.Status = TaskStatusHalted
		err := fmt.Errorf("R4 task %s halted; human override required", task.ID)
		noteErr := c.controllerNote(State{RunID: opts.RunID, CurrentHead: base}, runlog.NoteOptions{Phase: "handoff", Role: "controller", TaskID: task.ID, Message: err.Error()})
		return ts, errors.Join(err, noteErr, c.controllerSetTask(st, task.ID, ts))
	}
	fail := func(err error) (TaskState, error) {
		ts.Status = TaskStatusFailed
		return ts, errors.Join(err, c.controllerSetTask(st, task.ID, ts))
	}
	for {
		if err := ctx.Err(); err != nil {
			return ts, err
		}
		view, err := c.controllerRead(opts.RunID)
		if err != nil {
			return fail(err)
		}
		budget := controllerBudget(view, task.ID)
		fixIter := 0
		if len(budget.FailureCounts) > 0 || budget.FixIterations > 0 {
			fixIter = budget.FixIterations + 1
		}
		if fixIter > 0 && (budget.FailureHalted || fixIter > budget.AllowedFixIterations) {
			return halt()
		}
		c.gitAdminMu.Lock()
		err = RemoveWorktree(ctx, c.Root, opts.WorktreeRoot, name)
		var wt string
		if err == nil {
			wt, err = CreateDetachedWorktree(ctx, c.Root, opts.WorktreeRoot, name, base)
		}
		c.gitAdminMu.Unlock()
		if err != nil {
			return fail(err)
		}
		ts.Status, ts.TaskCommit, ts.IntegratedCommit = TaskStatusRunning, "", ""
		ts.Attempts++
		if err := c.controllerSetTask(st, task.ID, ts); err != nil {
			return fail(err)
		}
		prompt, err := BuildPacket(PacketRequest{Snapshot: snapshot, TaskID: task.ID, Role: "implementation", RunID: opts.RunID, BaseCommit: base, WorktreePath: wt, FixIteration: fixIter, DependencyCommits: deps, FailureContext: failureContext})
		if err != nil {
			return fail(err)
		}
		started := time.Now()
		result, runErr := c.controllerRunAgent(ctx, c.Worker, AgentRequest{Role: "implementation", TaskID: task.ID, Workdir: wt, Prompt: prompt, Timeout: opts.Timeout})
		logPath, err := c.controllerEvidence(opts.RunID, "worker-"+task.ID+"-*.log", controllerAgentLog(result, runErr))
		if err != nil {
			return fail(err)
		}
		evidence := []string{logPath}
		if ctx.Err() != nil {
			return ts, ctx.Err()
		}
		signature := ""
		switch {
		case result.TimedOut:
			signature = NormalizeFailureSignature("worker-timeout:" + task.ID)
		case runErr != nil || result.ExitCode != 0:
			signature = NormalizeFailureSignature(fmt.Sprintf("worker-error:%s:%d", task.ID, result.ExitCode))
		default:
			paths, violations, scopeErr := VerifyWorktreeScope(ctx, wt, snapshot.Definition, task.ID, base)
			switch {
			case scopeErr != nil && len(violations) > 0:
				signature = NormalizeFailureSignature("scope-violation:" + task.ID + ":" + violations[0])
			case scopeErr != nil:
				signature = NormalizeFailureSignature("scope-violation:" + task.ID + ":unsafe-path")
			case len(paths) == 0:
				signature = NormalizeFailureSignature("worker-no-changes:" + task.ID)
			default:
				path, checkErr, evidenceErr := c.controllerCheck(ctx, opts, wt, "task-check-"+task.ID+"-*.log")
				if evidenceErr != nil {
					return fail(evidenceErr)
				}
				evidence = append(evidence, path)
				if checkErr != nil {
					step := "check"
					if prefix, _, ok := strings.Cut(checkErr.Error(), ":"); ok && strings.TrimSpace(prefix) != "" {
						step = strings.TrimSpace(prefix)
					}
					signature = NormalizeFailureSignature("check-failed:" + task.ID + ":" + step)
				}
			}
		}
		if ctx.Err() != nil {
			return ts, ctx.Err()
		}
		if signature == "" {
			ts.TaskCommit, err = CommitWorktreeChanges(ctx, wt, base, fmt.Sprintf("orch(%s/%s): %s", snapshot.Definition.SpecID, task.ID, task.Title))
			if err != nil {
				return fail(err)
			}
		}
		note := runlog.NoteOptions{Phase: "validation", Role: "controller", TaskID: task.ID, FixIteration: fixIter, FailureSignature: signature, DurationMS: time.Since(started).Milliseconds(), Evidence: evidence, Message: "Task passed scope and checks; commit ready for integration."}
		if signature != "" {
			note.Message = "Task validation failed: " + signature
		}
		if err := c.controllerNote(State{RunID: opts.RunID, CurrentHead: base}, note); err != nil {
			return fail(err)
		}
		ts.LastFailureSignature = signature
		if err := c.controllerSetTask(st, task.ID, ts); err != nil {
			return fail(err)
		}
		if signature == "" {
			return ts, nil
		}
		view, err = c.controllerRead(opts.RunID)
		if err != nil {
			return fail(err)
		}
		budget = controllerBudget(view, task.ID)
		if budget.FailureHalted || budget.FixIterations >= budget.AllowedFixIterations {
			return halt()
		}
		failureContext = "Previous attempt failed: " + signature + ". Evidence: " + strings.Join(evidence, ", ") + ". Recreate only the requested in-scope change from the frozen wave baseline."
	}
}

func (c *Controller) controllerReview(ctx context.Context, opts RunOptions, snapshot spec.Snapshot, plan Plan, st State) (RunSummary, error) {
	fail := func(message string, err error) (RunSummary, error) {
		st.Status = StateStatusFailed
		return c.controllerFinish(st, plan, message, err)
	}
	if err := ctx.Err(); err != nil {
		return c.controllerFinish(st, plan, "execution canceled", err)
	}
	request := PacketRequest{Snapshot: snapshot, Role: "code-review", RunID: opts.RunID, BaseCommit: st.BaseCommit, HeadCommit: st.CurrentHead}
	if opts.ReviewerMode == ReviewerModeHandoff {
		packet, err := BuildPacket(request)
		if err != nil {
			return fail("build review packet", err)
		}
		path, err := c.controllerEvidence(opts.RunID, "review-packet-*.md", []byte(packet))
		if err != nil {
			return fail("save review packet", err)
		}
		if err := c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: "Implementation integrated; awaiting independent review. Run remains open.", Evidence: []string{path}}); err != nil {
			return fail("record review handoff", err)
		}
		st.ReviewPacketEvidence, st.Status = path, StateStatusAwaitingReview
		return c.controllerFinish(st, plan, "", nil)
	}
	view, err := c.controllerRead(opts.RunID)
	if err != nil {
		return fail("read review budget", err)
	}
	budget := controllerBudget(view, runlog.RunScopeKey)
	round := budget.ReviewRounds + 1
	if round > budget.AllowedReviewRounds {
		st.Status = StateStatusNeedsHuman
		err := errors.New("R4 run review budget exhausted; human override required")
		noteErr := c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: err.Error()})
		return c.controllerFinish(st, plan, err.Error(), errors.Join(err, noteErr))
	}
	name := fmt.Sprintf("orch-%s-review-r%d", opts.RunID, round)
	c.gitAdminMu.Lock()
	err = RemoveWorktree(ctx, c.Root, opts.WorktreeRoot, name)
	var wt string
	if err == nil {
		wt, err = CreateDetachedWorktree(ctx, c.Root, opts.WorktreeRoot, name, st.CurrentHead)
	}
	c.gitAdminMu.Unlock()
	if err != nil {
		return fail("create reviewer worktree", err)
	}
	cleanup := func() error {
		if opts.KeepWorktrees {
			return nil
		}
		cleanupCtx, cancel := controllerCleanupContext()
		defer cancel()
		return c.controllerRemove(cleanupCtx, opts, name)
	}
	request.ReviewRound, request.WorktreePath = round, wt
	packet, err := BuildPacket(request)
	if err != nil {
		return fail("build review packet", errors.Join(err, cleanup()))
	}
	started := time.Now()
	result, runErr := c.controllerRunAgent(ctx, c.Reviewer, AgentRequest{Role: "code-review", Workdir: wt, Prompt: packet, Timeout: opts.Timeout})
	verifyCtx, cancel := controllerCleanupContext()
	mutationErr := VerifyWorktreeUnchanged(verifyCtx, wt, st.CurrentHead)
	cancel()
	if mutationErr != nil || runErr != nil || result.ExitCode != 0 || result.TimedOut || ctx.Err() != nil {
		message := "Reviewer command failed; no formal review round consumed."
		if mutationErr != nil {
			message = "Reviewer mutated the candidate; no formal review round consumed."
		}
		failure := errors.Join(mutationErr, runErr, ctx.Err())
		if failure == nil {
			failure = fmt.Errorf("reviewer exit code %d, timed_out=%t", result.ExitCode, result.TimedOut)
		}
		path, evidenceErr := c.controllerEvidence(opts.RunID, "review-failure-*.log", controllerAgentLog(result, failure))
		var evidence []string
		if path != "" {
			evidence = []string{path}
		}
		noteErr := c.controllerNote(st, runlog.NoteOptions{Phase: "validation", Role: "controller", Message: message, DurationMS: time.Since(started).Milliseconds(), Evidence: evidence})
		handoffErr := c.controllerNote(st, runlog.NoteOptions{Phase: "handoff", Role: "controller", Message: message})
		return fail(message, errors.Join(failure, evidenceErr, noteErr, handoffErr, cleanup()))
	}
	path, err := c.controllerEvidence(opts.RunID, "review-report-*.md", controllerAgentLog(result, nil))
	if err != nil {
		return fail("save review report", errors.Join(err, cleanup()))
	}
	if err := c.controllerNote(st, runlog.NoteOptions{Phase: "review", Role: "code-review", ReviewRound: round, Message: "Independent reviewer command completed; run remains open for human decision.", DurationMS: time.Since(started).Milliseconds(), Evidence: []string{path}}); err != nil {
		return fail("record independent review", errors.Join(err, cleanup()))
	}
	if err := cleanup(); err != nil {
		return fail("clean reviewer worktree", err)
	}
	st.Status = StateStatusReviewed
	return c.controllerFinish(st, plan, "", nil)
}

func (c *Controller) controllerRead(id string) (runlog.View, error) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.Store.Read(id)
}

func (c *Controller) controllerNote(st State, note runlog.NoteOptions) error {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.Store.NoteWithOptions(st.RunID, note, runlog.Source{Commit: st.CurrentHead})
}

func (c *Controller) controllerSave(st *State) error {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	st.UpdatedAt = time.Now().UTC()
	return SaveState(c.Root, *st)
}

func (c *Controller) controllerSetTask(st *State, id string, ts TaskState) error {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	st.Tasks[id] = ts
	st.UpdatedAt = time.Now().UTC()
	return SaveState(c.Root, *st)
}

func (c *Controller) controllerFinish(st State, plan Plan, message string, executionErr error) (RunSummary, error) {
	saveErr := c.controllerSave(&st)
	view, readErr := c.controllerRead(st.RunID)
	return c.controllerSummary(st, plan, view, message), errors.Join(executionErr, saveErr, readErr)
}

func (c *Controller) controllerSummary(st State, plan Plan, view runlog.View, message string) RunSummary {
	summary := RunSummary{RunID: st.RunID, SpecID: st.SpecID, SpecPath: st.SpecPath, Status: st.Status, BaseCommit: st.BaseCommit, CurrentHead: st.CurrentHead, ReviewPacketEvidence: st.ReviewPacketEvidence, Message: message, Tasks: st.Tasks}
	for _, wave := range plan.Waves {
		complete := true
		for _, id := range wave.TaskIDs {
			complete = complete && st.Tasks[id].Status == TaskStatusCompleted
		}
		if complete {
			summary.WavesCompleted++
		}
	}
	for _, event := range view.Events {
		if message == "" {
			summary.Message = event.Message
		}
		if event.Phase == "review" && event.Role == "code-review" {
			for _, evidence := range event.Evidence {
				if strings.HasPrefix(evidence.Path, "evidence/review-report-") {
					summary.ReviewerReportEvidence = evidence.Path
				}
			}
		}
	}
	return summary
}

func (c *Controller) controllerRemove(ctx context.Context, opts RunOptions, name string) error {
	c.gitAdminMu.Lock()
	defer c.gitAdminMu.Unlock()
	return RemoveWorktree(ctx, c.Root, opts.WorktreeRoot, name)
}

func controllerCleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func (c *Controller) controllerCleanup(opts RunOptions, ids []string) error {
	if opts.KeepWorktrees {
		return nil
	}
	ctx, cancel := controllerCleanupContext()
	defer cancel()
	var err error
	for _, id := range ids {
		err = errors.Join(err, c.controllerRemove(ctx, opts, controllerTaskName(opts.RunID, id)))
	}
	return err
}

func (c *Controller) controllerCheck(ctx context.Context, opts RunOptions, dir, pattern string) (string, error, error) {
	var output runnerCapture
	checkFn := c.Check
	if checkFn == nil {
		checkFn = check.Run
	}
	checkErr := checkFn(ctx, dir, &output, opts.Race)
	if checkErr != nil {
		_, _ = fmt.Fprintln(&output, checkErr)
	}
	path, evidenceErr := c.controllerEvidence(opts.RunID, pattern, output.data)
	return path, checkErr, evidenceErr
}

func (c *Controller) controllerEvidence(id, pattern string, data []byte) (string, error) {
	// Preserve readable lines while removing terminal/control sequences. Bound
	// after UTF-8 normalization as replacement runes can increase the byte count.
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, string(data))
	if len(text) > MaxCapturedBytes {
		end := MaxCapturedBytes
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	file, path, err := c.Store.CreateEvidence(id, pattern)
	if err != nil {
		return "", err
	}
	_, writeErr := io.WriteString(file, text)
	syncErr := file.Sync()
	closeErr := file.Close()
	return path, errors.Join(writeErr, syncErr, closeErr)
}

func controllerAgentLog(result AgentResult, err error) []byte {
	var log runnerCapture
	if err != nil {
		_, _ = fmt.Fprintln(&log, "Agent error:", err)
		_, _ = log.Write([]byte("\n"))
	}
	_, _ = log.Write([]byte(result.OutputMessage))
	_, _ = log.Write([]byte("\n\n"))
	_, _ = log.Write(result.Stdout)
	_, _ = log.Write([]byte("\n\n"))
	_, _ = log.Write(result.Stderr)
	return log.data
}

func (c *Controller) controllerRunAgent(ctx context.Context, agent Runner, request AgentRequest) (AgentResult, error) {
	dir, err := os.MkdirTemp("", "my-bilibili-orchestrator-")
	if err != nil {
		return AgentResult{ExitCode: -1}, err
	}
	defer os.RemoveAll(dir)
	request.OutputFile = filepath.Join(dir, "response.md")
	if request.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, request.Timeout)
		defer cancel()
	}
	result, err := agent.Run(ctx, request)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		result.TimedOut = true
	}
	return result, errors.Join(err, ctx.Err())
}
