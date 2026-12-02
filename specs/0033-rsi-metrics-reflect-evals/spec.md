# Phase 3 Closed RSI Loop: Run Metrics, R8 Reflection, Frozen Evals, and TCB Promotion Guard

Spec ID: `0033-rsi-metrics-reflect-evals`
Status: proposed for independent architecture review (Round 2); authorized by owner on 2026-12-02 in isolated worktree branch `codex/phase3-rsi-loop` from `origin/master` (`99d2dc1`). Because this spec adds `internal/rsi` and `evals/`, hardens `internal/orchestrator`, extends `cmd/dev`, and updates `AGENTS.md` and governing workflow/PR/convergence/testing docs (including formalizing the owner's Scheme B tiered remote-action policy), separate human policy approval on the PR remains required before merge; Scheme B policy rules take effect only upon that separate human policy approval and merge.

## User scenario and goal

Phases 0–2 established verified workflow hygiene (`0030`), Schema v2 telemetry & R4 guardrails (`0031`), and the deterministic Go Task-DAG controller (`0032`). To close the Recursive Self-Improvement (RSI) loop without weakening human control over the Trusted Computing Base (TCB), the repository needs deterministic, offline Go tooling that:

- Aggregates Schema v1/v2 `.agent/runs/` history into structured operational metrics (`dev metrics`): outcomes, fix iterations, review rounds, R4 halts, finding tier/class distributions, and top failure signatures.
- Automates R8 recurrence detection (`dev reflect`): identifies findings (`recurring_key`) and failures (`failure_signature`) recurring across runs/tasks (`>= 2` occurrences), deduplicates single-finding open+close transitions within the same run, unions all observed affected files, classifies affected paths against the TCB boundary, and emits non-authoritative structural improvement proposals.
- Runs a frozen, deterministic offline workflow benchmark suite (`evals/suite.json` via `dev eval`) with strict report validation, baseline-to-candidate Git commit binding, A/B regression comparison, and a fail-closed TCB promotion guard (`CompareEvalReports`) that blocks regressions and dirty baselines/candidates, rejects suite-hash drift, and marks any TCB-touching or unknown-scope change as `needs-human-policy-approval`.
- Addresses Phase 2 independent code-review advisories `CR-01`..`CR-03` in `internal/orchestrator` and reconciles the owner-selected Scheme B tiered remote/TCB policy consistently across `AGENTS.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, and `docs/testing.md`.

## Scope and non-goals

Deliver four tasks across three waves (Wave 1 parallel-safe):

- `RSI-001` (Wave 1, parallel-safe): TCB promotion guard (`internal/rsi/tcb.go`), Schema v1/v2 metrics aggregator (`internal/rsi/metrics.go`), and R8 recurrence reflection engine (`internal/rsi/reflect.go`) with unit tests.
- `RSI-002` (Wave 1, parallel-safe): Phase 2 code-review advisory hardening in `internal/orchestrator`: `CR-01` prioritize `Agent error`/`OutputMessage` ahead of raw `Stdout`/`Stderr` in `controllerAgentLog`; `CR-02` reject `.agent/runs` and `.agent/orchestrator` (and descendants, case-insensitive) in `ValidateWorktreeRoot`; `CR-03` run `git worktree prune` even when `os.Lstat` returns `os.ErrNotExist` in `RemoveWorktree`, with discriminating regression tests.
- `RSI-003` (Wave 2, depends on `RSI-001`, `RSI-002`): Frozen offline benchmark manifest (`evals/suite.json`) and Go eval runner + report validator + A/B regression & TCB promotion comparator (`internal/rsi/evals.go`, `internal/rsi/evals_test.go`).
- `RSI-004` (Wave 3, depends on `RSI-003`): `cmd/dev` CLI wiring (`dev metrics`, `dev reflect`, `dev eval` in `cmd/dev/main.go`, `cmd/dev/rsi.go`), offline CLI tests (`cmd/dev/rsi_test.go`), and reconciled policy/operational docs (`AGENTS.md`, `docs/architecture.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, `docs/testing.md`, `STATUS.md`).

Non-goals:
- No changes to `internal/spec`, `internal/runlog`, `internal/check`, `internal/architecture`, `tasks.json` schema (`schema_version` remains `1`), or `.github/workflows/check.yml`.
- No autonomous execution of `dev reflect` proposals, no autonomous modification of TCB files, no autonomous merge of TCB PRs, and no shell-string execution from `evals/suite.json`.
- No live LLM calls or network access in `dev eval` or `go test`; all eval cases execute deterministic offline Go checks/harnesses against controlled fixtures.
- No product runtime code changes (`internal/app`, `internal/catalog`, `internal/account`, `internal/playback`, `internal/danmaku`, `internal/history`, `internal/desktop`, `cmd/my-bilibili`) and no modifications to the primary checkout containing uncommitted `0028`/`0029` work.

## Boundaries and shared contracts

### 1. TCB promotion guard contract (`internal/rsi/tcb.go`)

- Canonical two-tier trust boundary (exact case-insensitive matching on repository-relative forward-slash paths):
  - **TCB subtrees** (exact path or `prefix + "/"`):
    - `internal/check`
    - `internal/spec`
    - `internal/runlog`
    - `internal/orchestrator`
    - `internal/rsi`
    - `internal/architecture`
    - `cmd/dev`
    - `evals`
    - `.github` (subsumes `.github/workflows`, `.github/copilot-instructions.md`, `.github/pull_request_template.md`, `.github/actions`, `.github/CODEOWNERS`)
    - `.agents/skills/independent-review`
    - `.claude/skills/independent-review`
  - **TCB files** (exact path):
    - `AGENTS.md`
    - `docs/workflow.md`
    - `docs/agent-convergence.md`
    - `docs/pull-requests.md`
    - `docs/testing.md`
    - `go.mod`
    - `go.sum`
  - Everything else (e.g. product packages under `internal/catalog`, `internal/app`, non-reviewer procedural skills such as `.agents/skills/fix/SKILL.md`, `docs/templates/`, `specs/`) is classified in the mutable layer.
- Constants:
  - `PromotionGateHumanPolicy = "requires-human-policy-approval"`
  - `PromotionGateMutableEligible = "mutable-layer-eligible"`
- Export `ChangeClassification`:
  ```json
  {
    "tcb_paths": ["cmd/dev/main.go"],
    "mutable_paths": ["internal/catalog/search.go"],
    "requires_human_policy_approval": true,
    "promotion_gate": "requires-human-policy-approval"
  }
  ```
- Export `ClassifyChangePaths(paths []string) (ChangeClassification, error)`:
  - Validates every input path via `spec.ValidPath(path)` (failing closed on empty, absolute, backslash, `..`, or unsafe paths).
  - Deduplicates and lexicographically sorts `TCBPaths` and `MutablePaths` (always initialized as non-nil empty slices `[]string{}` when empty for clean JSON).
  - Sets `RequiresHumanPolicyApproval = len(TCBPaths) > 0` and corresponding `PromotionGate`.
  - Pure, synchronous, zero filesystem/Git I/O.

### 2. Schema v1/v2 metrics aggregator contract (`internal/rsi/metrics.go`)

- Export `MetricsReport`, `SpecMetrics`, `FailureBucket`, `ComputeMetrics(views []runlog.View, specFilter string) MetricsReport`, and `CollectMetrics(store *runlog.Store, specFilter string) (MetricsReport, error)`.
- `CollectMetrics` fails closed if `store == nil`, lists all runs via `store.List()`, loads each full `runlog.View` via `store.Read(id)` (propagating any integrity/tamper error), and delegates to `ComputeMetrics`.
- `ComputeMetrics`:
  - Filters to `view.Manifest.SpecID == specFilter` when `specFilter != ""`.
  - Accepts both Schema v1 and Schema v2 runs seamlessly (never failing on v1 runs).
  - Processes a copy of each view's `Events` sorted by ascending `Sequence` (without mutating the caller's slice) for determinism on in-memory fixtures.
  - Initializes all maps and slices non-nil (`status_counts`, `findings_by_tier`, `blocking_by_class`, `top_failure_signatures`, `by_spec`) for stable JSON encoding.
  - Exact deterministic JSON fields on `MetricsReport`:
    - `spec_filter` (`string,omitempty`)
    - `total_runs`, `schema_v1_runs`, `schema_v2_runs` (`int`)
    - `status_counts` (`map[string]int`) — counts by `view.Status` (`running`, `succeeded`, `failed`, `needs-human`)
    - `v2_runs_zero_fixes`, `v2_runs_with_fixes`, `v2_runs_halted` (`int`) — across Schema v2 runs, using derived `view.Budgets` (a v2 run has fixes iff any scope has `FixIterations > 0`; halted iff any scope has `FailureHalted == true`)
    - `total_review_rounds`, `total_fix_iterations`, `total_human_overrides`, `halted_task_scopes`, `open_blocking_count` (`int`) — summed across all runs/scopes (`total_human_overrides` counts `event.Kind == "human-override"` events; `total_review_rounds` and `total_fix_iterations` sum scope maxima from `view.Budgets`)
    - `total_duration_ms` (`int64`) — sum of checkpoint `DurationMS`
    - `mean_review_rounds_per_v2_run`, `mean_fix_iterations_per_v2_run` (`float64`, `0` when `schema_v2_runs == 0`; numerators sum only `SchemaVersion == 2` views)
    - `findings_by_tier` (`map[string]int`) — deduplicated per `(RunID, FindingID)` using the latest `Sequence` event's `Tier` in that run (preventing open+close double-counting)
    - `blocking_by_class` (`map[string]int`) — keyed by `"1"`..`"7"` using the same latest `Sequence` event's `BlockingClass` for each deduplicated `BLOCKING` `(RunID, FindingID)`
    - `top_failure_signatures` (`[]FailureBucket`) — `{signature, count, distinct_runs}` aggregated from checkpoint `FailureSignature != ""` events, sorted by `count desc, distinct_runs desc, signature asc`
    - `by_spec` (`[]SpecMetrics`) — `{spec_id, total_runs, succeeded, failed, needs_human, running, total_review_rounds, total_fix_iterations, halted_task_scopes}`, sorted by `spec_id asc`.
  - Pure, synchronous, zero I/O in `ComputeMetrics`.

### 3. Automated R8 recurrence reflection contract (`internal/rsi/reflect.go`)

- Export `ReflectOptions` (`MinOccurrences int`, `SpecFilter string`, `CrossRunOnly bool`), `Occurrence`, `StructuralProposal`, `ReflectionReport`, `Reflect(views []runlog.View, opts ReflectOptions) (ReflectionReport, error)`, and `CollectReflection(store *runlog.Store, opts ReflectOptions) (ReflectionReport, error)`.
- Validation: reject `opts.MinOccurrences < 0`; default `0` to `2` (R8 rule: second evidenced occurrence). `CollectReflection` fails closed on `store == nil` or tampered runs.
- Fail-closed file validation: every non-empty `Finding.File` inspected across included runs MUST pass `spec.ValidPath`; if any non-empty `Finding.File` is invalid/unsafe, `Reflect` returns an error (never silently drops an invalid path that could hide a TCB target).
- Deterministic grouping across copies of views sorted by `Manifest.ID` and events sorted by ascending `Sequence`:
  1. **`recurring_finding` (`Kind: "recurring_finding"`)**: groups findings with non-empty `RecurringKey`. Deduplicates by `(RunID, FindingID)` so recording `open` and later `closed` for the same finding ID in the same run counts as **one** occurrence (recording the first occurrence metadata in `Evidence`), while **unioning ALL distinct non-empty `File` paths** observed across events for that `(RunID, FindingID)` into the proposal's `AffectedFiles` so a later update referencing a TCB file cannot be dropped.
  2. **`recurring_failure` (`Kind: "recurring_failure"`)**: groups checkpoint events with non-empty `FailureSignature`, counting each distinct `(RunID, Sequence)` event.
- Threshold check:
  - Emit a `StructuralProposal` iff `Occurrences >= minOccurrences` AND (`!opts.CrossRunOnly || DistinctRuns >= minOccurrences`).
  - `ProposalID`: `"R8-" + hex(SHA-256(kind + ":" + key))[:8]`.
  - `AffectedFiles`: sorted unique non-empty validated file paths unioned across all events/occurrences of the proposal (non-nil `[]string{}` when empty).
  - Promotion gate classification on each proposal:
    - If `len(AffectedFiles) == 0`: fail closed to `RequiresHumanPolicyApproval: true`, `PromotionGate: PromotionGateHumanPolicy` (unknown target scope cannot be assumed mutable).
    - Otherwise call `ClassifyChangePaths(AffectedFiles)` and copy `RequiresHumanPolicyApproval` and `PromotionGate`.
  - Sort `Proposals` deterministically by `Occurrences desc, DistinctRuns desc, Kind asc, Key asc` (non-nil `[]StructuralProposal{}` when empty).
  - `ReflectionReport.Note` ALWAYS states: `"Proposals are non-authoritative R8 recommendations; they never authorize implementation, policy change, or merge."`
- Pure, synchronous, zero I/O in `Reflect`.

### 4. Phase 2 `internal/orchestrator` advisory hardening (`CR-01`..`CR-03`)

- **`CR-01` (`internal/orchestrator/controller.go`)**: Update `controllerAgentLog(result AgentResult, err error) []byte` so `Agent error` (when `err != nil`) and `result.OutputMessage` (the primary `-o {output_file}` response) are written BEFORE raw `result.Stdout` and `result.Stderr` inside the `MaxCapturedBytes` (4 MiB) cap, ensuring noisy subprocess stdout/stderr cannot truncate the primary report or error.
- **`CR-02` (`internal/orchestrator/git.go`)**: Update `ValidateWorktreeRoot(root, worktreeRoot string)` to reject `.agent/runs`, `.agent/orchestrator`, and any descendant under them (case-insensitive check on normalized forward-slash path) so an operator cannot point `--worktree-root` at controller run/state directories and corrupt `dev run list` or state reads.
- **`CR-03` (`internal/orchestrator/git.go`)**: Update `RemoveWorktree(ctx, root, worktreeRoot, name)` so when `os.Lstat(path)` returns `os.ErrNotExist`, it still executes `git worktree prune` before returning `nil`, ensuring externally deleted worktree directories do not leave stale `.git/worktrees/<name>` registrations that block subsequent `CreateDetachedWorktree`.

### 5. Frozen offline eval suite & A/B promotion gate (`evals/suite.json`, `internal/rsi/evals.go`)

- **Frozen manifest (`evals/suite.json`, `schema_version: 1`)**:
  - Strict JSON decoded with `DisallowUnknownFields`, single JSON object, max `1 MiB`, rejecting symlinks and non-regular files.
  - Exact schema:
    ```json
    {
      "schema_version": 1,
      "suite_id": "my-bilibili-workflow-evals-v1",
      "cases": [
        {
          "id": "EVAL-001",
          "title": "Repository specs and workflow integrity checks",
          "category": "workflow-integrity",
          "kind": "workflow_integrity",
          "weight": 1,
          "required": true
        }
      ]
    }
    ```
  - NEVER contains shell commands; `kind` is strictly allowlisted to built-in deterministic Go harness cases. All temp-repo `git` commands in `EVAL-002` and `EVAL-004` use sanitized per-command `exec.Cmd.Env` (stripping `GIT_DIR`/`GIT_WORK_TREE`/`GIT_INDEX_FILE`/`GIT_COMMON_DIR`, setting `GIT_CONFIG_NOSYSTEM=1` and `GIT_CONFIG_GLOBAL=os.DevNull`, using `git init --template=` and `-c core.hooksPath=... -c commit.gpgsign=false`) without mutating process env (`os.Setenv`):
    1. `workflow_integrity` (`EVAL-001`): runs `check.Specs(root)` and `check.Workflow(root)` on `root`.
    2. `write_scope_guard` (`EVAL-002`): runs an isolated temp-repo negative-control battery exercising `spec.CheckWriteScope` and `orchestrator.VerifyWorktreeScope` (in-scope pass, out-of-scope reject, staged-only reverted in worktree, `git mv` rename-into-scope reject, untracked reject) plus direct `spec.CheckWriteScope` unsafe-path rejection (portable, no host-dependent invalid filenames on disk).
    3. `r4_convergence_guard` (`EVAL-003`): runs an isolated temp `runlog.Store` battery verifying 4th review round rejection, 4th fix iteration rejection, 3rd identical failure signature halt + `succeeded` rejection, `BLOCKING` downgrade rejection, and explicit `HumanOverride` unlock without erasing history.
    4. `dag_orchestration_guard` (`EVAL-004`): runs an isolated temp-repo `orchestrator.Controller.Execute` offline battery with fast injected `CheckFunc` and fake `Runner`s (parallel disjoint Wave 1 + dependent Wave 2, fresh repair worktree on scope violation, atomic rollback to `waveBaseSHA` on post-wave check failure, and command-reviewer mutation fail-closed). Never invokes `go test ./...` recursively.
    5. `r8_reflection_guard` (`EVAL-005`): runs `ComputeMetrics` + `Reflect` fixture battery (mixed Schema v1/v2 runs, single-finding open+close deduplication, `>=2` recurrence structural proposal emission, empty affected files failing closed to `requires-human-policy-approval`, invalid non-empty `Finding.File` fail-closed error).
    6. `tcb_promotion_guard` (`EVAL-006`): runs `ClassifyChangePaths` battery verifying case-insensitive TCB detection across all TCB directories/files (`Internal/Check/x.go`, `EVALS/suite.json`, `.github/copilot-instructions.md`, `.agents/skills/independent-review/SKILL.md`, `.claude/skills/independent-review/SKILL.md`, `docs/WORKFLOW.md`, `docs/pull-requests.md`, `docs/testing.md`, `AGENTS.md`, `go.mod`) vs mutable-layer paths (`internal/catalog/x.go`, `.agents/skills/fix/SKILL.md`), plus unsafe-path fail-closed rejection.
  - Validation rejects unknown `kind`, duplicate `id`, empty `suite_id` or `title`, `weight <= 0`, or zero cases.
- **Evaluator & report validation (`RunEvalSuite`, `ValidateEvalReport`, `LoadEvalReport`)**:
  - `RunEvalSuite(ctx, root, suiteRelPath, source runlog.Source) (EvalReport, error)`: validates `suiteRelPath` via `spec.ValidPath` (default `"evals/suite.json"`), resolves without symlinks, computes lowercase 64-hex `SuiteSHA256`, executes every case sequentially in manifest order, sets `PassRate = float64(PassedCases) / float64(TotalCases)`, and returns a valid `EvalReport` (`schema_version: 1`, `suite_id`, `suite_sha256`, `source_commit`, `source_dirty`, `passed_cases`, `total_cases`, `score`, `max_score`, `pass_rate`, `all_required_passed`, `duration_ms`, `results []EvalCaseResult`).
  - `ValidateEvalReport(report EvalReport) error` (enforced by BOTH `LoadEvalReport` and `CompareEvalReports`): fails closed unless:
    - `SchemaVersion == 1`, trimmed `SuiteID != ""`, `SuiteSHA256` is 64-char lowercase hex;
    - `SourceCommit` is 40/64-char lowercase hex OR (`SourceCommit == "unborn" && SourceDirty == true`);
    - `DurationMS >= 0`, `len(Results) > 0`, `TotalCases == len(Results)`;
    - every `EvalCaseResult` has unique non-empty `ID`, non-empty `Title`, allowlisted `Kind`, `Weight > 0`, `DurationMS >= 0`;
    - recomputed `PassedCases`, `Score`, `MaxScore`, `AllRequiredPassed`, and `PassRate` (`float64(PassedCases)/float64(TotalCases)` within `1e-9`) match the report's summary fields exactly.
  - `LoadEvalReport(path string) (EvalReport, error)`: verifies non-symlink regular file (via `os.Lstat` + opened `file.Stat()`), max `1 MiB` (`io.LimitReader`), strict `DisallowUnknownFields`, single JSON object, and `ValidateEvalReport`.
- **A/B Comparator & TCB Promotion Gate (`CompareEvalReports(baseline, candidate EvalReport, changedPaths []string) (ABComparison, error)`)**:
  - Validates both `baseline` and `candidate` via `ValidateEvalReport`.
  - Fails closed if `baseline.SuiteID != candidate.SuiteID` or `baseline.SuiteSHA256 != candidate.SuiteSHA256` (anti-reward-hacking guard against mutating the eval suite between A and B), or if `baseline` and `candidate` differ in case ID sets or per-case `Weight`/`Required` metadata.
  - Computes `score_delta`, `pass_rate_delta`, `regressed_cases` (passed in baseline, failed in candidate, sorted, non-nil), `improved_cases` (failed in baseline, passed in candidate, sorted, non-nil).
  - Classifies `changedPaths` via `ClassifyChangePaths(changedPaths)`:
    - If `len(changedPaths) == 0`: fails closed to `RequiresHumanPolicyApproval = true`, `PromotionGate = PromotionGateHumanPolicy` (unknown or empty scope cannot bypass human policy approval).
    - Otherwise uses `ChangeClassification`.
  - Exact deterministic `Decision` precedence:
    1. `"reject-regression"` if `!candidate.AllRequiredPassed || len(regressedCases) > 0 || candidate.Score < baseline.Score`.
    2. `"reject-dirty"` if `baseline.SourceDirty || candidate.SourceDirty`.
    3. `"needs-human-policy-approval"` if `RequiresHumanPolicyApproval` (`Promotable = true`, `AutonomousPromotionAllowed = false`).
    4. `"eligible-for-review"` otherwise (`Promotable = true`, `AutonomousPromotionAllowed = false` — independent review and CI remain mandatory).

### 6. `cmd/dev` CLI & Scheme B policy documentation contract

- Add three subcommands in `cmd/dev/main.go` and `cmd/dev/rsi.go`:
  - `dev metrics [--spec <spec-id>]` -> prints `MetricsReport` JSON to stdout.
  - `dev reflect [--spec <spec-id>] [--min-occurrences N] [--cross-run-only] [--out <file>]` -> defaults `--min-occurrences` to `2` and fails closed if `--min-occurrences <= 0`; validates `--out` non-symlink before writing; prints `ReflectionReport` JSON to stdout (or atomic write to `--out`).
  - `dev eval [--suite evals/suite.json] [--out <file>] [--compare <baseline-report.json>] [--base <rev>]`:
    - Always evaluates the live repository checkout (`--head` is intentionally omitted so callers cannot compare against an unrelated commit range).
    - **Fail-fast pre-flight validation BEFORE executing `RunEvalSuite` or writing `--out`**:
      1. If `--compare == ""` and `--base != ""`: fail closed (mutual-exclusion guard).
      2. If `--out != ""`: verify existing target is not a symlink (`os.Lstat`).
      3. If `--compare != ""`: load and validate baseline via `rsi.LoadEvalReport(*compare)` BEFORE running the suite or writing `--out` (preventing `--compare foo.json --out foo.json` from overwriting the baseline before reading it).
      4. If `--base != ""`: validate `--base` via `validateGitRevisionArg`, resolve its commit SHA via `git rev-parse --verify --quiet --end-of-options <base>^{commit}`, and **fail closed unless `baseline.SourceCommit` is a valid commit SHA (not `"unborn"`) and `strings.EqualFold(resolvedBase, baseline.SourceCommit)`** (binding the diff strictly to `baseline.SourceCommit..HEAD+worktree` so a TCB commit cannot be hidden by passing a later `--base`!).
    - Runs `rsi.RunEvalSuite(ctx, root, *suite, source)` with `sourceInfo(root)`.
    - If `--out != ""`: writes `EvalReport` JSON atomically (temp file + sync + rename, rejecting symlink targets).
    - If `--compare == ""`: prints `EvalReport` JSON to stdout, and exits non-zero if `!report.AllRequiredPassed`.
    - If `--compare != ""`: when `--base != ""` collects changed paths via `collectChangedPaths(ctx, root, resolvedBase, "")`; when `--base == ""` passes `changedPaths = nil` (failing closed to `needs-human-policy-approval`). Calls `rsi.CompareEvalReports`, prints `ABComparison` JSON to stdout, and exits non-zero when `Decision` is `"reject-regression"` or `"reject-dirty"` (exits 0 with explicit `"needs-human-policy-approval"` or `"eligible-for-review"` JSON otherwise).
- **Reconciled Scheme B policy & operational documentation (`AGENTS.md`, `docs/architecture.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, `docs/testing.md`, `STATUS.md`)**:
  - Consistently formalize the owner-selected **Scheme B tiered remote-action & TCB policy** across `AGENTS.md`, `docs/workflow.md` (including aligning `docs/workflow.md#risk-selected-independent-review` to distinguish TCB paths requiring separate human policy approval from mutable-layer changes), `docs/pull-requests.md`, and `docs/agent-convergence.md` (scoped amendment noting that Scheme B takes effect **only after separate human policy approval and merge of the Phase 3 PR**):
    - Standing authority to push `codex/*` feature branches and open Draft PRs to trigger PR CI.
    - Non-TCB mutable-layer PRs may be merged only when independent review approves, candidate PR CI passes, and no owner-only device/account check is pending.
    - Any PR touching the canonical TCB path list (`internal/{check,spec,runlog,orchestrator,rsi,architecture}`, `cmd/dev`, `evals/`, `.github/`, `.agents/skills/independent-review`, `.claude/skills/independent-review`, `AGENTS.md`, `docs/{workflow,agent-convergence,pull-requests,testing}.md`, `go.mod`, `go.sum`) ALWAYS requires explicit separate human policy & merge approval.
  - Document `internal/rsi`, `evals/suite.json`, `dev metrics`, `dev reflect`, and `dev eval` truthfully across `docs/architecture.md`, `docs/workflow.md`, `docs/testing.md`, and `STATUS.md` (recording Phase 2 PR #23 `99d2dc1` merged with CI run `46687059742`).

## Acceptance criteria

### RSI-AC-01

Given mixed Schema v1 and v2 runs in `internal/runlog` and arbitrary repository paths, when `rsi.ClassifyChangePaths`, `rsi.ComputeMetrics`/`CollectMetrics`, or `rsi.Reflect`/`CollectReflection` runs, then all canonical TCB subtrees/files (including `.github/copilot-instructions.md`, `.agents/skills/independent-review/SKILL.md`, `.claude/skills/independent-review/SKILL.md`, `docs/pull-requests.md`, `docs/testing.md`, and case variants) are deterministically separated from mutable paths with unsafe paths failing closed, metrics sort events by `Sequence`, initialize non-nil JSON maps/slices, sum `mean_*_per_v2_run` over v2 runs only, and deduplicate `(RunID, FindingID)` using the latest event's `Tier` and `BlockingClass`, and R8 reflection fails closed on any invalid non-empty `Finding.File`, unions all distinct files across events for each deduplicated `(RunID, FindingID)`, and emits deterministic non-authoritative `StructuralProposal` items at `>= MinOccurrences` (default 2) with empty-file proposals failing closed to `requires-human-policy-approval`.

### RSI-AC-02

Given the hardened `internal/orchestrator` helpers (`CR-01`..`CR-03`), when noisy 4 MiB subprocess stdout/stderr occurs, when an operator passes `.agent/runs` or `.agent/orchestrator` (including case variants or subpaths) as `worktreeRoot`, or when a registered worktree directory was deleted externally before `RemoveWorktree`, then `controllerAgentLog` preserves `Agent error` and `OutputMessage` ahead of raw `Stdout`/`Stderr`, `ValidateWorktreeRoot` fails closed on reserved `.agent/runs` and `.agent/orchestrator` paths, and `RemoveWorktree` runs `git worktree prune` so a subsequent `CreateDetachedWorktree` with the same name succeeds.

### RSI-AC-03

Given frozen `evals/suite.json` (`EVAL-001`..`EVAL-006`), when `rsi.RunEvalSuite`, `rsi.LoadEvalReport`, `rsi.ValidateEvalReport`, and `rsi.CompareEvalReports` run offline under `-race`, then all 6 deterministic offline eval cases pass against the repository using sanitized per-command Git environments without network or live LLM calls, tampered/symlinked/unknown-kind manifests and vacuous/inconsistent `EvalReport` JSONs (empty `results`, malformed `suite_sha256`, duplicate IDs, altered `score`/`all_required_passed`, mismatched `weight`/`required`) fail closed, A/B comparison rejects suite-ID or suite-SHA256 drift, detects regressions (`reject-regression`) and dirty baselines or candidates (`reject-dirty`), marks TCB-touching or unknown-scope changes `needs-human-policy-approval`, and marks clean non-regressing mutable-only changes `eligible-for-review` while keeping `autonomous_promotion_allowed: false`.

### RSI-AC-04

Given the wired `cmd/dev` commands (`dev metrics`, `dev reflect`, `dev eval`) and reconciled policy/operational docs (`AGENTS.md`, `docs/architecture.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, `docs/testing.md`, `STATUS.md`), when offline CLI tests (`go test -count=1 -race ./internal/rsi ./internal/orchestrator ./cmd/dev ./internal/check ./internal/architecture`) and canonical checks (`go run ./cmd/dev check --race`) run on the clean candidate commit, then all CLI subcommands (including flag mutual-exclusion guards, `--min-occurrences <= 0` rejection, `--out` symlink & baseline-clobber protection, `--base` != `baseline.SourceCommit` fail-closed binding, and `--compare` exit semantics) pass offline, all 7 canonical checks and 4-target `CGO_ENABLED=0` cross-compilation pass, and Scheme B + Phase 3 docs are internally consistent across all governing policy files with zero broken links or overclaimed autonomy.

## Verification matrix

| AC | Test/command or manual procedure | Fixture and OS | Required evidence |
| --- | --- | --- | --- |
| RSI-AC-01 | `go test -count=1 -race ./internal/rsi -run 'Test(ClassifyChangePaths|Metrics|Reflect)'` | Controlled Schema v1/v2 `runlog.View` fixtures + temp stores (all canonical TCB paths & case variants, unsafe paths, unsorted event order, open+close dedupe, secondary TCB file union on same `(RunID, FindingID)`, invalid non-empty `Finding.File` error, cross-run R8 recurrence, empty-file fail-closed), macOS arm64 + Ubuntu PR CI | Deterministic JSON metrics/proposals; all negative controls fail closed |
| RSI-AC-02 | `go test -count=1 -race ./internal/orchestrator -run 'Test(ControllerAgentLogPrioritizesOutputAndError|WorktreeRootRejectsReservedDirs|RemoveWorktreePrunesMissingRegistration)'` | 4 MiB noisy stdout/stderr fixture, `.agent/runs` / `.agent/orchestrator` (and case/subpath) fixtures, externally deleted registered worktree repo, macOS arm64 + Ubuntu PR CI | Discriminating regression tests fail if `CR-01`..`CR-03` fixes are reverted |
| RSI-AC-03 | `go test -count=1 -race ./internal/rsi -run 'Test(LoadEvalSuite|RunEvalSuite|LoadEvalReport|ValidateEvalReport|CompareEvalReports)'` | Frozen `evals/suite.json` + synthetic tampered/symlink/unknown-kind manifests + vacuous/tampered `EvalReport` fixtures + baseline/candidate pairs (regression, dirty baseline, dirty candidate, suite-hash drift, weight/required mismatch, TCB vs mutable paths, empty changed paths), macOS arm64 + Ubuntu PR CI | All 6 eval cases pass offline; all negative/anti-reward-hacking controls fail closed |
| RSI-AC-04 | `go test -count=1 -race ./cmd/dev -run 'Test(Metrics|Reflect|Eval)CLI'` and `go run ./cmd/dev check --run <run-id> --race` + independent neon code review | Clean commits on `codex/phase3-rsi-loop` (flag guards, `--base` != `baseline.SourceCommit` rejection, `--compare same.json --out same.json` safe read-before-write, `--min-occurrences <= 0` rejection, Scheme B doc reconciliation), macOS arm64 + Ubuntu PR CI (`Check (ubuntu-24.04)`) | CLI tests, 7/7 canonical checks, cross-OS `CGO_ENABLED=0` builds, and independent review pass; PR CI green |

## Risks, rollback, and open decisions

- **Trust boundary / anti-reward-hacking risk**: `internal/rsi`, `evals/`, `cmd/dev`, `.github/`, `.agents/skills/independent-review`, `.claude/skills/independent-review`, `AGENTS.md`, `docs/{workflow,agent-convergence,pull-requests,testing}.md`, `go.mod`, and `go.sum` are all inside the TCB. `CompareEvalReports` validates report integrity and rejects suite-hash mismatches and dirty baselines/candidates, `dev eval --compare --base` enforces exact `baseline.SourceCommit` binding, and any TCB change mandates separate human policy approval.
- **No recursive `go test` in `dev eval`**: `EVAL-004` injects a fast deterministic `CheckFunc` and `EVAL-001` calls `check.Specs` + `check.Workflow` directly, keeping `dev eval` fast (seconds) and free of recursive `go test` loops.
- **Windows runtime portability**: All `internal/rsi` and `cmd/dev` code uses standard library path/JSON/Git primitives with sanitized per-command Git envs and no Unix-only syscalls so `CGO_ENABLED=0` `windows/{amd64,arm64}` builds pass; real Windows runtime execution remains `not-tested` on macOS/Ubuntu CI.
- **Rollback**: Revert the single squash commit on `master`; zero product runtime code or historical `.agent/runs/` records are altered.

## Review and evidence

Required independent review dimensions (per `docs/workflow.md#risk-selected-independent-review`):
- Correctness and regression discrimination (TCB case-insensitive path matching, `(RunID, FindingID)` deduplication & file union, invalid `Finding.File` fail-closed, `CR-01`..`CR-03` discriminating tests, `evals/suite.json` & `EvalReport` strict validation, A/B suite-hash drift & dirty-baseline rejection, `dev eval --compare --base` commit binding);
- Architecture and contract compatibility (`internal/rsi` boundaries, zero business-package coupling, non-execution of shell strings, `cmd/dev` CLI surface);
- Gate/workflow integrity plus separate human policy approval (TCB boundary completeness, Scheme B policy reconciliation across `AGENTS.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, and `docs/testing.md`).

Durable handoff location: `reports/0046-phase3-rsi-loop.md` (written after independent neon code review approves the exact reviewed code candidate commit SHA, with PR CI URL recorded in the Draft PR body).
