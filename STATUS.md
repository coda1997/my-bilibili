# Status

Updated 2026-12-02. The accepted macOS P0 client is on `master`:
[PR #16](https://github.com/coda1997/my-bilibili/pull/16) was squash-merged as
[`ec4e275`](https://github.com/coda1997/my-bilibili/commit/ec4e27514e9021658205b1c0dc1ddb97b0992bac).
The earlier Ubuntu fullscreen fixture timeout on `ec4e275` was stabilized using
virtual time in [PR #17](https://github.com/coda1997/my-bilibili/pull/17)
([`c6a9152`](https://github.com/coda1997/my-bilibili/commit/c6a9152363c29dc80cce881987e7786ac7f4e762)).
Phase 0 workflow hygiene ([PR #20](https://github.com/coda1997/my-bilibili/pull/20),
[`66f00fc`](https://github.com/coda1997/my-bilibili/commit/66f00fc70420d506fbd4fbc50adbd14df0133ab1))
and Ubuntu-race + cross-compilation CI ([PR #21](https://github.com/coda1997/my-bilibili/pull/21),
[`f5a7fd3`](https://github.com/coda1997/my-bilibili/commit/f5a7fd3c305d5a8ef4a137f68324cc33e71b80cf))
have landed on `master`. Phase 1 structured telemetry, R4 guardrails, and
cross-OS import boundaries ([PR #22](https://github.com/coda1997/my-bilibili/pull/22),
`2456de0`) have also landed on `master`.
Phase 2 Go DAG controller and CLI integration
([PR #23](https://github.com/coda1997/my-bilibili/pull/23), `99d2dc1`) have landed
on `master`; [PR #23 CI](https://github.com/coda1997/my-bilibili/actions/runs/46687059742)
passed. Phase 3 metrics, R8 reflection, frozen offline evals, TCB promotion guard
and CLI/policy docs are implemented locally under
[spec 0033](specs/0033-rsi-metrics-reflect-evals/spec.md), pending controller
integration of RSI-004, exact-candidate independent code review, candidate PR CI
and separate human policy/merge approval. Scheme B takes effect only upon that
separate approval and merge of the Phase 3 PR; this candidate grants no new
remote or merge authority. See [verification](#verification-and-availability).

This is the only file that carries current state. Update it in the same change
that moves the state. History lives in `reports/` and `git log`; agents do not
read reports by default. Exact source identity belongs to the assigned run,
review packet, or PR candidate; do not maintain an evergreen base SHA here.

## Product

| Area | State | Where |
| --- | --- | --- |
| Playback engine (libmpv, macOS) | Accepted (M1, 2026-11-13) | [ADR 0008](docs/adr/0008-default-libmpv.md), [report 0025](reports/0025-m1-acceptance.md) |
| Two-part fixture preview app, controls, fullscreen, developer bundle | Merged (PR #9). Owner reported all functions working on 2026-11-16 | [report 0028](reports/0028-m2-fixture-preview.md) |
| Rapid play/pause and seek fixes | Merged (PRs #12, #14) | [0029](reports/0029-playback-intent.md), [0030](reports/0030-seek-queue.md) |
| Playback code promoted out of `experiments/`; expiry-aware `app.Source` | Merged (PR #15, `34e6faf`) | [spec 0024](specs/0024-playback-promotion/spec.md) |
| P0 service probes, QR-host compatibility and empty-text danmaku handling | Merged with P0; the anonymous five-step probe passed | [0033](reports/0033-p0-qr-host-fix.md), [0034](reports/0034-p0-empty-danmaku.md) |
| QR login and Keychain session (P0) | Real scan, Keychain save/readback, service verification and same-binary restart restoration passed on 2026-11-17. The saved session was reused in the real playback checks | [real login and restore](reports/0036-p0-login-restored.md) |
| Asynchronous detail/media loading | Implemented and independently approved at `371428b`; full race and fresh macOS full/source native suites pass (30 + 25 checks) | [0037](reports/0037-p0-async-source.md) |
| Native Chinese danmaku | Implemented and independently approved at `cebd417`; full race, native full/source/danmaku stages (30+25+30 checks) and independent Chinese pixel/timebase verification pass | [0038](reports/0038-p0-native-danmaku.md) |
| Real Bilibili content and local history/resume | Both real parts, native A/V, a quality change, visible danmaku, local history and restart into each saved part verified on macOS at `250c5d7`. Its three review findings were fixed and independently closed at `4443b69` using offline tests and 46 fixture-native checks | [Real-account evidence](reports/0039-p0-real-client.md), [repair and closure](reports/0040-p0-focused-repair.md), [spec 0027](specs/0027-p0-real-client/spec.md) |
| libmpv distribution (bundling, licence, signing) | Not designed; a development library path is hardcoded | — |
| Windows native playback and packaging | P2; not tested. The Windows Go check passed on the merge. | [ADR 0005](docs/adr/0005-platform-priority.md) |

## Milestones

| Milestone | State |
| --- | --- |
| M0 development foundation | Accepted 2026-11-10 |
| M1 macOS playback feasibility | Accepted 2026-11-13 |
| M2 one complete development loop | Merged (PR #9). Owner functional feedback recorded; formal milestone acceptance not recorded |
| M3 one issue-to-PR loop | Accepted 2026-11-17 |
| P0 macOS client | **Accepted and merged.** The owner [accepted `4443b69`](reports/0041-p0-acceptance.md) on 2026-11-18; [PR #16](https://github.com/coda1997/my-bilibili/pull/16) landed on `master` at `ec4e275`. |

Exit criteria are in [stage zero](docs/stage-zero.md).

## Next actions

- Integrate RSI-004 into the Phase 3 candidate ([spec 0033](specs/0033-rsi-metrics-reflect-evals/spec.md)),
  freeze its exact source identity, rerun canonical `dev check --race` in an
  environment permitting local loopback listeners and resolve the observed
  out-of-scope target-smoke failures through the controller, then run all four
  cross-compilation targets and obtain independent code review. Open a
  Draft PR on `codex/phase3-rsi-loop` only with existing explicit remote
  authorization; record candidate PR CI and obtain separate human policy
  approval and merge decision. Technical review/eval eligibility is not policy
  adoption or merge approval.
- Continue post-P0 desktop client slices (`0028` manual walkthrough / `0029`
  bounded guest probe) within their existing approval boundaries.
- After independent code review, the controller writes the sanitized Phase 3
  handoff and records the reviewed candidate and PR CI evidence. Do not treat
  local worker checks or a dirty working tree as clean-candidate acceptance.

## Owner action queue

No owner action or further account verification is pending for P0. Portable
libmpv distribution, signing/notarization, Windows playback and a public
release are separate work.

For Phase 3 (`codex/phase3-rsi-loop`, [spec 0033](specs/0033-rsi-metrics-reflect-evals/spec.md)),
review the prepared candidate and authorize pushing/opening its Draft PR if not
already explicitly authorized, then decide separate human policy adoption and
merge after independent code review and candidate PR CI pass. Review time is
not estimated yet; the controller must supply the exact reviewed candidate,
evidence and proposed policy before this decision. This unblocks Scheme B
activation only upon approval and merge. Every TCB PR always retains a separate
explicit human policy approval and merge decision; the Go controller/eval
report cannot supply either.

## Follow-ups

- P0R-OBS-001/resize-search and the unrelated slider setup failure in the optional mutated run remain local reliability observations. For P0R-AT-001 and the earlier ASY-CODE-001, the local inventory proposes deriving control counts from actual outcomes (no change to trusted checks).
- Add expiry tests for `Toggle` from Ended and reselecting the current part
  (review advisory, spec 0024).
- LOG-ADV-001 was addressed by the account-pane integration at `cc039a8`: an
  unconfirmed save no longer claims no credentials were stored. Disposition
  closed without another review round or remote issue.
- Phase 2 code-review advisories (`CR-01`..`CR-03`, [handoff 0045](reports/0045-phase2-dag-orchestrator.md#found-not-done)):
  addressed in Phase 3 task RSI-002: preserve `Agent error`/`OutputMessage` ahead
  of noisy raw logs, reject reserved run/state worktree roots and prune missing
  worktree registrations. Discriminating regression tests are integrated;
  Phase 3 independent code review and candidate PR CI remain pending. No remote
  issues were filed for these advisories.

## Verification and availability

| Revision / scope | Result | Evidence |
| --- | --- | --- |
| Phase 1 `master` at `2456de0` (PR #22) | Landed: structured telemetry, R4 guardrails, and cross-OS import boundaries; PR CI passed. | [PR #22](https://github.com/coda1997/my-bilibili/pull/22) · [PR #22 CI](https://github.com/coda1997/my-bilibili/actions/runs/45623522978) |
| Phase 2 `master` at `99d2dc1` (PR #23, spec 0032) | Landed: Go DAG controller and CLI integration; candidate PR CI passed. Windows worktree runtime remains `not-tested`. | [PR #23](https://github.com/coda1997/my-bilibili/pull/23) · [PR #23 CI](https://github.com/coda1997/my-bilibili/actions/runs/46687059742) · [Contract](specs/0032-go-dag-orchestrator/spec.md#verification-matrix) |
| Phase 3 RSI-004 local uncommitted worker changes (spec 0033) | CLI/policy docs implemented; targeted race tests across all five assigned packages, the real offline eval (6/6 required), Windows amd64 cross-build and write scope passed on macOS arm64. Canonical spec/workflow validation (20 files), formatting, tidy and vet passed; the full race step failed outside RSI-004 on denied loopback listeners and three target-smoke media-failure assertions, so the final canonical build step was not reached. Clean integrated candidate, independent code review, candidate PR CI and separate human policy/merge approval remain pending; Scheme B is not yet effective. | [Contract](specs/0033-rsi-metrics-reflect-evals/spec.md#verification-matrix) · [Offline checks](docs/testing.md#rsi-offline-checks) |
| `master` push at `f5a7fd3` (PR #21) | Ubuntu race checks and `darwin`/`windows` cross-compilation (`go vet` + `go build`, default and `-tags e2e`) passed. | [Master CI (`f5a7fd3`)](https://github.com/coda1997/my-bilibili/actions/runs/45433019721) |
| `master` push at `a3e8fe0` | macOS and Ubuntu race checks and the Windows check all passed (including stabilized fullscreen fixtures from `c6a9152`). | [Master CI (`a3e8fe0`)](https://github.com/coda1997/my-bilibili/actions/runs/44429566237) · [Master CI (`c6a9152`)](https://github.com/coda1997/my-bilibili/actions/runs/44427348642) |
| PR #16 head `2d3fcd5` (CI tested merge `8e24962`) | macOS and Ubuntu race checks passed; the standard Windows check passed. | [PR CI](https://github.com/coda1997/my-bilibili/actions/runs/44318195874) |
| `master` push at `ec4e275` | macOS and Windows passed; Ubuntu failed in `TestFullscreenCyclesRecheckBeforeNextEntry` (later stabilized in `c6a9152`). | [Post-merge CI](https://github.com/coda1997/my-bilibili/actions/runs/44319474570) |
| Accepted product `4443b69` | Full and tagged Go race checks and 46 macOS fixture checks passed. The original reviewer closed all three findings. | [Repairs](reports/0040-p0-focused-repair.md) · [Owner acceptance](reports/0041-p0-acceptance.md) |
| Real account and playback | QR login and Keychain restore passed. At `250c5d7` both parts played with the saved session, quality switching and visible danmaku were observed, and each part resumed in a fresh process. | [Login](reports/0036-p0-login-restored.md) · [Playback](reports/0039-p0-real-client.md) |

The corrected developer ZIP, `.agent/p0-three-finding-repair/my-bilibili-macOS-arm64-dev-4443b69.zip`,
is local to the execution Mac and requires its installed libmpv. The [build
instructions](README.md#run-the-macos-developer-app) also apply to a fresh
bundle on that Mac. No public installer was released.
