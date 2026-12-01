# Phase 2 Go Task-DAG Controller and Worktree Orchestrator

Spec ID: `0032-go-dag-orchestrator`
Status: proposed for independent architecture review (Round 2); authorized by owner on 2026-12-01 in isolated worktree branch `codex/phase2-dag-orchestrator` from `origin/master` (`2456de0`). Because this spec adds `internal/orchestrator` and modifies `cmd/dev` and workflow documentation, separate human policy approval on the PR remains required before merge.

## User scenario and goal

Phase 1 (`0031-dev-structured-telemetry-guardrails`) introduced deterministic write-scope verification (`dev verify-scope`) and Schema v2 R4 convergence guardrails (`internal/runlog`). Executing multi-task specs still requires manual worktree setup, manual assignment packet drafting, manual wave sequencing, and manual post-task verification.

Phase 2 delivers a deterministic Go Task-DAG controller (`internal/orchestrator`) wired into `cmd/dev` (`dev orchestrate`) so the orchestrator can:

- Plan canonical execution waves from any validated `specs/<id>/tasks.json` while proving within-wave `write_paths` disjointness (`dev orchestrate plan`).
- Generate minimal, bounded Markdown assignment packets bound to exact frozen spec/task hashes, commit SHAs, and verbatim acceptance criteria (`dev orchestrate packet`).
- Execute a spec wave-by-wave in isolated detached Git worktrees using pluggable non-shell CLI worker adapters (with a first-class preset for `codex exec -m copilot/gpt-6.1-sol -c model_reasoning_effort="high"`), automatically enforcing `spec.CheckWriteScope`, canonical `check.Run`, R4 repair/failure limits via `internal/runlog`, atomic wave integration with rollback on failure, crash-safe `--resume`, and independent review handoff or isolated read-only reviewer dispatch (`dev orchestrate run`).

## Scope and non-goals

Deliver four tasks across two implementation waves plus CLI/docs integration:

- `ORC-001` (Wave 1, parallel-safe): Pure DAG wave planner (`internal/orchestrator/dag.go`) and minimal context-packet renderer (`internal/orchestrator/packet.go`) with unit tests.
- `ORC-002` (Wave 1, parallel-safe): Pluggable non-shell CLI adapter (`internal/orchestrator/runner.go`), Git worktree & write-scope lifecycle helpers (`internal/orchestrator/git.go`), and atomic crash-safe orchestrator state persistence (`internal/orchestrator/state.go`) with unit/integration tests.
- `ORC-003` (Wave 2, depends on `ORC-001`, `ORC-002`): Wave-by-wave DAG controller (`internal/orchestrator/controller.go`) integrating planning, packets, parallel task execution with serialized Git-admin/runlog access, R4 repair/halt enforcement, atomic wave cherry-pick integration & rollback, crash-safe resume, and independent review gate (`handoff` and `command` modes) with offline `-race` tests.
- `ORC-004` (Wave 3, depends on `ORC-003`): `cmd/dev` CLI wiring (`dev orchestrate plan|packet|run` in `cmd/dev/orchestrate.go`, `cmd/dev/main.go`), offline CLI tests (`cmd/dev/orchestrate_test.go`), and updated documentation (`docs/architecture.md`, `docs/workflow.md`, `docs/testing.md`, `STATUS.md`).

Non-goals:
- No changes to `internal/spec`, `internal/runlog`, `internal/check`, `internal/architecture`, `tasks.json` schema (`schema_version` remains `1`), or `.github/workflows/check.yml`.
- No autonomous git push, PR creation, branch merge, issue filing, or policy/review self-approval; independent review and human merge approval remain mandatory.
- No shell-string execution of `tasks.json` `checks` entries (`checks` remain declarative expectations; the controller executes canonical `internal/check.Run` only).
- No live LLM calls in default `go test` suites; all automated tests use deterministic local fakes/subprocesses.
- No Phase 3 RSI reflection/metrics/eval harness (`dev metrics`, `dev reflect`, `evals/`).
- No product runtime code changes (`internal/app`, `internal/catalog`, `internal/account`, `internal/playback`, `internal/danmaku`, `internal/history`, `internal/desktop`, `cmd/my-bilibili`) and no modifications to the primary checkout containing uncommitted `0028`/`0029` work.

## Boundaries and shared contracts

Parallel Wave 1 namespace convention (`package orchestrator`): `ORC-001` and `ORC-002` own disjoint files in `package orchestrator` and MUST prefix all unexported package-level helpers/regexes/constants by file stem (`dag*`, `packet*`, `runner*`, `git*`, `state*`) so parallel Wave 1 tasks cannot collide on unexported Go symbols when integrated.

### 1. DAG wave planner contract (`internal/orchestrator/dag.go`)

- Export `Wave`, `Plan`, and `BuildPlan(snapshot spec.Snapshot) (Plan, error)`.
- `BuildPlan` strictly decodes `snapshot.TaskJSON` (`DisallowUnknownFields`, single JSON object), verifies the decoded `spec.Definition` equals `snapshot.Definition` (matching `internal/runlog.Store.Start`), validates via `spec.Validate(snapshot.Definition, snapshot.Markdown)`, verifies `spec.ValidPath(snapshot.Path)`, and computes hex SHA-256 digests of `snapshot.Markdown` (`SpecSHA256`) and `snapshot.TaskJSON` (`TasksSHA256`).
- Computes canonical waves using layer-by-layer Kahn topological sort:
  - Wave `0` contains all tasks with zero dependencies; Wave `k` contains all tasks whose dependencies all belong to waves `< k` (earliest-wave layering).
  - Task IDs within each wave are sorted lexicographically for deterministic output.
  - Belt-and-suspenders invariant: explicitly asserts that every pair of distinct tasks in the same wave has disjoint case-insensitive `write_paths` (`a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")`), failing closed if violated.
- Exact JSON shape of `Plan`:
  ```json
  {
    "spec_id": "0032-go-dag-orchestrator",
    "spec_path": "specs/0032-go-dag-orchestrator",
    "spec_sha256": "<64-hex>",
    "tasks_sha256": "<64-hex>",
    "waves": [
      { "index": 0, "task_ids": ["ORC-001", "ORC-002"] }
    ]
  }
  ```
- Pure, synchronous, zero filesystem or Git I/O.

### 2. Minimal context-packet contract (`internal/orchestrator/packet.go`)

- Export `PacketRequest` and `BuildPacket(req PacketRequest) (string, error)`:
  - `Snapshot spec.Snapshot`: strictly decodes `Snapshot.TaskJSON` (`DisallowUnknownFields`, single JSON object), verifies equality with `Snapshot.Definition`, and validates via `spec.Validate`.
  - `TaskID string`: optional only when `Role == "code-review"` (run-wide review packet); required and must exist in `Snapshot.Definition.Tasks` when `Role == "implementation"` or when non-empty.
  - `Role string`: allowlisted to `"implementation"` or `"code-review"`.
  - `RunID string`: optional; when non-empty must match `^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$`.
  - `BaseCommit string`: required 40- or 64-char lowercase hex commit SHA.
  - `HeadCommit string`: required valid commit SHA when `Role == "code-review"`; must be empty when `Role == "implementation"`.
  - `WorktreePath string`: optional display path.
  - `ReviewRound int`, `FixIteration int`: must be `>= 0`.
  - `DependencyCommits map[string]string`: optional map of dependency task IDs (each must be a valid task ID in `Snapshot.Definition.Tasks`) to valid commit SHAs.
  - `FailureContext string`: optional bounded prior failure summary for repair attempts (`Role == "implementation"` only).
  - `PriorFindings []runlog.Finding`: optional structured findings for repair or closure context.
- Extracts verbatim Markdown sections for each required AC heading (`### <AC-ID>` up to the next `## ` or `### ` heading or EOF) from `Snapshot.Markdown`, failing closed if any referenced AC heading cannot be found. For run-wide `code-review` (`TaskID == ""`), includes all declared tasks, write paths, and AC sections in deterministic order.
- Output Markdown explicitly states locked boundaries:
  - No commit/push/PR/merge/policy approval authority is granted by the packet.
  - Workers must only modify declared `write_paths`, must never modify `.agent/runs/`, `.agent/orchestrator/`, or frozen inputs, and must report `Observed vs inferred` and `Contract relied on`.
  - Reviewers operate strictly read-only and must not edit candidate files.
- Pure, synchronous, zero filesystem or Git I/O.

### 3. Pluggable CLI runner contract (`internal/orchestrator/runner.go`)

- Export `Runner` interface: `Run(ctx context.Context, req AgentRequest) (AgentResult, error)`.
- `AgentRequest`: `Role` (`"implementation"` or `"code-review"`), `TaskID`, `Workdir`, `Prompt`, `OutputFile` (controller-owned temp path outside the worktree), `Timeout` (`time.Duration`), `Env []string`.
- `AgentResult`: `ExitCode int`, `Stdout []byte`, `Stderr []byte`, `OutputMessage string`, `Duration time.Duration`, `TimedOut bool`.
- Export `ExecRunner` implementing `Runner` using `exec.CommandContext` directly (NEVER invoking a shell like `sh -c` or `cmd /c`):
  - Supported named profiles via `ResolveProfile(name string, customArgv []string) (ExecSpec, error)`:
    - `"codex-gpt-6.1-sol-high"` (default worker profile): requires `len(customArgv) == 0`; executable `"codex"`, args `["exec", "-m", "copilot/gpt-6.1-sol", "-c", "model_reasoning_effort=\"high\"", "-s", "{sandbox}", "--ephemeral", "-C", "{workdir}", "-o", "{output_file}", "-"]`, where `{sandbox}` resolves to `"workspace-write"` for `Role == "implementation"` and `"read-only"` for `Role == "code-review"`.
    - `"custom"`: requires non-empty `customArgv` (`len >= 1`, non-empty executable), substituting exact per-argument tokens `{workdir}`, `{output_file}`, `{task_id}`, `{role}`, `{sandbox}` without shell splitting.
  - Feeds `req.Prompt` via process stdin.
  - Bounds captured stdout/stderr to `maxCapturedBytes` (`4 MiB`) to prevent memory exhaustion.
  - Safe `OutputFile` readback: if `req.OutputFile != ""`, inspect via `os.Lstat`. If `os.ErrNotExist` (e.g., worker crashed, timed out, or a `custom` profile does not write `{output_file}`), treat `OutputMessage` as empty without masking subprocess exit/timeout results. If the path exists, reject symlinks and non-regular files (`!info.Mode().IsRegular()`), open the file, re-check `file.Stat().Mode().IsRegular()`, and read via `io.LimitReader(file, maxCapturedBytes)` (never unbounded `os.ReadFile`).
  - Enforces per-invocation timeout via `context.WithTimeout` when `req.Timeout > 0`; marks `TimedOut = true` when deadline expires.
  - Exports `ExecSpec.Identity() string` (canonical JSON of executable + arg template) so controller can reject running an identical mutable worker command as an independent command-mode reviewer.

### 4. Git worktree, scope, and atomic state contracts (`internal/orchestrator/git.go`, `internal/orchestrator/state.go`)

- **Git worktree & scope (`git.go`)**:
  - `EnsureCleanRepo(ctx, root)`: resolves `HEAD` commit SHA (rejecting unborn `HEAD`) and verifies `git status --porcelain=v1 --untracked-files=normal` is empty.
  - `CreateDetachedWorktree(ctx, root, wtPath, commitSHA)` and `RemoveWorktree(ctx, root, wtPath)`: validates `wtPath` resolves strictly inside `<root>/<worktreeRoot>` (where `<worktreeRoot>` is a valid ASCII path under `.agent/`, default `.agent/worktrees`, containing no symlinks), fails closed if target already exists on fresh creation, runs `git worktree add --detach <wtPath> <commitSHA>` and `git worktree remove --force <wtPath>`.
  - `VerifyWorktreeScope(ctx, wtPath, def, taskID, baseSHA)`: collects the sorted union of `git diff --cached --name-only --no-renames -z <baseSHA> --`, `git diff --name-only --no-renames -z <baseSHA> --`, and `git ls-files --others --exclude-standard -z`, and evaluates via `spec.CheckWriteScope(def, taskID, paths)`. Returns `(changedPaths, violations, err)` matching `dev verify-scope` semantics exactly.
  - `CommitWorktreeChanges(ctx, wtPath, baseSHA, message)`:
    1. First verifies `IsAncestor(ctx, wtPath, baseSHA, "HEAD")` (failing closed if a worker detached, reset, or amended `HEAD` away from `baseSHA`).
    2. Verifies non-empty delta between `baseSHA` and the worktree+index+untracked state (failing closed with a typed zero-change error if empty).
    3. If `git rev-list --count <baseSHA>..HEAD` equals `1` AND `git status --porcelain=v1 --untracked-files=normal` is empty, returns `HEAD` directly (guaranteed single commit whose exact parent is `baseSHA`).
    4. Otherwise squashes all commits in `<baseSHA>..HEAD` plus any staged, unstaged, and untracked changes into **one single commit with exact parent `<baseSHA>`** (`git reset --soft <baseSHA>`, `git add -A`, `git commit -m <message>` passing `-c commit.gpgsign=false`, and falling back to `-c user.name=my-bilibili-orchestrator -c user.email=orchestrator@local.invalid` only when Git config lacks `user.name` or `user.email`), and asserts `git rev-list --count <baseSHA>..HEAD == 1`. Returns the exact commit SHA. This guarantees single-commit `CherryPickCommit` can never silently drop earlier worker commits.
  - `CherryPickCommit(ctx, root, commitSHA)`: applies verified single-parent task commit cleanly onto the controller checkout (`git cherry-pick` with `-c commit.gpgsign=false` and fallback identity if unset); on conflict, executes `git cherry-pick --abort` so the control checkout never stays in a broken merge state, and returns a typed conflict error.
  - `ResetCheckoutHard(ctx, root, targetSHA)`: resets the controller checkout cleanly back to a verified ancestor/baseline commit (`git reset --hard <targetSHA>`) and verifies `HEAD == targetSHA` and clean status (used for atomic wave-integration rollback).
  - `IsAncestor(ctx, root, ancestorSHA, descendantSHA)`: verifies via `git merge-base --is-ancestor` (exit 0 = true, exit 1 = false, other = error).
  - `VerifyWorktreeUnchanged(ctx, wtPath, expectedHeadSHA)`: confirms `HEAD == expectedHeadSHA` and `git status --porcelain=v1 --untracked-files=all` is empty (used to guard read-only reviewers).
- **Atomic orchestrator state (`state.go`)**:
  - Stored at `<root>/.agent/orchestrator/<run-id>.json` (strictly rejecting symlinks, non-regular files, and unknown JSON fields).
  - `State` schema (`schema_version: 1`): `RunID`, `SpecID`, `SpecPath`, `SpecSHA256`, `TasksSHA256`, `BaseCommit`, `CurrentHead`, `Status` (`"running"`, `"awaiting-independent-review"`, `"reviewed"`, `"needs-human"`, `"failed"`), `Tasks map[string]TaskState` (`Status`: `"pending"|"running"|"completed"|"halted"|"failed"`, `Wave int`, `WorktreeRel string`, `TaskCommit string`, `IntegratedCommit string`, `Attempts int`, `LastFailureSignature string`), `ReviewPacketEvidence string`, `UpdatedAt time.Time`.
  - `SaveState` writes via temp file in `.agent/orchestrator/`, `Sync()`, `Close()`, and atomic `os.Rename`.

### 5. Wave-by-wave DAG controller contract (`internal/orchestrator/controller.go`)

- Export `Controller`, `RunOptions`, `RunSummary`, `NormalizeFailureSignature(raw string) string`, and `(c *Controller) Execute(ctx context.Context, opts RunOptions) (RunSummary, error)`.
- Dependencies (`Worker Runner`, `Reviewer Runner`, `CheckFunc func(ctx, dir string, out io.Writer, race bool) error` defaulting to `check.Run`) are injected at construction for deterministic offline testing.
- **Canonical failure signatures (`NormalizeFailureSignature`)**:
  - Replaces any rune matching `unicode.IsControl(r)` or whitespace (`\r`, `\n`, `\t`) with `_`, trims outer whitespace, falls back to `"unknown-failure"` if empty, and if UTF-8 byte length exceeds `200` truncates cleanly on a valid UTF-8 rune boundary to `<= 183` bytes and appends `"-"` + first 16 lowercase hex chars of `SHA-256(normalized)` so every emitted signature is `1..200` valid UTF-8 bytes, trimmed, control-char-free, and deterministically accepted by `internal/runlog`.
- **Absent-scope `runlog.BudgetStatus` defaulting**:
  - Because `internal/runlog` omits scopes with zero prior v2 telemetry events from `view.Budgets`, reading budget status for any scope key (`TaskID` or `runlog.RunScopeKey`) MUST default absent entries to `AllowedFixIterations = runlog.DefaultMaxFixIterations` (`3`), `AllowedReviewRounds = runlog.DefaultMaxReviewRounds` (`3`), `FixIterations = 0`, `ReviewRounds = 0`, `FailureHalted = false`.
- **Preconditions (fail closed)**:
  - Loads frozen run via `runlog.Store.Read(opts.RunID)`; requires `view.Status == "running"` and `view.Manifest.SchemaVersion == 2`.
  - Loads current spec via `spec.Load(root, opts.SpecPath)` and verifies `SpecID`, `SpecSHA256`, and `TasksSHA256` match `view.Manifest` exactly (a changed spec requires a new frozen run).
  - Verifies control checkout is clean via `EnsureCleanRepo`.
  - Validates `MaxParallel >= 1` (default `1`), `WorktreeRoot` under `.agent/` (default `.agent/worktrees`), `ReviewerMode` in `{"handoff", "command"}` (default `"handoff"`).
  - When `ReviewerMode == "command"`: requires non-nil `Reviewer`, and if both `Worker` and `Reviewer` expose `ExecSpec.Identity()`, rejects identical worker/reviewer command templates.
  - On `Resume == false`: fails closed if `.agent/orchestrator/<run-id>.json` already exists.
  - On `Resume == true`:
    1. Loads existing state and verifies `RunID`, `SpecSHA256`, `TasksSHA256` match.
    2. Verifies every task marked `"completed"` has a valid `IntegratedCommit` that is an ancestor of current `HEAD` (`IsAncestor`), failing closed if `HEAD` diverged.
    3. Fails closed if any task in `runlog` currently has `FailureHalted == true` (human must run `dev run override --reset-failure-signatures --confirm-human-override` first).
    4. If all tasks are already `"completed"` and `State.CurrentHead == current HEAD`:
       - If `State.Status == "reviewed"`, return the persisted summary idempotently without re-running tasks or consuming another review round.
       - If `State.Status == "awaiting-independent-review"` and `ReviewerMode == "handoff"`, return the persisted summary idempotently.
       - If `State.Status == "awaiting-independent-review"` and `ReviewerMode == "command"`, skip task waves and proceed directly to the command-mode review gate.
    5. Removes only stale worktrees belonging to non-completed tasks of this run before resuming. Any task previously halted on `FixIterations >= AllowedFixIterations` (without `FailureHalted`) re-checks `runlog` `BudgetStatus` before launching: if the human has not granted `--extra-fix-iterations`, it immediately halts (`"needs-human"`) without launching the worker; if extended via `dev run override`, it resumes using the extended allowance.
- **Concurrency, locking, and cancellation**:
  - Waves execute strictly in order (`0 .. len(waves)-1`).
  - Within a wave, up to `MaxParallel` incomplete tasks execute concurrently in separate detached worktrees created from `waveBaseSHA`.
  - All Git repository admin mutations (`CreateDetachedWorktree`, `RemoveWorktree`, `CherryPickCommit`, `ResetCheckoutHard`) are serialized by `gitAdminMu sync.Mutex`.
  - All `runlog.Store` mutations (`CreateEvidence`, `NoteWithOptions`) and `SaveState` writes are serialized by `stateMu sync.Mutex`, preventing `.write-lock` collisions under `MaxParallel > 1`.
  - Context cancellation stops dispatching new tasks/attempts, cleans up active task worktrees unless `KeepWorktrees`, persists current state, and returns the cancellation error.
- **Per-task execution, worktree lifecycle, & R4 repair loop**:
  - **Clean per-attempt worktree lifecycle**: Every attempt (initial and each repair attempt `fixIter > 0`) runs in a **fresh detached worktree created from `waveBaseSHA`**. Before starting repair attempt `fixIter`, the controller removes the prior failed attempt's worktree (`RemoveWorktree`) and recreates a clean detached worktree at `waveBaseSHA` so prior out-of-scope edits, worker-moved `HEAD`, or stale `.git/index.lock` cannot contaminate repair attempts (consistent with `--resume`). When `KeepWorktrees == true`, the final attempt's worktree is retained at task completion/halt.
  - Reads task's current `runlog.BudgetStatus` (using absent-scope defaults above) before every attempt so cumulative counts persist across `--resume`.
  - Initial attempt uses `fixIter = 0` when no prior failure or fix iteration exists in `runlog` for this task (`len(budget.FailureCounts) == 0 && budget.FixIterations == 0`); subsequent repair attempts use `fixIter = budget.FixIterations + 1`.
  - Before starting any repair attempt (`fixIter > 0`), checks `!budget.FailureHalted` and `fixIter <= budget.AllowedFixIterations`; if blocked, marks task `"halted"`, records a `handoff` checkpoint with escalation details, persists state as `"needs-human"`, and stops the wave without scheduling later waves.
  - Writes worker prompt/output to controller-owned temp files outside the worktree, then persists sanitized bytes (`<= 4 MiB`) into `.agent/runs/<run-id>/evidence/` via `store.CreateEvidence` and attaches the evidence path to the `runlog` event.
  - Verification order after worker exit:
    1. Worker error / timeout -> `NormalizeFailureSignature("worker-timeout:" + taskID)` or `NormalizeFailureSignature(fmt.Sprintf("worker-error:%s:%d", taskID, exitCode))`.
    2. `VerifyWorktreeScope`:
       - If `scopeErr != nil && len(violations) > 0` -> `NormalizeFailureSignature("scope-violation:" + taskID + ":" + violations[0])`.
       - If `scopeErr != nil && len(violations) == 0` (e.g., unsafe changed path rejected by `spec.ValidPath`) -> `NormalizeFailureSignature("scope-violation:" + taskID + ":unsafe-path")`.
       - If `len(changedPaths) == 0` -> `NormalizeFailureSignature("worker-no-changes:" + taskID)`.
    3. `CheckFunc(ctx, wtPath, logWriter, opts.Race)` -> `NormalizeFailureSignature("check-failed:" + taskID + ":" + stepName)`.
    4. Every failure records a `validation` checkpoint in `runlog` with `TaskID`, `Role: "controller"`, `FixIteration`, `FailureSignature`, `DurationMS`, and evidence. Because `runlog` enforces the 3rd identical failure signature circuit breaker, the controller re-reads `BudgetStatus` and halts immediately (`"needs-human"`) when `FailureHalted` becomes `true`.
  - On passing scope + checks, commits worktree delta (`CommitWorktreeChanges`, producing one commit with parent `waveBaseSHA`), records `validation` checkpoint (`Role: "controller"`, `TaskID`, `FixIteration`, `DurationMS`, evidence), and marks task ready for wave integration.
- **Atomic wave integration & rollback**:
  - Only when all incomplete tasks in Wave `W` succeed, integrates each task's `TaskCommit` onto the controller checkout sequentially in deterministic task-ID order via `CherryPickCommit`.
  - After all tasks in Wave `W` cherry-pick cleanly, if Wave `W` integrated more than one task, runs `CheckFunc` once on the integrated controller checkout (and saves its log as run evidence).
  - **Failure rollback rule (atomic per wave)**: If ANY `CherryPickCommit` conflicts OR the post-wave `CheckFunc` fails:
    1. Abort any in-progress cherry-pick (`CherryPickCommit` already runs `git cherry-pick --abort`).
    2. Roll the controller checkout cleanly back to `waveBaseSHA` via `ResetCheckoutHard(ctx, root, waveBaseSHA)` so partial wave commits never pollute `HEAD` or confuse `--resume`.
    3. Retain each task's `TaskCommit` SHA in `State.Tasks` and keep the wave's task worktrees for diagnosis; do NOT mark the wave's tasks `"completed"` or populate `IntegratedCommit`.
    4. Record the `validation` checkpoint with failure evidence (`TaskID` + `NormalizeFailureSignature("integration-conflict:"+taskID)` for a task cherry-pick conflict; empty `TaskID` and empty `FailureSignature` for a run-level post-wave `CheckFunc` failure per `internal/runlog/telemetry.go:263-266`) plus a `handoff` checkpoint explaining the rollback and halt.
    5. Persist `State.Status = "needs-human"` with `CurrentHead = waveBaseSHA` and stop without scheduling later waves.
  - On wave integration success: mark each task in Wave `W` `"completed"` with its exact `IntegratedCommit`, update `State.CurrentHead`, remove completed task worktrees unless `KeepWorktrees == true`, and persist `State`.
- **Independent review gate**:
  - After all waves complete:
    - `ReviewerMode == "handoff"`: builds a read-only run-wide `code-review` packet (`BaseCommit`, integrated `CurrentHead`), saves it as run evidence, records a `handoff` checkpoint (`Role: "controller"`), updates state to `"awaiting-independent-review"`, and returns cleanly with the run left open for the independent reviewer (e.g., neon subagent).
    - `ReviewerMode == "command"`:
      1. Reads `_run` review budget (defaulting absent scope to `AllowedReviewRounds = 3`, `ReviewRounds = 0`). Computes `nextRound = reviewRounds + 1`. If `nextRound > allowedReviewRounds`: do NOT launch `Reviewer`; record a `handoff` checkpoint in `runlog`, persist `State.Status = "needs-human"`, and return without error-masking (non-zero CLI exit).
      2. Creates a fresh detached reviewer worktree at `CurrentHead` (cleaned up via `RemoveWorktree` after execution unless `KeepWorktrees == true`).
      3. Invokes `Reviewer.Run` with `Role: "code-review"`.
      4. Checks `VerifyWorktreeUnchanged(ctx, reviewerWT, CurrentHead)` BEFORE accepting output: if the reviewer mutated any file or `HEAD`, always remove the mutated reviewer worktree (unless `KeepWorktrees`), record a `validation` checkpoint (`Role: "controller"`) noting candidate mutation, persist `State.Status = "failed"` (never recording a review round or `"reviewed"`), and return an error.
      5. If `Reviewer.Run` returned an exec error, non-zero `ExitCode`, or `TimedOut == true`: persist sanitized failure output to run evidence, record a `validation` checkpoint (`Role: "controller"`, no `ReviewRound` consumed because formal review did not complete) plus a `handoff` checkpoint, persist `State.Status = "failed"`, remove reviewer worktree (unless `KeepWorktrees`), and return an error.
      6. On clean exit `0` + unchanged worktree: persist reviewer report to run evidence, record a `review` checkpoint (`Role: "code-review"`, `ReviewRound: nextRound`, `DurationMS`, evidence), remove reviewer worktree (unless `KeepWorktrees`), persist `State.Status = "reviewed"`, and leave the run open for human merge/policy decision.

### 6. `cmd/dev` CLI contract (`cmd/dev/orchestrate.go`, `cmd/dev/main.go`)

- Add `dev orchestrate` subcommand with three actions:
  - `dev orchestrate plan --spec specs/<id>` -> prints `Plan` JSON to stdout.
  - `dev orchestrate packet --spec specs/<id> --role <implementation|code-review> --base <rev> [--task <task-id>] [--head <rev>] [--run <run-id>] [--worktree <path>] [--out <file>]` -> resolves `--base` (and `--head` when provided) via hardened Git revision validation (rejecting `-` prefixes and control/whitespace), renders Markdown packet to stdout or `--out`.
  - `dev orchestrate run --spec specs/<id> --run <run-id> [--worker-profile codex-gpt-6.1-sol-high|custom] [--worker-cmd <json-array>] [--reviewer-mode handoff|command] [--reviewer-cmd <json-array>] [--max-parallel N] [--worktree-root <rel-dir>] [--timeout <duration>] [--resume] [--keep-worktrees] [--race]` -> enforces flag mutual-exclusion (fail closed if `--worker-cmd` is passed with `--worker-profile codex-gpt-6.1-sol-high`, or `--reviewer-cmd` is passed with `--reviewer-mode handoff`, or `--reviewer-cmd` is omitted with `--reviewer-mode command`), runs `Controller.Execute`, and prints `RunSummary` JSON to stdout. Exits non-zero on error or when `Status` is `"needs-human"`/`"failed"` (still printing the structured JSON summary so callers can inspect halt reasons).

## Acceptance criteria

### ORC-AC-01

Given any valid or invalid spec snapshot, when `orchestrator.BuildPlan` or `dev orchestrate plan` runs, then valid specs emit deterministic earliest-wave topological JSON with lexicographically sorted task IDs and verified within-wave disjoint `write_paths`, while invalid specs, mismatched `TaskJSON`/`Definition`, cycles, or overlapping same-wave `write_paths` fail closed; and when `orchestrator.BuildPacket` or `dev orchestrate packet` runs for `implementation` or `code-review`, then it emits a deterministic Markdown assignment packet containing exact frozen SHA-256 digests, commit SHAs, locked write paths, and verbatim acceptance criteria while failing closed on invalid roles, missing ACs, unknown tasks, mismatched `TaskJSON`, or flag-like Git revisions.

### ORC-AC-02

Given an isolated Git repository and pluggable `ExecRunner` profiles (`codex-gpt-6.1-sol-high` and `custom`), when worktree creation, write-scope checking, committing, wave cherry-picking, or atomic state persistence runs, then `ExecRunner` builds exact non-shell command invocations (using `-s workspace-write` for implementation and `-s read-only` for review), handles missing/symlinked/oversized `OutputFile` safely, bounds captured output and timeouts, `VerifyWorktreeScope` catches committed/staged/unstaged/renamed-into-scope/untracked violations identically to `dev verify-scope`, `CommitWorktreeChanges` rejects non-ancestor `HEAD` and squashes multi-commit or commit+dirty worktrees into one single-parent commit preserved intact through `CherryPickCommit`, `CherryPickCommit` aborts cleanly on conflict without leaving a dirty merge state, and `SaveState`/`LoadState` reject symlinks and unknown JSON fields while writing atomically.

### ORC-AC-03

Given a multi-wave spec with parallel Wave 1 tasks and dependent Wave 2 tasks in an open Schema v2 run, when `Controller.Execute` runs with fake offline workers/reviewers under `-race`, then parallel tasks run concurrently in isolated worktrees with zero `.write-lock` or Git-admin races, repair attempts recreate fresh clean worktrees from `waveBaseSHA`, long/control-char/unsafe-path violations normalize to valid `runlog` signatures (`<= 200` bytes), zero-change outputs fail closed, repeated identical failures halt on the 3rd occurrence and distinct failures halt after 3 fix iterations (with absent-scope budget defaulting and `dev run override` resumption), mid-wave cherry-pick conflicts and post-wave multi-task `CheckFunc` failures atomically roll back the controller checkout to `waveBaseSHA` (`needs-human`), `--resume` skips already-integrated ancestor tasks (and handles completed/review states idempotently) while failing closed on diverged `HEAD` or spec-hash mismatch, `handoff` mode produces a read-only review packet without claiming approval, and `command` mode enforces `_run` review budgets, cleans up and fails closed on reviewer error/timeout/mutation, and rejects matching worker command identity.

### ORC-AC-04

Given the wired `cmd/dev orchestrate` CLI and updated documentation, when offline CLI tests (`go test -count=1 -race ./internal/orchestrator ./cmd/dev`) and canonical checks (`go run ./cmd/dev check --race`) run on the clean candidate commit, then `dev orchestrate plan`, `packet`, and `run` (including CLI flag mutual-exclusion guards and deterministic subprocess helper workers/reviewers, zero live LLM calls) pass end-to-end, all 7 canonical check steps pass (including cross-OS `internal/architecture` guards and Markdown link/workflow validation), and `docs/architecture.md`, `docs/workflow.md`, `docs/testing.md`, and `STATUS.md` accurately document Phase 2 boundaries and limitations without claiming autonomous approval.

## Verification matrix

| AC | Test/command or manual procedure | Fixture and OS | Required evidence |
| --- | --- | --- | --- |
| ORC-AC-01 | `go test -count=1 -race ./internal/orchestrator -run 'Test(BuildPlan|BuildPacket)'` | Controlled spec snapshots (multi-wave diamond DAG, overlapping writes, cycles, mismatched `TaskJSON`, missing AC, invalid role/rev), macOS arm64 + Ubuntu PR CI | Deterministic wave JSON and verbatim AC packets; all negative controls fail closed |
| ORC-AC-02 | `go test -count=1 -race ./internal/orchestrator -run 'Test(ExecRunner|Worktree|VerifyWorktreeScope|CommitWorktreeChanges|CherryPick|State)'` | Temporary Git repos and Go helper subprocesses (2 worker commits, 1 commit + dirty edit, non-ancestor `HEAD`, rename-into-scope, conflict abort, missing/symlink `OutputFile`, symlink/unknown-field state), macOS arm64 + Ubuntu PR CI | All multi-commit changes preserved intact through cherry-pick; all negative controls fail closed |
| ORC-AC-03 | `go test -count=1 -race ./internal/orchestrator -run 'TestController'` | Temporary Git repos + Schema v2 `runlog.Store` + fake offline workers/reviewers (parallel wave `-race`, fresh repair worktree, long/unsafe-path failure signatures, zero-change, 3x-failure & 3-fix halts, override + `--resume`, mid-wave conflict & post-wave check rollback to `waveBaseSHA`, diverged-HEAD fail-closed, idempotent review-state `--resume`, handoff packet, command-reviewer error/timeout/mutation/budget exhaustion), macOS arm64 + Ubuntu PR CI | Zero data races; every R4, rollback, resume, and reviewer-isolation invariant verified |
| ORC-AC-04 | `go test -count=1 -race ./cmd/dev -run 'TestOrchestrate'` and `go run ./cmd/dev check --run <run-id> --race` + independent neon code review | Clean commits on `codex/phase2-dag-orchestrator` (flag mutual-exclusion, offline subprocess worker/reviewer), macOS arm64 + Ubuntu PR CI (`Check (ubuntu-24.04)`) | All CLI subcommands pass offline; all 7 canonical checks pass; independent review approved; PR CI green |

## Risks, rollback, and open decisions

- **Trust boundary / TCB risk**: `internal/orchestrator` and `cmd/dev` sit in the workflow control plane. Independent technical review does not grant trusted-policy or merge approval; the controller never runs `tasks.json` shell strings, never pushes/merges, never self-approves, and requires separate human review on the PR.
- **Windows cross-compilation & portability**: All subprocess and path logic uses standard library `os/exec` and `filepath.FromSlash`/`filepath.ToSlash` with no Unix-only syscalls so `CGO_ENABLED=0` `darwin`/`windows` cross-compilation passes in CI. Real Windows runtime execution of `git worktree` orchestration remains `not-tested` on macOS/Ubuntu CI and is documented truthfully.
- **Worktree & `.git` lock safety**: Serializing Git admin operations (`gitAdminMu`) and `runlog`/state mutations (`stateMu`) prevents concurrent `.write-lock` and `.git/index.lock` races when `MaxParallel > 1`.
- **Rollback**: Revert the single feature commit/squash commit; no product runtime code, Schema v1/v2 run format, or user data is modified.

## Review and evidence

Required independent review dimensions (per `docs/workflow.md#risk-selected-independent-review`):
- Correctness and regression discrimination (topological waves, parallel `-race` execution, single-parent commit squashing, atomic wave rollback, R4 budget persistence across `--resume`, normalized failure signatures, rename-into-scope verification, reviewer read-only guard);
- Architecture and contract compatibility (`internal/orchestrator` boundaries, `cmd/dev` CLI surface, non-execution of `tasks.json` shell strings, zero business-package coupling);
- Gate/workflow integrity plus separate human policy approval.

Durable handoff location: `reports/0045-phase2-dag-orchestrator.md` (written after independent neon code review approves the exact code candidate commit SHA, with PR CI URL recorded in the PR body).
