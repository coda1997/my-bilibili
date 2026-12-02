# Assignment: architecture review / 0028 macOS browse and return

## Identity and authority

- Role: independent architecture review, dispatched by the planning
  controller to Singer (`01a1f3ca-e08d-7cf0-be1e-d0e1be6baaf1`).
- The owner confirmed the macOS UI concept and asked to continue with the
  proposed specification for recommendation → same-window player → return.
  The standing delegation instruction applies to this read-only review.
  No product edit, freeze, live service/account use, commit or remote action.
- Base: `master` at `a3e8fe00d958e7025662e2570887eb7c1baa49d9`.
  Uncommitted candidate: only `spec.md` and `tasks.json` under this directory.
  The assignment is review metadata, not one of the reviewed contract inputs.
- Round 1 exact inputs (SHA-256):
  - Spec: `9ffc2e01d3e7c37a5f61d6279570d6d277fbe6bd6c66f33db1794ac0011fd543`.
  - Tasks: `c010768d8517615eeabff969940db6fa67f4f5592611fa9c1583d3d05ccbed7f`.
  - Binary two-file no-index diff (spec first): `5d0129f2a837c9c4408ec4f0fea0f65b3c6784813bf75d38a38bb962d414d79e`.
- Policy: [R1–R9](../../docs/agent-convergence.md) at the base. At dispatch:
  round 1, repairs 0, repeated failures 0, new issues 0/5 (no filing
  authority). Reviewer succession and policy change are not applicable.
- No frozen run or satisfied implementation tasks. Architecture review does
  not authorize a task-scope policy exception or implementation.

## Context and boundaries

- Start with [STATUS](../../STATUS.md), [architecture](../../docs/architecture.md),
  [workflow](../../docs/workflow.md), the [proposal](spec.md) and [DAG](tasks.json).
- Inspect the shell and real player in `internal/desktop`, and the composition,
  fixture setup and media ownership in `cmd/my-bilibili`. Use the existing
  offline driver assertions in `cmd/preview-smoke` to evaluate the evidence
  plan. No other review inputs or candidate files are frozen.
- Read-only candidate; no reviewer write paths. Use file/line evidence or
  isolated scratch if needed. No real Keychain, history, accounts, credentials,
  signed URLs, media screenshots or service requests.
- Scope ends at offline recommendation browsing and retained P0 flows.
  Real recommendations, follow updates and remote history/favorites are
  separate; the Ubuntu fullscreen observation remains in STATUS.

## Work and return contract

Review BROWSE-AC-01 through BROWSE-AC-05 for observable behavior, ownership,
conditional mount/retry, cancellation and pending join, fixture isolation,
test feasibility and discriminating regression evidence. Assess compatibility
of Back versus temporary panes and the P0 search/open/history/account flows.
Check the draft DAG scopes and required evidence; native execution is not
required for reviewing the unimplemented contract.

Use the [review format](../../docs/templates/review.md). Return actual checks,
exact identities, consolidated findings and R1/R6 rulings, observed behavior
versus inference, any out-of-scope follow-up and a proceed/request-changes/
needs-human recommendation. Only this independent reviewer may close their
blocking findings; the controller owns the handoff and counters.

## Review ledger

| Round | Exact contract | Result |
| --- | --- | --- |
| 1 | Round 1 hashes above | Request changes: six blocking findings; AR-02 and AR-03 independently ruled blocking (high severity). |
| 2 | Spec `677fb49cc55f3e7ca5fa7cee657fe935e8aaa2e3d283c42c504cd65242f44c54`; tasks `e77611a76caf6829405cae17d344911c7c878b05d083dfddf2d3261281289fb5`; spec-first binary diff `e318bebdff86149de3fb61464ffe9bc0f86df76ba57be9a89367869704cdb64e` | Request changes. AR-01, AR-03, AR-04 and AR-05 closed. AR-02 (class 1, high) and AR-06 (class 5) remained blocking. |
| 3 | Spec `95fb71e2dd82b70823f5c2da9ce947a32304f4e063802b007dd584600460f2f2`; tasks `6dd2b56a56b3ebcdd76a1f4f6c48209ce99b18f44c0fc20f8212cb6fc9cec7b4`; spec-first binary diff `4abd676f73ca6fddc9c87a623cad52fdd5bc419ca1a65b53de45a1aeb6ee0f45` | Proceed. Singer verified base and all three hashes before and after the read-only review, closed AR-02 and AR-06 and retained the other four closures. No freeze or implementation performed. |

| Finding | Tier and observed gap in round 1 | Round 2 response |
| --- | --- | --- |
| AR-01 | Blocking, class 7. Today `syncViews` selects the player on mount; the draft left the loading-to-Back identity/notification and guarding behavior unspecified. | Pin synchronous acceptance, tagged view updates/actions, and retirement through native disposal and source/loader join. Specify stale-A Retry and pre-paint close tests. |
| AR-02 | Blocking, class 1 (high). `app` can apply Continue's autoplay after an already-mounted detail is ready. | Require eligibility and confirmed pause before hiding; otherwise cancel a latent open or keep a failed-to-pause player visible. Test held Continue, late pause and revocation. |
| AR-03 | Blocking, class 2 (high). The existing fixture accepts an external history directory; isolation cannot rely on its name or final component. | Browse uses a process-local memory store, rejects path input before filesystem access, and tests synthetic paths and aliases unchanged. |
| AR-04 | Blocking, class 1. Parse-first Enter would prevent using a valid BV as a P0 search keyword. | Separate explicit search and open on one field; invalid input performs no I/O and retains the visit. |
| AR-05 | Blocking, class 7. Existing routes/cover discovery do not supply all 18 cards or cold covers without prior catalog traffic. | Pin the full tagged mapping and scope-owned cover source; test every mapping and cold covers without Search. |
| AR-06 | Blocking, class 5. Existing generic native picture, focus tree and revocation evidence cannot establish the exact restored card, part or Back drain. | Use real wheel, actual focus and geometry, exact synthetic IDs, advancing current-engine media with part markers and a separate Back predicate with negative controls. |

Round 2 R6 rulings: AR-02 BLOCKING, because a paused snapshot can predate
queued native Play/Pause; AR-03 not BLOCKING, because browse has no
disk-history path and rejects the override before access.

| Open finding after round 2 | Round 3 response |
| --- | --- |
| AR-02 | Add an adapter-local pause witness tied to the latest Play/Pause command reply and a fresh native property check. Recheck engine, navigation and suspend attempt. The deferred Play/Pause regression must hold the route through a pre-command paused snapshot and release of Play alone. |
| AR-06 | Require two fitted-video captures showing distinct pixels with overlays absent, correct marker, advancing time, and constant window/navigation/CID/engine generation. Reject a frozen correct-marker frame even when the clock advances. |

Final R6 rulings: AR-02 not BLOCKING, because a current-engine native
command acknowledgment and pause property witness now gate hiding the
player; AR-03 retains its round-2 not-blocking ruling.

Final counters: 3/3 formal reviews, 3/3 repair attempts (including the
first unapplied patch), no open findings, 0/5 remote issues. No filing
authority and no deduplication claim. Found, not done:
hardening the older externally supplied fixture history paths is a separate
test-harness follow-up; the existing driver continues to own their scratch
paths. Ubuntu fullscreen remains tracked in [STATUS](../../STATUS.md) and
is not changed here.

## Planning validation

| Claim | Evidence | Result | Scope |
| --- | --- | --- | --- |
| Round 3 packet validates | `GOTOOLCHAIN=local GOWORK=off go run ./cmd/dev check --race` (Go 1.27.3, darwin/arm64); spec and tasks new-file whitespace checks | Passed | Contract format, workflow, and unchanged application baseline; not a native browse check. |
| Existing tagged client is intact | `go test -count=1 -race -tags e2e ./cmd/my-bilibili` under the same environment | Passed | Existing `e2e` baseline only; new scene is not implemented. |
| Architecture review can proceed to freeze | Singer's round-3 exact-hash static review, relying on the settled command/property and same-generation capture contracts above | Passed | Contract and DAG only; not code, runtime or authorization evidence. |
| Proposed acceptance criteria are exercised in the app | No feature implementation or native browse run | Not verified | Required after separate implementation authorization and freeze. |

Next action: obtain implementation authorization, freeze the exact reviewed
inputs in a new controller run, then assign `BROWSE-001`. None of the three
implementation tasks is satisfied yet.
