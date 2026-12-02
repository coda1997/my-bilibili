# Assignment: architecture review / 0029 homepage recommendations

## Identity and authority

- Role: independent architecture review, assigned by the planning controller
  to Einstein (`01a1f44c-f77a-7db2-8c98-912246067637`). The owner asked to
  continue serially; review is read-only, not parallel implementation. Standing delegation
  applies. No credentials, account use, live service checks, candidate edits,
  freeze, commits, issues or remote actions.
- Working tree: `master` at `a3e8fe00d958e7025662e2570887eb7c1baa49d9`.
  Uncommitted 0028 product and smoke context: SHA-256
  `e9ac88d8b8eae3ece5edf741c67fa515be138d24896504399cd775308202fe8e`
  of full-index binary diff from HEAD over `cmd` and `internal`, including
  untracked files via a temporary index. This is inspection context, not an
  integrated base or implementation evidence for 0029.
- Round 1 exact inputs (SHA-256):
  - Spec: `092a224c57554343cd2828adb693641fadbd7c065f55edcbe34e4ce74c79d9d5`.
  - Tasks: `27b1c0d282d0db337b2308566774c39920db1684d336c8b2e6829167a79e2c1a`.
  - Candidate diff: `371c40850e515b0a1b3ade0447976daec07e1e2ce3cd801d875ac2e9691d8e20`
    (concatenation of `git diff --no-index --binary -- /dev/null <file>` for
    the spec and tasks, spec first, from repository root).
  - This packet and STATUS are workflow metadata outside the contract diff.
- Policy: [R1–R9](../../docs/agent-convergence.md). At dispatch: round 1,
  fix attempts 0, repeated failures 0, new issues 0/5 with no filing
  authority; this directory is the finding inventory destination.
  No policy change, reviewer succession, prior 0029 run or satisfied task.
  The prior 0028 run `20261119T125417Z-76aa1499b235` closed `needs-human`,
  not owner-accepted or integrated.

## Context and boundaries

- Start with [STATUS](../../STATUS.md), [architecture](../../docs/architecture.md),
  [workflow](../../docs/workflow.md), the [0029 proposal](spec.md),
  [DAG](tasks.json) and [0028 contract](../0028-macos-browse-player/spec.md).
  Source-evidence limits and the decision gate are in 0029; no successful live
  feed verification or API permission is asserted.
- Inspect `internal/catalog`, `internal/adapters/bilibili/catalog`,
  `internal/adapters/bilibili/transport`, `cmd/my-bilibili` and the
  recommendation/navigation files in `internal/desktop`. The existing Mac
  evidence path is in `cmd/preview-smoke` and [testing](../../docs/testing.md).
  Keep the P0 verifier and older fixture scenarios read-only and unexpanded.
- Reviewer write paths: none. Tests, if used, must be offline and follow
  Go 1.27.3 prerequisites; no native/live check required in this review.
  Do not read Keychain, browser profiles, cookies, normal history, private
  media or run internals. No issue search or filing is needed.

## Work and return contract

Review REC-AC-01 through REC-AC-04 and REC-001 → REC-002 → REC-003. Assess
source decision and freeze prerequisites; separation from search, popular,
P0 verification and 0028 acceptance; attempt cancellation, UI/scope identity
and ownership; cover/credential placement; stale/interleaved input; and
whether the required negative cases and native/live evidence distinguish the
proposed behaviors. Evaluate the draft for readiness to pursue **source
validation**, not permission to freeze or implement.

Use the [review format](../../docs/templates/review.md). Return independence,
exact input identities, actual checks, findings with R1 tiers and R6 rulings
where applicable, observed versus inferred, current counters and
proceed/request-changes/needs-human recommendation. Any open source or owner
gate is not technical approval. Only the assigned reviewer closes their
blocking findings; the controller owns the next action and review ledger.

## Review ledger

| Round | Exact contract | Result |
| --- | --- | --- |
| 1 | Round 1 hashes above | Request changes before freeze; source-validation plan preparation may proceed. Four blockers below. |
| 2 | Spec `f6b4f2cca9a47ed526dcf4beeb8e5843e378a7b40ebce8610bd0c0292a127088`; tasks `b7e2f2be38774f8a1ec8a97965c7904988c0b996db5e4d6a09dd7099ff135569`; spec-first binary diff `d685efed011cea3ecf9fd7b86b78b7d8665af246a53a0f8f45f04282ec7be4f0` | Einstein closed REC-AR-01–04 after rechecking exact hashes, responses and relevant code. Proceed with preparing source validation only; not eligible for freeze. |

| Finding | Tier and observed gap | Round 2 response |
| --- | --- | --- |
| REC-AR-01 | Blocking, class 1. Existing preparation can outlive a canceled waiter. | If required, cold preparation belongs to the feed attempt and drains before readmission; no detached worker is started or extended on its behalf. Test held preparation alongside independent Search. |
| REC-AR-02 | Blocking, class 1. Anonymous transport need not mean confirmed sign-out; an old action may match a new control's label. | Pin eligible phase and scope/epoch, bind actions to lifecycle identity, reject stale input before I/O, and require zero work if hidden or unresolved. |
| REC-AR-03 | Blocking, class 2 (high). CDN origin alone permits sensitive data in a cover URL. | Require exact host and reviewed public-object path, reject userinfo/ports/fragments/all query components before storage, and assert zero cover requests for rejected shapes. |
| REC-AR-04 | Blocking, class 4. Static browse does not exercise replacement or no-reload. | Use a separate tagged counted two-batch scene and native scroll/refresh/Play/Back assertions; retain static browse and its existing predicates. |

Round 1 R6 ruling (Einstein): REC-AR-03 BLOCKING, because origin-only
validation cannot prevent forwarding sensitive or tracking query data.
Round 2 R6 ruling (Einstein): REC-AR-03 not BLOCKING, because validation
must reject disallowed cover URLs before any HTTP request and the required
zero-request test distinguishes the guard. Exact CDN allowlist still needs
source evidence. Reviewer checks were static; no live or native execution.

Current counters: 2/3 formal reviews, 1/3 submitted repair iterations,
0 repeated validation failures, 0/5 remote issues and no open draft
findings. No issue search or filing authorized. The source permission and
response contract remain unverified. Next: prepare exact bounded guest
validation for separate owner authorization and obtain the 0028 walkthrough
and integrated base. Re-review source decisions before freeze. Found, not
done: the separate Ubuntu fullscreen observation stays in STATUS; outside
scope, no filing authority.

## Planning validation

| Claim | Evidence | Result | Scope |
| --- | --- | --- | --- |
| Round 2 spec and task graph validate | `GOTOOLCHAIN=local GOWORK=off go run ./cmd/dev check --race` (Go 1.27.3, darwin/arm64), new-file whitespace checks | Passed | Repo schema/inventory and existing dirty 0028 normal build; not product acceptance or live source evidence. |
| Existing tagged client remains intact | `go test -count=1 -race -tags e2e ./cmd/my-bilibili` under the same environment | Passed | Offline 0028 baseline only. No new native smoke or feature implementation. |
| Actual first batch and manual replacement work in both proposed modes | Candidate route found in published third-party probe; anonymous public homepage GET returned a verification page | Not verified | No direct feed read, Keychain access, account operation or live playback performed. |

## Pre-freeze architecture re-review (2026-12-02, Option 1 Guest-only)

- Base commit: `57c036455b7e1f20e44cc849ddcff4715a4d42e1` (`origin/master`, merged `0028` PR #25).
- Independent Architecture Reviewer (`0a7cddbf-65d3-4967-b180-a79ac75a8231`, neon read-only subagent):
  - Round 1/3 (`spec` `f2a2317a...`, `tasks` `a8a356bc...`): `request-changes` (`REC-AR-05`..`07` BLOCKING, `REC-AR-08`..`10` ADVISORY).
  - Round 2/3 (`spec` `c56fc74e5b4a5f3bebcd7770ef5715475c283dce8613cc788a78d520d8ec83b9`, `tasks` `acc08bdbf88911108fd9eb4789c5fa76c60715e07b7c449b9ccda14201cb541c`): **`proceed`** — `REC-AR-05`..`10` closed, 0 open findings, eligible to freeze and dispatch `REC-001` -> `REC-002` -> `REC-003`.
