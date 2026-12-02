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
([PR #23](https://github.com/coda1997/my-bilibili/pull/23), `99d2dc1`) and
Phase 3 metrics, R8 reflection, frozen offline evals, TCB promotion guard,
and Scheme B policy ([PR #24](https://github.com/coda1997/my-bilibili/pull/24),
`973b930`, [spec 0033](specs/0033-rsi-metrics-reflect-evals/spec.md),
[handoff 0046](reports/0046-phase3-rsi-loop.md)) have landed on `master`;
Scheme B is now active. The macOS browse-and-return slice
([spec 0028](specs/0028-macos-browse-player/spec.md),
[handoff 0042](reports/0042-macos-browse-player.md),
[PR #25](https://github.com/coda1997/my-bilibili/pull/25)) passed local race,
tagged e2e, 4-target `CGO_ENABLED=0` checks, GitHub Actions Ubuntu CI on
`a985000`, independent code review, and the 2026-12-02 owner offline
walkthrough on macOS.
See [verification](#verification-and-availability).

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
| macOS browse shell, same-window player and return bookmark | Implemented, independently code-reviewed (CR-01–04 closed), Ubuntu CI green (`a985000`), and owner offline walkthrough confirmed (`OK，正常`, 2026-12-02). Merged in PR #25 (`57c0364`) | [spec 0028](specs/0028-macos-browse-player/spec.md), [handoff 0042](reports/0042-macos-browse-player.md), [PR #25](https://github.com/coda1997/my-bilibili/pull/25) |
| Guest homepage recommendations (`0029`, Option 1) | Implemented (`a274df1`), independently code-reviewed (`approve`, 0 findings), local `dev check --race` (7/7), `-tags e2e`, `dev eval` (6/6), 4-target cross-compile, all 5 macOS native `preview-smoke` stages (147 checks), GitHub Actions Ubuntu CI (`312169c`), and 2026-12-02 owner live walkthrough (`功能正常`, UX polish held for a separate pass) passed. Signed-in mode shows explicit notice with zero guest downgrade | [spec 0029](specs/0029-home-recommendations/spec.md), [handoff 0047](reports/0047-home-recommendations.md), [PR #26](https://github.com/coda1997/my-bilibili/pull/26) |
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

- **Phase 4 desktop maturation:** Plan the next product slice with the owner —
  signed-in personalized recommendations (separate test-account probe),
  portable `libmpv` distribution (bundling, licensing, signing), additional
  desktop capabilities (multi-P queue / comments / creator pages), optional
  Windows P2 native playback, or a dedicated desktop UX polish pass when ready.

## Owner action queue

No owner action or further account verification is pending for P0, Phase 3
(PR #24 merged at `973b930`; Scheme B is active), `0028-macos-browse-player`
(PR #25 merged at `57c0364`), or `0029-home-recommendations` (owner live
walkthrough reported `功能正常` on 2026-12-02; UX polish held). Portable libmpv
distribution, signing/notarization, Windows playback and a public release are
separate work.

## Follow-ups

- P0R-OBS-001/resize-search and the unrelated slider setup failure in the optional mutated run remain local reliability observations. For P0R-AT-001 and the earlier ASY-CODE-001, the local inventory proposes deriving control counts from actual outcomes (no change to trusted checks).
- Add expiry tests for `Toggle` from Ended and reselecting the current part
  (review advisory, spec 0024).
- LOG-ADV-001 was addressed by the account-pane integration at `cc039a8`: an
  unconfirmed save no longer claims no credentials were stored. Disposition
  closed without another review round or remote issue.
- Phase 2 code-review advisories (`CR-01`..`CR-03`, [handoff 0045](reports/0045-phase2-dag-orchestrator.md#found-not-done)):
  addressed and independently reviewed in Phase 3 (`RSI-002`, candidate `a114a9b`).
  No remote issues were filed for these advisories.
- Phase 3 code-review advisory (`RSI-CR-03`, [handoff 0046](reports/0046-phase3-rsi-loop.md#found-not-done)):
  optional `old.Kind != r.Kind` parity check in `internal/rsi/evals.go:293`
  (`SuiteSHA256` already pins the frozen manifest). Closed under R2/R5 as
  `not-filed` (`0` remote issues filed).
- Desktop UX polish (held from 2026-12-02 `0029` live walkthrough): owner
  confirmed `0029` functionality works and deferred UX polish items to a future
  dedicated UX pass.

## Verification and availability

| Revision / scope | Result | Evidence |
| --- | --- | --- |
| Phase 1 `master` at `2456de0` (PR #22) | Landed: structured telemetry, R4 guardrails, and cross-OS import boundaries; PR CI passed. | [PR #22](https://github.com/coda1997/my-bilibili/pull/22) · [PR #22 CI](https://github.com/coda1997/my-bilibili/actions/runs/45623522978) |
| Phase 2 `master` at `99d2dc1` (PR #23, spec 0032) | Landed: Go DAG controller and CLI integration; candidate PR CI passed. Windows worktree runtime remains `not-tested`. | [PR #23](https://github.com/coda1997/my-bilibili/pull/23) · [PR #23 CI](https://github.com/coda1997/my-bilibili/actions/runs/46687059742) · [Contract](specs/0032-go-dag-orchestrator/spec.md#verification-matrix) |
| Phase 3 `master` at `973b930` (PR #24, spec 0033) | Landed: RSI metrics, R8 reflection, frozen offline evals, TCB promotion guard, and Scheme B policy; candidate PR CI passed and human policy/merge approval recorded. Windows runtime remains `not-tested`. | [PR #24](https://github.com/coda1997/my-bilibili/pull/24) · [PR #24 CI](https://github.com/coda1997/my-bilibili/actions/runs/46787833428) · [Handoff 0046](reports/0046-phase3-rsi-loop.md) |
| Browse-and-return slice (`0028-macos-browse-player`, PR #25 merged at `57c0364`) | Landed: local `dev check --race` (7/7), `-tags e2e` race suite, 4-target `CGO_ENABLED=0` cross-compilation, GitHub Actions `Check (ubuntu-24.04)` (`46878513648`), independent code review Round 2, and 2026-12-02 owner offline walkthrough (`OK，正常`) passed. Windows runtime remains `not-tested`. | [PR #25](https://github.com/coda1997/my-bilibili/pull/25) · [PR #25 CI](https://github.com/coda1997/my-bilibili/actions/runs/46878513648) · [Handoff 0042](reports/0042-macos-browse-player.md) · [Spec 0028](specs/0028-macos-browse-player/spec.md) |
| Guest homepage recommendations (`0029-home-recommendations`, PR #26, reviewed candidate `a274df1`) | Host `dev check --race` (7/7), `-tags e2e` (`8.278s`), `dev eval` (6/6), 4-target `CGO_ENABLED=0` cross-compile, all 5 macOS native `preview-smoke` stages (147 checks), GitHub Actions `Check (ubuntu-24.04)` (`312169c`), independent neon code review Round 1 (`approve`, 0 findings), and 2026-12-02 owner live walkthrough (`功能正常`, UX polish held) passed. Windows runtime remains `not-tested`. | [PR #26](https://github.com/coda1997/my-bilibili/pull/26) · [PR #26 CI (`312169c`)](https://github.com/coda1997/my-bilibili/actions/runs/46897977182) · [Handoff 0047](reports/0047-home-recommendations.md) · [Spec 0029](specs/0029-home-recommendations/spec.md) |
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
