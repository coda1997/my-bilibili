# Handoff: 0033-rsi-metrics-reflect-evals

Follow [agent convergence](../docs/agent-convergence.md) R5/R6/R7/R9 for triage, rulings, evidence and completion/context-reset re-orientation.

- Date: 2026-12-02
- Run ID: `20261202T003759Z-54b44c77ff36` (Schema v2, local worktree `.agent/worktrees/phase3-rsi-loop`)
- Lane: full
- Candidate commit SHA: `a114a9b4ff6652f8a617350c1e3c9fb457f70d29` (branch `codex/phase3-rsi-loop`, base `origin/master` `99d2dc14b3da6f821f6f3ba42975863da96c184a`; this handoff report and `STATUS.md` update are recorded in the following docs-only commit without altering any reviewed Go code, evals, or policy text)
- CI run URL for that SHA: `not run` at commit time (Draft PR triggered immediately after this handoff commit; exact `Check (ubuntu-24.04)` run URL recorded in the Draft PR body)
- Execution outcome: local implementation, Round 1 repair (`RSI-CR-01`), full 7/7 `--race` checks, 6/6 offline `dev eval`, 4-target `CGO_ENABLED=0` cross-compilation, and independent neon architecture & code reviews complete; `needs-human` for separate human policy/merge approval on the TCB PR (Scheme B takes effect only upon that approval and merge)
- Independent review status:
  - Architecture review: **approved (`proceed`)** in Round 2/3 by independent read-only neon subagent (`bf9affc5-3d4b-4e81-8532-a8a01a933d29`); closed `RSI-ARCH-001`..`RSI-ARCH-007` prior to freeze at `39b249c`.
  - Code review: **approved (`approve`)** in Round 2/3 on exact code candidate `a114a9b4ff6652f8a617350c1e3c9fb457f70d29` by independent read-only neon subagent (`b72eb3db-0675-4012-a38f-895107dd35b7`); closed `RSI-CR-01` (`BLOCKING [class 1]`, fixed in `a114a9b`), `RSI-CR-02` (`ADVISORY`, addressed in `a114a9b`), and `RSI-CR-03` (`ADVISORY`, closed under R2/R5 as `not-filed`).
- Findings and separate human policy-approval status:
  - `0` open `BLOCKING` findings; `0` high-severity claims (R6).
  - `RSI-CR-03` (`ADVISORY`, `internal/rsi/evals.go:293`): optional `old.Kind != r.Kind` parity check in `CompareEvalReports` — recorded in [STATUS](../STATUS.md#follow-ups) as not-filed under R2/R5 (`SuiteSHA256` already pins the frozen manifest).
  - **Separate human policy approval:** **pending** (required on the PR before merge because Phase 3 adds `internal/rsi` and `evals/`, hardens `internal/orchestrator`, extends `cmd/dev`, and reconciles Scheme B across `AGENTS.md` and governing docs).
- Policy version; cumulative review/fix/failure counts and issue budget: `docs/agent-convergence.md` (owner-approved 2026-11-16; Scheme B pending PR approval & merge); architecture review `2/3` rounds, code review `2/3` rounds, `1/3` fix iterations on `RSI-004` (`0/3` on `RSI-001`..`RSI-003`), `0/3` repeated failures, `0/5` remote issues filed.

## Original goal and done criteria

- Original goal and locked scope: Deliver Phase 3 closed RSI loop (`internal/rsi`, `evals/suite.json`, `dev metrics` / `dev reflect` / `dev eval`), Phase 2 orchestrator advisories `CR-01`..`CR-03`, and reconciled Scheme B tiered remote/TCB policy docs under [spec 0033](../specs/0033-rsi-metrics-reflect-evals/spec.md) (`RSI-001`..`RSI-004`, `RSI-AC-01`..`RSI-AC-04`), with zero changes to `internal/{spec,runlog,check,architecture}`, `.github/workflows/check.yml`, product runtime packages, or the primary checkout containing uncommitted `0028`/`0029` work.

| Done criterion | Candidate-specific evidence | Result or remaining gap |
| --- | --- | --- |
| `RSI-AC-01` (TCB promotion guard, Schema v1/v2 metrics, R8 reflection) | Commit `0fbfcb1` (`internal/rsi/{tcb,metrics,reflect}` + tests, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), `go test -count=1 -race ./internal/rsi`, and dogfooded `dev metrics`/`dev reflect` at `a114a9b`. | PASS (macOS arm64); Ubuntu PR CI pending |
| `RSI-AC-02` (Phase 2 orchestrator advisories `CR-01`..`CR-03`) | Commit `eb00335` (`internal/orchestrator/{controller,git}` + discriminating regression tests, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`) and `go test -count=1 -race ./internal/orchestrator` at `a114a9b`. | PASS (macOS arm64); Ubuntu PR CI pending; Windows runtime `not-tested` |
| `RSI-AC-03` (Frozen offline `evals/suite.json` & A/B TCB comparator) | Commit `673736d` (`evals/suite.json`, `internal/rsi/{evals,evals_test}.go`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), `go test -count=1 -race ./internal/rsi`, and live `dev eval` (`6/6`, 2125 ms) at `a114a9b`. | PASS (macOS arm64); Ubuntu PR CI pending; Windows runtime `not-tested` |
| `RSI-AC-04` (`dev metrics`/`reflect`/`eval` CLI & Scheme B policy reconciliation) | Commits `c6263d5` + `a114a9b` (`cmd/dev/{main,rsi,rsi_test}.go`, `AGENTS.md`, `docs/{architecture,workflow,pull-requests,agent-convergence,testing}.md`, `STATUS.md`, authored by Codex `copilot/gpt-6.1-sol`); `dev verify-scope` (`ok: true`), full 7/7 `dev check --race`, 4-target `CGO_ENABLED=0` cross-builds, and Round 2 neon code review `approve` at `a114a9b`. | PASS (macOS arm64); Ubuntu PR CI and separate human policy/merge approval pending |

## Delivered

- Three-party execution model verified end-to-end: neon orchestrator (planning, dogfooded `dev orchestrate plan`/`packet`, worktree isolation, scope/check verification, integration), isolated `codex` (`copilot/gpt-6.1-sol`, `high` effort) workers across Waves 1–3 plus Round 1 surgical repair, and fresh-context read-only neon independent architecture & code reviewers.
- `internal/rsi`:
  - `tcb.go`, `tcb_test.go`: canonical 11 TCB subtrees and 7 TCB files with case-insensitive matching, `spec.ValidPath` fail-closed validation, sorted non-nil slices, and `PromotionGateHumanPolicy` / `PromotionGateMutableEligible`.
  - `metrics.go`, `metrics_test.go`: Schema v1/v2 run aggregation (`ComputeMetrics`, `CollectMetrics`), `Sequence`-sorted event copies, v2-only means, latest-event `(RunID, FindingID)` deduplication, and deterministic JSON output.
  - `reflect.go`, `reflect_test.go`: automated R8 recurrence detection (`Reflect`, `CollectReflection`), fail-closed validation on invalid non-empty `Finding.File`, `(RunID, FindingID)` deduplication with full observed file union, fail-closed TCB classification when `AffectedFiles` is empty, and non-authoritative proposal notes.
  - `evals.go`, `evals_test.go` + `evals/suite.json`: 6 frozen deterministic offline eval harnesses (`EVAL-001`..`EVAL-006`) with zero shell execution, sanitized per-command Git subprocess isolation (no `os.Setenv`), `os.Lstat` + `file.Stat()` + `os.SameFile` TOCTOU guards, strict `ValidateEvalReport`, and `CompareEvalReports` (rejecting suite-ID/SHA256 drift, case metadata mismatch, regressions, and dirty baselines/candidates).
- `internal/orchestrator`: addressed Phase 2 advisories `CR-01` (`Agent error` + `OutputMessage` prioritized ahead of 4 MiB noisy stdout/stderr), `CR-02` (case-insensitive rejection of `.agent/runs` and `.agent/orchestrator` in `ValidateWorktreeRoot`), and `CR-03` (`git worktree prune` when directory is missing in `RemoveWorktree`) with discriminating tests.
- `cmd/dev`: wired `dev metrics`, `dev reflect`, and `dev eval` (with fail-fast pre-flight validation, `--base` == `baseline.SourceCommit` commit binding, `changedPaths` collected before `--out` write, atomic non-symlink `--out`, and offline CLI tests).
- Policy & docs: reconciled Scheme B tiered remote/TCB policy consistently across `AGENTS.md`, `docs/workflow.md`, `docs/pull-requests.md`, `docs/agent-convergence.md`, `docs/testing.md`, `docs/architecture.md`, and `STATUS.md` (explicitly effective only upon separate human policy approval and merge of the Phase 3 PR).
- Observed vs inferred: All unit, `-race`, CLI, `dev eval` (6/6), 7/7 `dev check --race`, and 4-target `CGO_ENABLED=0` cross-compile checks were directly observed on `darwin/arm64` (`go1.27.3`, `GOTOOLCHAIN=local GOWORK=off`). Ubuntu PR CI runs on the Draft PR; real Windows runtime execution remains `not-tested`.
- Contract relied on: Frozen [spec 0033](../specs/0033-rsi-metrics-reflect-evals/spec.md) (`905f52f3...`), [tasks.json](../specs/0033-rsi-metrics-reflect-evals/tasks.json) (`f4e70d22...`), `internal/{spec,runlog,check,orchestrator}`, `docs/workflow.md`, and `docs/agent-convergence.md`.

## Verification

| Claim | Evidence (command, CI run URL, report) | Result | Scope and not tested |
| --- | --- | --- | --- |
| Every task & repair modified only assigned `write_paths` | `go run ./cmd/dev verify-scope --spec specs/0033-rsi-metrics-reflect-evals --task RSI-00{1..4}` across `0fbfcb1`, `eb00335`, `673736d`, `c6263d5`, `a114a9b` | PASS | Deterministic Git scope check; not a filesystem sandbox |
| Full canonical check suite passes with `-race` on reviewed code candidate | `GOTOOLCHAIN=local GOWORK=off go run ./cmd/dev check --run 20261202T003759Z-54b44c77ff36 --race` at `a114a9b` (and independently re-run read-only by neon code reviewer) | PASS (7/7 steps) | macOS arm64 host; Ubuntu PR CI runs on Draft PR |
| Frozen offline eval suite passes 6/6 on reviewed candidate | `GOTOOLCHAIN=local GOWORK=off go run ./cmd/dev eval` at `a114a9b` (`6/6`, 2125 ms; independently re-run by neon code reviewer, 2190 ms) | PASS (6/6) | Offline deterministic suite; no live LLM calls |
| Cross-OS `CGO_ENABLED=0` compilation & vet match CI matrix | `CGO_ENABLED=0 GOOS={darwin,windows} GOARCH={amd64,arm64} go vet/build` (default and `-tags e2e`) at `a114a9b` | PASS (4/4 targets) | Compilation & vet only; real Windows runtime remains `not-tested` |
| Independent architecture and code reviews completed | Neon architecture review (`bf9affc5-3d4b-4e81-8532-a8a01a933d29`, Round 2/3 `proceed`); neon code review (`b72eb3db-0675-4012-a38f-895107dd35b7`, Round 2/3 `approve` at `a114a9b`, closing `RSI-CR-01`..`03`) | PASS | Technical review only; separate human policy/merge approval required |
| Ubuntu PR CI (`Check (ubuntu-24.04)`) | Triggered on Draft PR immediately following this handoff commit (exact run URL recorded in Draft PR body) | PENDING AT COMMIT | Verified on Draft PR before owner merge decision |

## Not completed

- Separate human policy approval and merge decision on the Phase 3 TCB PR (Scheme B takes effect only after this approval and merge).
- Real Windows runtime testing of `internal/rsi` isolated Git harnesses and atomic file replacement (`not-tested`; P2 platform per ADR 0005).

## Found, not done

No defects outside scope. One low-severity advisory from independent code review (`b72eb3db-0675-4012-a38f-895107dd35b7`):

- `RSI-CR-03` (P3 / low, `ADVISORY`, `internal/rsi/evals.go:293`): optionally assert `old.Kind != r.Kind` in `CompareEvalReports`. Disposition: closed under R2/R5 as `not-filed` (below R5 standalone issue threshold because `SuiteSHA256` already binds the frozen manifest; recorded in [STATUS](../STATUS.md#follow-ups)).
- Follow-up: Single local advisory record in [STATUS](../STATUS.md#follow-ups) (`0/5` remote issues filed).

## Next action

- **Controller:** push `codex/phase3-rsi-loop` and open a Draft PR under owner's standing push/Draft-PR authorization, watch `Check (ubuntu-24.04)`, and record the exact CI run URL in the Draft PR body.
- **Owner:** review the Phase 3 TCB control-plane changes and Scheme B policy adoption once Ubuntu PR CI is green, and decide separate human policy approval and merge.
- **Next agent:** after PR merge, clean up `.agent/worktrees/phase3-rsi-loop` and continue with either desktop client slices (`0028`/`0029`) or Phase 4 maturation.
