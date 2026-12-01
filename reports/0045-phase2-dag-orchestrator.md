# Handoff: 0032-go-dag-orchestrator

Follow [agent convergence](../docs/agent-convergence.md) R5/R6/R7/R9 for triage, rulings, evidence and completion/context-reset re-orientation.

- Date: 2026-12-01
- Run ID: `20261201T150239Z-b02ea5728467` (Schema v2, local worktree `.agent/worktrees/phase2-dag-orchestrator`)
- Lane: full
- Candidate commit SHA: `b1419cc6787f535eb60440c6832138cec1cd9cb5` (branch `codex/phase2-dag-orchestrator`, base `origin/master` `2456de06b448bedbeca0c7b3c3fd39f0ba21238d`; this handoff report and `STATUS.md` update are recorded in the following docs-only commit without altering any reviewed Go code)
- CI run URL for that SHA: `not run` (local branch only; awaiting owner push/Draft PR authorization for Ubuntu `Check (ubuntu-24.04)`)
- Execution outcome: local implementation, full `--race` checks, cross-compilation matrix, and independent neon architecture & code reviews complete; `needs-human` for push/PR, Ubuntu PR CI, and separate human policy/merge approval
- Independent review status:
  - Architecture review: **approved (`proceed`)** in Round 2/3 by independent read-only neon subagent (`65c57d9e-7914-4b9b-9171-f3b37a2396f2`); closed `ORC-ARCH-001`..`ORC-ARCH-007` prior to freeze at `84f5428`.
  - Code review: **approved (`approve`)** in Round 1/3 on exact candidate `b1419cc6787f535eb60440c6832138cec1cd9cb5` by independent read-only neon subagent (`c38786aa-5247-45db-95e3-439da793c1a3`); `0` `BLOCKING` findings, `4` `ADVISORY` findings (`CR-01`..`CR-04`).
- Findings and separate human policy-approval status:
  - `0` open `BLOCKING` findings; `0` high-severity claims (R6).
  - `CR-01`, `CR-02`, `CR-03` (`ADVISORY`): dispositioned under R2 to the local follow-up list in [STATUS](../STATUS.md) (below R5 standalone remote-issue threshold; no spec violation or evidenced harm on normal paths).
  - `CR-04` (`ADVISORY`): addressed in this handoff commit by updating [STATUS](../STATUS.md) with the host-verified `b1419cc` 7/7 `--race` check and independent review evidence.
  - **Separate human policy approval:** **pending** (required on the PR before merge because this change introduces `internal/orchestrator` and modifies `cmd/dev` and workflow documentation).
- Policy version; cumulative review/fix/failure counts and issue budget: `docs/agent-convergence.md` (owner-approved 2026-11-16); architecture review `2/3` rounds, code review `1/3` rounds, `0/3` fix iterations across `ORC-001`..`ORC-004`, `0/3` repeated failures, `0/5` remote issues filed.

## Original goal and done criteria

- Original goal and locked scope: Deliver Phase 2 deterministic Go Task-DAG controller (`internal/orchestrator`), `cmd/dev orchestrate` CLI (`plan`, `packet`, `run`), offline `-race` tests, and updated workflow/architecture/testing/STATUS docs under [spec 0032](../specs/0032-go-dag-orchestrator/spec.md) (`ORC-001`..`ORC-004`, `ORC-AC-01`..`ORC-AC-04`), with zero changes to `internal/{spec,runlog,check,architecture}`, `.github/workflows/check.yml`, product packages, or the primary checkout containing uncommitted `0028`/`0029` work.

| Done criterion | Candidate-specific evidence | Result or remaining gap |
| --- | --- | --- |
| `ORC-AC-01` (DAG wave planner & context packet renderer) | Commit `b395d3e` (`internal/orchestrator/{dag,dag_test,packet,packet_test}.go`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), `go test -count=1 -race ./internal/orchestrator`, and dogfooded `dev orchestrate plan` / `packet` at `b1419cc`. | PASS (macOS arm64); Ubuntu PR CI pending |
| `ORC-AC-02` (Pluggable CLI runner, Git worktree/squash/rollback, atomic state) | Commit `356bf06` (`internal/orchestrator/{runner,runner_test,git,git_test,state,state_test}.go`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), `go test -count=1 -race ./internal/orchestrator`, `CGO_ENABLED=0` cross-builds at `b1419cc`. | PASS (macOS arm64); Ubuntu PR CI pending; Windows runtime `not-tested` |
| `ORC-AC-03` (Wave controller, R4 repair/halt, atomic rollback, `--resume`, review gate) | Commit `6a1c693` (`internal/orchestrator/{controller,controller_test}.go`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`) and `go test -count=1 -race ./internal/orchestrator` (parallel waves, R4 halts/override resume, rollback, command/handoff reviewer gates) at `b1419cc`. | PASS (macOS arm64); Ubuntu PR CI pending; Windows runtime `not-tested` |
| `ORC-AC-04` (`dev orchestrate` CLI, offline subprocess tests, docs/STATUS) | Commit `b1419cc` (`cmd/dev/{main,orchestrate,orchestrate_test}.go`, `docs/{architecture,workflow,testing}.md`, `STATUS.md`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), full 7/7 `dev check --race`, 4-target `CGO_ENABLED=0` cross-compilation, and independent neon code review (`approve`). | PASS (macOS arm64); Ubuntu PR CI and separate human policy approval pending |

## Delivered

- Three-party execution model verified end-to-end: neon orchestrator (planning, worktree isolation, scope/check verification, integration), isolated `codex` (`copilot/gpt-6.1-sol`, `high` effort) workers across Waves 1–3 (`ORC-001` & `ORC-002` in parallel, then `ORC-003`, then `ORC-004`), and fresh-context read-only neon independent architecture & code reviewers.
- `internal/orchestrator`:
  - `dag.go`, `dag_test.go`: strict `TaskJSON` == `Definition` validation, SHA-256 digests, earliest-wave Kahn topological sort, lexicographical ordering, case-insensitive within-wave `write_paths` disjointness checks.
  - `packet.go`, `packet_test.go`: deterministic Markdown assignment/review packet renderer extracting verbatim `### <AC-ID>` sections from `spec.md` with explicit authority limits.
  - `runner.go`, `runner_test.go`: non-shell `exec.CommandContext` runner (`codex-gpt-6.1-sol-high` and `custom` profiles), `-s workspace-write` vs `-s read-only` sandbox selection, 4 MiB output bounds, timeout tracking, `os.Lstat` regular-file/no-symlink `OutputFile` readback, canonical `ExecSpec.Identity()`.
  - `git.go`, `git_test.go`: validated `.agent/` worktree roots, detached worktree create/remove, `VerifyWorktreeScope` parity with `dev verify-scope` (including `--no-renames` rename-into-scope and staged-only union), single-parent `CommitWorktreeChanges` squashing with `IsAncestor` guard, `CherryPickCommit` conflict abort, `ResetCheckoutHard`, and `VerifyWorktreeUnchanged`.
  - `state.go`, `state_test.go`: atomic temp+sync+rename `.agent/orchestrator/<run-id>.json` persistence rejecting symlinks and unknown JSON fields.
  - `controller.go`, `controller_test.go`: wave-by-wave DAG execution, `MaxParallel` concurrency with serialized `gitAdminMu` and `stateMu`, `NormalizeFailureSignature` (`<= 200` valid UTF-8 bytes), absent-scope `runlog.BudgetStatus` defaults, fresh worktrees per repair attempt, R4 3x-failure & 3-fix halts with `dev run override` resumption, atomic wave rollback to `waveBaseSHA` on conflict or post-wave check failure, `--resume` ancestor/hash/idempotency verification, and `handoff` / `command` independent review gates.
- `cmd/dev`: `dev orchestrate plan`, `dev orchestrate packet`, and `dev orchestrate run` with strict flag mutual-exclusion guards, revision hardening, structured halt JSON summaries, and portable offline subprocess CLI tests.
- Documentation: updated `docs/architecture.md`, `docs/workflow.md`, `docs/testing.md`, and `STATUS.md`.
- Observed vs inferred: All unit, race, subprocess CLI, architecture-boundary, and cross-compile results were directly observed on `darwin/arm64` (`go1.27.3`, `GOTOOLCHAIN=local GOWORK=off`). Ubuntu PR CI execution, live `codex` worker execution through `dev orchestrate run`, and real Windows `git worktree` runtime behavior were not executed here and remain explicitly scoped/not-tested.
- Contract relied on: Frozen [spec 0032](../specs/0032-go-dag-orchestrator/spec.md) (`819e574e1a...`), [tasks.json](../specs/0032-go-dag-orchestrator/tasks.json) (`67f0a1dd83...`), `internal/spec`, `internal/runlog`, `internal/check`, `docs/workflow.md`, and `docs/agent-convergence.md`.

## Verification

| Claim | Evidence (command, CI run URL, report) | Result | Scope and not tested |
| --- | --- | --- | --- |
| Every task modified only its assigned `write_paths` | `go run ./cmd/dev verify-scope --spec specs/0032-go-dag-orchestrator --task ORC-00{1..4}` across `b395d3e`, `356bf06`, `6a1c693`, `b1419cc` | PASS | Deterministic Git scope check; not a filesystem sandbox |
| Full canonical check suite passes with `-race` on reviewed code candidate | `GOTOOLCHAIN=local GOWORK=off go run ./cmd/dev check --run 20261201T150239Z-b02ea5728467 --race` at `b1419cc` (and independently re-run read-only by neon code reviewer) | PASS (7/7 steps) | macOS arm64 host; Ubuntu PR CI pending |
| Cross-OS `CGO_ENABLED=0` compilation & vet match CI matrix | `CGO_ENABLED=0 GOOS={darwin,windows} GOARCH={amd64,arm64} go vet/build` (default and `-tags e2e`) at `b1419cc` | PASS | Compilation & vet only; real Windows runtime `git worktree` execution `not-tested` |
| Dogfooded `dev orchestrate plan` and `packet` work on `0032` | `go run ./cmd/dev orchestrate plan --spec specs/0032-go-dag-orchestrator` and `dev orchestrate packet --role code-review --base 2456de0 --head b1419cc` (saved as `evidence/code-review-packet-r1.md`) | PASS | Local macOS arm64; `dev orchestrate run` exercised offline with deterministic subprocess helpers, not live LLM CLI |
| Independent architecture and code reviews completed | Neon architecture review (`65c57d9e-7914-4b9b-9171-f3b37a2396f2`, Round 2/3 `proceed`); neon code review (`c38786aa-5247-45db-95e3-439da793c1a3`, Round 1/3 `approve` at `b1419cc`, 0 `BLOCKING`, 4 `ADVISORY`) | PASS | Technical review only; separate human policy/merge approval still required |
| Ubuntu PR CI (`Check (ubuntu-24.04)`) | Not yet run (branch not pushed) | NOT RUN | Requires owner authorization to push `codex/phase2-dag-orchestrator` and open PR |

## Not completed

- Pushing `codex/phase2-dag-orchestrator` and opening a Draft PR for GitHub Actions `Check (ubuntu-24.04)` (requires explicit owner authorization).
- Separate human policy approval and merge decision on the PR (`internal/orchestrator`, `cmd/dev`, workflow docs).
- Real Windows runtime testing of `git worktree` orchestration (`not-tested`; P2 platform per ADR 0005).

## Found, not done

No defects outside scope. Four in-scope `ADVISORY` items from independent code review Round 1 (`c38786aa-5247-45db-95e3-439da793c1a3`):

- `CR-01` (medium, `ADVISORY`, `internal/orchestrator/controller.go:746-757`): prioritize `Agent error` and `OutputMessage` ahead of raw `Stdout`/`Stderr` in the 4 MiB `controllerAgentLog` cap so noisy subprocess logs cannot truncate `-o {output_file}` reports. Disposition: deferred to local follow-up list (below R5 standalone filing threshold; no spec violation).
- `CR-02` (low, `ADVISORY`, `internal/orchestrator/git.go:28-38`): reject `.agent/runs` and `.agent/orchestrator` (and descendants) in `ValidateWorktreeRoot` to prevent operator misconfiguration from interfering with `dev run list`. Disposition: deferred to local follow-up list (default `.agent/worktrees` does not collide; below R5 threshold).
- `CR-03` (low, `ADVISORY`, `internal/orchestrator/git.go:126-141`): run `git worktree prune` even when `os.Lstat(path)` returns `os.ErrNotExist` in `RemoveWorktree` to recover cleanly after external directory deletion. Disposition: deferred to local follow-up list (fails closed safely; below R5 threshold).
- `CR-04` (low, `ADVISORY`, `STATUS.md:89`): replace stale ORC-004 sandbox check note in `STATUS.md` with host-verified `b1419cc` 7/7 `--race` check and review status. Disposition: **addressed** in this handoff commit.
- Follow-up: Single local advisory batch recorded in [STATUS](../STATUS.md#follow-ups) (`0` remote issues filed).

## Next action

- **Owner:** authorize pushing `codex/phase2-dag-orchestrator` and opening a Draft PR so GitHub Actions runs `Check (ubuntu-24.04)` on the exact candidate; then review the control-plane/policy changes and decide policy adoption and merge.
- **Next agent:** read [STATUS](../STATUS.md) and this handoff; once PR CI passes and the owner merges Phase 2, clean up `.agent/worktrees/phase2-dag-orchestrator` and proceed to either Phase 3 (`dev metrics` / `dev reflect` + frozen `evals/` benchmark suite) or the owner's `0028`/`0029` desktop client slices.
