# Development and evidence protocol

## Roles and authority

The intended workflow is lead planning, independent architecture review,
contract freeze, isolated implementation, candidate integration, deterministic
checks, independent risk-based reviews, bounded repair, and controlled merge.
The local evidence recorder, deterministic checks, and scoped Go DAG controller
support this protocol; review and human approval remain separate gates.

The owner adopted the five task-scope/check/review policies on 2026-11-10.
See the [adoption record](../reports/0003-policy-adoption.md) for the exact
scope and the separate owner acceptance of M0 on the same date. Neither
decision grants autonomous or remote-action authority.

Operational entrypoints: [development](development.md), [testing](testing.md),
[PR/handoff](pull-requests.md), and the [role packet](templates/assignment.md).
On 2026-11-12 the owner granted standing authority to use native sub-agents at
the controller's discretion within the requested task. No per-dispatch approval
is needed. Keep assignments scoped and reviewers independent. This authority
does not expand task scope or grant commits, remote actions, managed worktree
creation or app-managed orchestration. Remote authority comes from explicit
owner direction or the separately adopted
[Scheme B policy](#tiered-remote-and-tcb-policy), not skill invocation.

The controller is the sole writer to its run directory. Workers operate in
separate authorized worktrees and return changes and evidence; they do not
edit the controller's inputs, review records, or policy. Worktrees are not
security sandboxes. Initial role separation is procedural, not access control.

Reviewer independence means a fresh review context with the spec, exact
candidate diff, relevant code, and test evidence. Authors cannot approve their
own work. The initial findings are preserved in `reports/0001-independent-review.md`;
follow the current handoff from README for later dispositions. Review completion
is not acceptance.

## Tiered remote and TCB policy

Scheme B is the owner-selected tiered remote-action policy in the
[Phase 3 contract](../specs/0033-rsi-metrics-reflect-evals/spec.md#6-cmddev-cli--scheme-b-policy-documentation-contract).
It takes effect **only upon separate human policy approval and merge of the
Phase 3 PR**. This candidate cannot adopt its own policy. Until that approval
and merge, pushes, Draft PR creation and merges retain their existing explicit
authorization requirements. An assignment's narrower limits still apply.

After adoption:

- Standing authority permits pushing `codex/*` feature branches and opening
  Draft PRs to trigger PR CI. It grants no release, remote settings, issue or
  comment authority, and no authority to expand a task or commit against its
  explicit limits.
- Non-TCB mutable-layer PRs may be merged once independent review approves,
  candidate PR CI passes, and no owner-only device/account check is pending.
  Preserve Draft PR discipline while any required gate is pending; never bypass
  branch protection or substitute baseline CI for candidate CI.
- Any PR touching a canonical TCB path **always requires explicit separate
  human policy approval and merge decision**, in addition to independent review,
  candidate PR CI and any required owner checks. A passing eval or technical
  review cannot supply this approval. The Phase 3 PR itself touches the TCB.

The canonical TCB list mirrors `internal/rsi/tcb.go` exactly. Classification is
case-insensitive on safe repository-relative forward-slash paths; subtrees
match their exact root or descendants, and files match exactly.

- Subtrees: `internal/check`, `internal/spec`, `internal/runlog`,
  `internal/orchestrator`, `internal/rsi`, `internal/architecture`, `cmd/dev`,
  `evals`, `.github`, `.agents/skills/independent-review`,
  `.claude/skills/independent-review`.
- Files: `AGENTS.md`, `docs/workflow.md`, `docs/agent-convergence.md`,
  `docs/pull-requests.md`, `docs/testing.md`, `go.mod`, `go.sum`.

Every other safe path is in the mutable layer, including product packages,
`specs`, `docs/templates`, and non-reviewer procedural skills. Contract freeze,
required checks, scope limits and risk-selected independent review still apply
there. Unsafe paths fail closed; the A/B comparator treats empty or unknown
scope as requiring human policy approval. `eligible-for-review` is evidence for
the gates above, and always keeps `autonomous_promotion_allowed: false`.

## Read-only requests

Adopted by the owner on 2026-11-17 together with reviewer succession below.

Repository explanations, configuration audits, and other read-only investigations
do not require an implementation spec, assignment packet, or new recorded run.
Read [STATUS](../STATUS.md) and the relevant guidance, inspect source identity and available
evidence, and report findings and limits. Follow testing prerequisites if
verification commands are needed. Do not treat inspection or author self-checks
as independent approval; formal acceptance reviews still need the exact candidate
and the review inputs described in this protocol.

Read-only scope does not authorize candidate edits, commits, remote mutations,
delegation, or starting another milestone. Ordinary tool caches or isolated
scratch for requested verification are not candidate edits. If the request
extends to a repository change, switch to the scoped change workflow and
establish its authority and write paths before editing. Missing evidence is a
reported limitation, not permission to invent a contract or acceptance result.

## Contract format

Each direct child of `specs/` contains `spec.md` and `tasks.json`.

- Acceptance IDs are Markdown headings such as `### FND-AC-01`.
- Task JSON has `schema_version`, `spec_id`, and `tasks`.
- Each task has `id`, `title`, `depends_on`, `write_paths`, `acceptance`, and
  `checks`. All paths are repository-relative forward-slash paths, without
  globs, backslashes, parent traversal, or absolute paths.
- Declared `write_paths` additionally use ASCII spellings. This candidate's
  COR-002 repair is documented in [ADR 0003](adr/0003-ascii-task-scopes.md),
  adopted by the owner on 2026-11-10. Generic safe spec and
  evidence paths retain Unicode support. Invalid scopes are rejected even when
  tasks are dependency-ordered; this does not enforce actual filesystem access.
- A write path names a file or a complete directory subtree. Tasks with
  overlapping scopes must have a dependency ordering, including transitively.
- Every task references existing acceptance IDs and every acceptance ID must
  be covered by at least one task. Dependencies must form an acyclic graph.
- `checks` are declared verification expectations, not executable authority.
  The recorder never runs command strings supplied by a spec or issue.
- `internal/spec` is the current executable format definition. Add a schema
  export only when a consumer needs it; avoid two independently maintained
  definitions in the foundation.

`internal/spec.CheckWriteScope` and `go run ./cmd/dev verify-scope --spec specs/<id> --task <task-id>`
verify committed (`--base`/`--head`), staged, unstaged, renamed (`--no-renames`),
and untracked paths against a task's declared `write_paths`, failing closed on
out-of-scope edits. This is deterministic local/CI verification, not a filesystem
sandbox.

The protected shared contract must be established before parallel workers
begin. A contract change goes back to architecture review and creates a new
run with new frozen inputs; it is not an edit to the old run snapshot.

## Local record layout

```text
.agent/runs/<run-id>/
  manifest.json       # Schema, spec identity, input hashes, source provenance
  inputs/spec.md      # Frozen specification
  inputs/tasks.json   # Frozen task graph
  events/000001.json  # Started event; later events use increasing numbers
  evidence/           # Logs and other explicitly selected, sanitized evidence
```

All run timestamps are UTC. New runs use Schema v2 (existing Schema v1 runs
remain readable without migration and reject v2 fields). A run starts `running`.
Checkpoints may attach optional structured telemetry (`task_id` validated
against frozen `inputs/tasks.json`, `role`, `review_round`, `fix_iteration`,
`failure_signature`, `duration_ms`, and structured R1/R8 `findings`). `internal/runlog`
enforces R4 limits on both write and read (at most 3 formal review rounds, 3 fix
iterations, and a 3rd identical `failure_signature` circuit breaker that blocks
further implementation/fix events and `finish --outcome succeeded` while still
allowing `handoff`, `review`, and `finish --outcome needs-human`/`failed`). Only
an explicit `human-override` event (`dev run override --confirm-human-override`)
extends allowances or clears the active failure-halt window without erasing prior
history; `--confirm-human-override` is a local observability record, not
cryptographic authentication or independent review, policy, or merge authority.
`finish` closes the run with `succeeded`, `failed`, or `needs-human`; a closed
run cannot be appended to. A successful outcome requires recorded evidence,
but is still not an approval. Continue an open run after interruption, or
start a new run and mention the prior ID in its first note after a handoff.

`run list` discovers runs; `run status` validates frozen inputs, event sequence,
and referenced evidence before printing the derived state. Pending temporary
event files are not published history. Malformed committed events, missing
sequence numbers, symlinks, and evidence digest mismatches fail closed.

Before a long operation, checkpoint the task, current step, and next action.
Afterward record the result and evidence. `check --run <id>` automatically
creates and attaches its check log, including a failure result. On a process
crash, any unfinished operation must be verified or rerun; an earlier note
does not prove that operation completed.

Attach manually created evidence only after sanitizing it:

```sh
go run ./cmd/dev run note --id <run-id> --phase validation --message "Describe observed result" --evidence evidence/example.txt
```

The file must already exist inside that run's evidence directory. Evidence is
immutable once referenced. Do not use this command to attach credentials,
private recordings, full authenticated URLs, or arbitrary home-directory files.
The tool restricts paths but does not detect or redact secrets automatically.

## Recovery

`run status` works while a writer lock is present. If writing reports a lock,
inspect `.agent/runs/<id>/.write-lock/owner.json`, confirm the owning process
has stopped, then manually remove only that stale lock directory. Do not edit
published events to make validation pass. Preserve a damaged run for diagnosis
and start a new one if recovery cannot establish integrity.

The control checkout owns these paths. Worktree-specific copies are not a
shared database. Multi-host execution, authenticated writers, idempotent
distributed dispatch, and automatic stale-lock recovery are out of scope.

## Task-DAG orchestration

The [Phase 2 contract](../specs/0032-go-dag-orchestrator/spec.md) adds planning,
assignment rendering, and execution for a reviewed task graph:

```sh
go run ./cmd/dev orchestrate plan --spec specs/<id>
go run ./cmd/dev orchestrate packet --spec specs/<id> --role implementation --task <task-id> --base <rev>
go run ./cmd/dev orchestrate packet --spec specs/<id> --role code-review --base <rev> --head <rev> --out <file>
go run ./cmd/dev run new --spec specs/<id>
go run ./cmd/dev orchestrate run --spec specs/<id> --run <run-id> --race
```

`plan` prints deterministic JSON waves, with task IDs sorted and disjoint write
paths within each wave. `packet` resolves Git revisions to exact commit SHAs,
includes frozen-input hashes and verbatim acceptance criteria, and writes
Markdown to stdout or a regular `--out` file (symlinks are rejected). A
`code-review` packet may name one `--task` or omit it for the whole run;
`implementation` requires a task and disallows `--head`. `--run` and
`--worktree` optionally identify the run and display the assigned worktree.
Packets grant no additional authority.

`run` requires a clean control checkout and an open Schema v2 run whose frozen
spec/task hashes match the current spec. Use it only within authorized
implementation scope: it creates detached worktrees, commits verified task
changes locally, and cherry-picks them onto the control checkout. Parallel
tasks start from the same wave baseline; waves integrate in task-ID order.
`--max-parallel` defaults to `1` and must be at least `1`. Worktrees default to
`.agent/worktrees`; `--worktree-root` selects another safe ASCII path under
`.agent/`. `--timeout` sets a non-negative per-agent duration (`0` disables it).
`--keep-worktrees` retains final worktrees for inspection.

The default worker profile, `codex-gpt-6.1-sol-high`, invokes `codex exec -m
copilot/gpt-6.1-sol` with high reasoning effort and the role's sandbox option.
`--worker-profile custom --worker-cmd '<json-array>'` selects an explicit argv
adapter. No shell is invoked: JSON must contain a single nonempty string
array with a nonblank executable. Exact argument tokens `{workdir}`,
`{output_file}`, `{task_id}`, `{role}`, and `{sandbox}` are substituted;
the assignment is sent on stdin. The preset rejects `--worker-cmd`; custom
requires it. Task `checks` strings are never executed. Scope verification and
canonical `internal/check.Run` determine task validation.

The default `--reviewer-mode handoff` writes a read-only review packet into
the run's evidence, returns `awaiting-independent-review`, and leaves the run
open. It rejects `--reviewer-cmd`. For a separately authorized independent
review command, use `--reviewer-mode command --reviewer-cmd '<json-array>'`;
this requires a command distinct from the worker's argv template. Review runs
in a fresh detached worktree and must exit cleanly without modifying files or
HEAD. The preset's review sandbox is `read-only`; custom adapters must honor
the read-only contract themselves. Only an unchanged successful review
records a formal round and returns `reviewed`. That status records command
completion, not a parsed approval verdict; the run stays open for a human
decision.

Controller state lives at `.agent/orchestrator/<run-id>.json`, alongside the
run recorder rather than inside its immutable event stream. `--resume` checks
hashes and integrated ancestry, skips completed tasks, preserves cumulative
R4 budgets, and can continue a handoff directly into command review. State and
run evidence are controller-owned. Do not edit them or frozen inputs manually.
Repeated failures or exhausted budgets halt as `needs-human`; only recorded
explicit human direction may extend the R4 allowance. A structured run summary
is printed even for `needs-human` or `failed`, with a nonzero exit status.

The controller never pushes, creates a PR, merges branches, files issues,
approves its own work, or adopts workflow policy. Independent technical review,
candidate PR CI, and the [tiered remote and TCB policy](#tiered-remote-and-tcb-policy)
apply; TCB changes always require separate human policy approval and merge decision.
Windows compilation does not establish Windows `git worktree` runtime behavior;
see [test boundaries](testing.md#orchestrator-offline-checks).

## Run metrics, R8 reflection, and offline evals

The [Phase 3 contract](../specs/0033-rsi-metrics-reflect-evals/spec.md) adds:

```sh
go run ./cmd/dev metrics --spec <spec-id>
go run ./cmd/dev reflect --min-occurrences 2 --cross-run-only --out <file>
go run ./cmd/dev eval --suite evals/suite.json --out <candidate-report.json>
go run ./cmd/dev eval --compare <baseline-report.json> --base <baseline-commit> --out <candidate-report.json>
```

`metrics` reads validated Schema v1/v2 run history and prints JSON; `--spec`
optionally filters by spec ID. `reflect` defaults to two occurrences, rejects
nonpositive thresholds, optionally filters by `--spec`, and emits deterministic
R8 proposals. `--cross-run-only` requires the threshold across distinct runs.
Proposals remain non-authoritative and never dispatch implementation, change
policy or authorize merge. Without `--out`, reflection prints JSON to stdout.

`eval` always evaluates the live checkout; it has no `--head` flag. The frozen
[evals/suite.json](../evals/suite.json) defines six required offline Go harnesses:
workflow integrity, write scope, R4 convergence, DAG orchestration, R8 reflection
and TCB promotion. There are no live LLM/network calls or recursive `go test`
invocations. Manifest/report validation and suite-hash binding prevent a changed
benchmark from silently qualifying a candidate.

Before evaluation or output writes, `--base` requires `--compare`, output must
be a non-symlink regular file if it exists, and the baseline must load and
validate. `--base` resolves to a commit and must equal `baseline.SourceCommit`;
an unborn baseline is rejected. This binds path classification to the baseline
through the live checkout, including staged, unstaged and untracked paths.
Baseline loading precedes output replacement even when `--compare` and `--out`
name the same file. Output JSON uses a parent-directory temp file, sync, close
and rename with a target recheck; symlinks and other non-regular targets fail
closed.

Without comparison, stdout contains the eval report and required-case failures
return nonzero. With comparison, stdout contains the A/B decision while `--out`
still saves the candidate report. `reject-regression` and `reject-dirty` return
nonzero; `needs-human-policy-approval` and `eligible-for-review` return zero.
Omitting `--base` leaves scope unknown and requires human policy approval for an
otherwise clean, non-regressing comparison. Zero exit never means approval or
authorizes promotion; apply [Scheme B](#tiered-remote-and-tcb-policy).
See [offline test boundaries](testing.md#rsi-offline-checks).

## Risk lanes

The owner approved risk lanes, evidence identity, owner actions and local
commit authority on 2026-11-17.

Every change takes one lane. Record the lane in the PR body. When unsure, use
the full lane; a reviewer may move a change from fast to full.

**Fast lane.** All of these hold:

- It fixes a reproduced defect, or it is a small documentation, test or
  tooling change.
- It does not change a shared contract (exported types and interfaces of
  `internal/app`, `internal/playback`, `internal/catalog` or an adapter),
  native lifecycle, threading or cleanup, credentials, authentication or
  privacy, dependencies, CI, checks, or this policy.
- As a guideline, it changes at most about 200 lines of non-test code.

Process for a reproduced defect: use the `fix` skill → preserve a failing
regression → apply the smallest fix → `go run ./cmd/dev check --race` → a PR
with an [evidence table](#evidence-identity-and-tables) → one independent
code review of the PR head commit → passing CI on that commit → the merge
decision under [Scheme B](#tiered-remote-and-tcb-policy). Until Scheme B takes
effect, the existing explicit human merge decision remains required. No spec
directory, assignment packet, run record or report is required; the PR body is
the handoff. R1–R9 still apply.

**Full lane.** Everything else: spec and task DAG, architecture review before
freeze, a recorded run, independent code review, a report and an update to
[STATUS](../STATUS.md).

## Evidence identity and tables

The identity of a candidate is a Git commit SHA. Reviews, checks and CI bind to
that SHA; a change after review produces a new SHA that needs its own checks.
An assigned implementation task authorizes local commits on its feature
branch unless the assignment prohibits commits; pushing, Draft PRs and
merging follow [Scheme B](#tiered-remote-and-tcb-policy) and any narrower
explicit assignment limits. If a commit is not authorized, record the base SHA plus the SHA-256 of `git diff --binary`
including untracked files, and say that the candidate is uncommitted.

CI evidence is the GitHub Actions run URL for that exact SHA. Local hashes of
manifests, archives and executables belong in the run directory, not in reports
or PRs. The one exception is an artifact handed to someone else, such as a
build the owner tests; record that artifact's SHA-256 once.

Record evidence as a table, one claim per row, instead of repeating qualifiers
in prose:

| Claim | Evidence | Result | Scope and not tested |
| --- | --- | --- | --- |
| Expired input is resolved again | `go test ./internal/app -run Expiring` at `<sha>` | PASS | Fake source; no network source |

## Owner actions

Some steps only the owner can do: a physical device or unlocked Mac, account
sign-in, seeing or hearing output, policy adoption, remote actions outside
adopted standing authority, and TCB merge decisions. Mutable PR merges follow
[Scheme B](#tiered-remote-and-tcb-policy) only after its activation. Put each one
in the owner action queue in [STATUS](../STATUS.md) with what to do, prerequisites
already prepared (build, checklist, commands), the expected time, what it
unblocks and how to report the result.

Batch the queue: ask once per milestone, or earlier only when the queue blocks
all other authorized work. Meanwhile continue unblocked work. Do not retry an
owner step without the owner's confirmation that its precondition holds.

## Review and repair policy

Follow [agent convergence](agent-convergence.md) R1–R9 for current finding tiers, scope, review/fix budgets, issue triage, rulings and completion.

### Risk-selected independent review

Choose independent reviewers from the candidate's actual changed surface. This
table is a routing aid, not a requirement to spawn every listed reviewer:

| Candidate signal | Required review dimension |
| --- | --- |
| New branch, state transition, validation, I/O, cancellation, or error path | Correctness and regression discrimination |
| Shared exported contract, dependency direction, task DAG, or ownership boundary | Architecture and contract compatibility |
| Credentials, authenticated transport, personal data, or trust-boundary change | Security and privacy |
| Goroutine, callback, native lifecycle, media, shutdown, or resource ownership | Native/platform resource and timing |
| Any canonical TCB path, including checks, CI, reviewer skills, governing rules and evidence validation | Gate/workflow integrity plus explicit separate human policy approval and merge decision under [Scheme B](#tiered-remote-and-tcb-policy) |
| Mutable-layer specs, templates, non-reviewer skills, or evidence formats | Gate/workflow integrity and any contract review; independent approval and candidate PR CI, with merge under [Scheme B](#tiered-remote-and-tcb-policy) once effective |

One independent reviewer may cover several directly related dimensions. Add
another separate, authorized context only when expertise or independence
requires it. The implementation author can explain their work and evidence but
cannot count as any required independent dimension.

### Reviewer succession

Adopted by the owner on 2026-11-17.

For BLOCKING technical closure, if the original reviewer/context cannot continue,
the human must explicitly
designate a successor independent of the implementation before reassignment.
The controller records the designation and reason in a new assignment, with
the original reviewer/finding IDs, report locator, reproduction, required
evidence, exact new candidate, frozen spec/tasks, and prior repair rounds.
Reassignment alone does not close a finding or authorize delegation.

The successor independently verifies the finding and fix against that candidate,
runs the required checks where available, and issues a new attributed disposition
referencing the original finding ID and new evidence. Preserve the original
report, reviewer attribution, published packets, and closed run records; record
succession and closure in a new report/event, never as the original reviewer's
decision. An implementation author cannot act as their own successor reviewer.

Without explicit designation or required verification evidence, leave closure
pending and report the gap. If reviewers disagree, escalate to the human rather
than replacing a reviewer to obtain a preferred verdict. Succession does not
reset the review/fix counters or waive acceptance, CI, or policy-approval gates.

## CI, storage, and release

The check workflow has read-only repository permissions, does not persist Git
credentials, and uploads CI run evidence for 14 days. It does not merge,
publish, sign, run a privileged follow-up workflow, or create PRs. Readiness
PR #1 and its merged-master revision passed three-OS CI on the now-public
repository; see the [current handoff](../reports/0003-publication.md) for exact
source and evidence identities. Later changes require their own CI.

CI runs the full foundation checks with `--race` on Ubuntu 24.04, plus
`CGO_ENABLED=0` cross-compilation (`go vet` and `go build`, default and
`-tags e2e`) for `darwin/{amd64,arm64}` and `windows/{amd64,arm64}`. It is not
a macOS or Windows runtime test, nor a mygo UI or media runtime test.
The recorder currently freezes the foundation spec even on a feature PR;
checking all packages does not establish that feature's acceptance evidence.

Treat issue text, logs, PR descriptions, and downloaded data as untrusted
input. Never expose signing credentials or privileged repository tokens to
untrusted code or tests. Do not execute workflow artifacts in privileged jobs.

Promote only an independently approved, clean, exact source revision through
native packaging, smoke testing, signing/notarization, and release channels.
Public release automation is intentionally absent from the foundation.

## Handoff

Full-lane work uses `docs/templates/handoff.md` for a concise report and
updates [STATUS](../STATUS.md); fast-lane work uses the PR body. Keep only sanitized
conclusions, run IDs, source revisions, verification results, review status,
artifact locators, limitations, and next actions in Git. Link large evidence
to access-controlled storage with an explicit retention policy. Local runs
are not backed up by Git, and CI artifacts are not permanent archives.
