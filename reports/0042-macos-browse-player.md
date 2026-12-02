# Handoff: 0028 macOS browse and return

- Date: 2026-11-19.
- Run: `20261119T125417Z-76aa1499b235`, full lane. [Frozen inputs and architecture review](../specs/0028-macos-browse-player/assignment.md).
- Source: uncommitted candidate on base `a3e8fe00d958e7025662e2570887eb7c1baa49d9`; scoped code/driver binary diff including untracked files: `a4a32c7687b2b6a385432bcda07e09e17a3c6cf290e6c5bf8006c628d07013fe`. No candidate CI, commit, push or release.
- Scope: `BROWSE-001` → `BROWSE-002` → `BROWSE-003` in series. Normal mode retains discovery, Search, Open, account and local history. Only the tagged offline scene has recommendations or the memory store.

| Claim | Evidence | Result | Scope |
| --- | --- | --- | --- |
| Shell, route and picker work at both sizes | Desktop race suite exercises real toolkit wheel, clipped card focus/offset, reflow, one-field inputs, account origin, stable history/search identities and single-part controls. Native client captures the 3- and 2-column layouts. | Pass | Toolkit light/dark; native captures in light mode. |
| Correct same-window playback and Back/Continue | `native-client-final.json` and paired fitted-video images: exact BV/CID and marker per part, changing pixels at unchanged fitted bounds and capture scale, fullscreen round trip, exact focus/anchor and retirement. Temporary History paused at 4.458s; terminal Back at 6.500s; Continue started at 6.542s and then advanced in the same engine. | Pass | Native macOS synthetic scenes, not live service or physical audibility. |
| Late work cannot steal a live visit; native pause gates temporary panes | Normal/tagged client and mpv race suites; held Continue, queued Play/Pause, stale Retry, revocation and no first paint. Native client exercises temporary History while playing, terminal Back, and minimized close. | Pass | Controlled failures and offline native flow. |
| P0 flows and fixture isolation are retained | Composed-client test selects P2 in the same player after opening unavailable P3. Tagged client and presenter suites check 18 mappings, cold covers with zero search, held old decode, disk path and symlink rejection. Native Search/Open, account and restart/history scenarios; standalone fixture regressions. | Pass | No live credentials, requests or normal-history writes. |
| Exact local candidate checks | Recorded `go run ./cmd/dev check --run 20261119T125417Z-76aa1499b235 --race`; `go test -count=1 -race -tags e2e ./cmd/my-bilibili`; macOS driver stages `client` (54), `full` (30), `source` (25), `danmaku` (30). | Pass | Go 1.27.3, darwin/arm64; no candidate CI. |

The fixture history-lock test exposed a scheduling race: the existing holder
released its lock asynchronously while the driver could request Retry before
release. The harness now observes the actual release before making its single
Retry. Neither production history nor the existing pass predicate changed.

## Independent review

- Code round 1 (`fca8897…`, Singer): request changes. CR-01: an unavailable
  initial part hid the picker. CR-02: pause regression did not distinguish a
  false native property or a processed stale reply. CR-03: fitted motion
  comparison lacked pairwise geometry and scale. CR-04: Continue could match
  the earlier pause rather than terminal Back and lacked a progress sample.
- The first repair attempt timed out driving a new seek before Back; native
  cleanup passed. The second uses actual advancing playback rather than a
  seek setup, and keeps the separate Back and Continue comparisons.
- Code round 2 (`a4a32c7…`, Singer): CR-01–04 closed with no new blockers.
  The original reviewer reran focused and tagged race tests and matched
  the client/full/source reports to the retained binaries; the controller
  also ran the exact-candidate canonical check and native danmaku stage.
  Architecture review is unchanged. Code ledger: 2/3 review rounds, 2/3
  repair iterations, one seek-setup failure, 0/5 remote issues (no filing
  authority). Technical closure is not owner or merge acceptance.

Native reports and images are local under
`.agent/runs/20261119T125417Z-76aa1499b235/evidence`. The tested app and driver
are in `/tmp/bilibili-browse-final-2TTYSp`; the temporary directory is not backed up.
Do not treat these as remotely available artifacts.

## Owner walkthrough

Launch the tested offline app from a terminal on the execution Mac (or rebuild
it with `go run ./cmd/package-preview -e2e -output <dir>/my-bilibili-e2e.app`):

```sh
env -u MY_BILIBILI_E2E_HISTORY_DIR -u MY_BILIBILI_E2E_SCENARIO -u MYGO_AUTOMATION \
  MY_BILIBILI_E2E_CLIENT_SCENARIO=browse \
  /tmp/bilibili-browse-final-2TTYSp/my-bilibili-e2e.app/Contents/MacOS/my-bilibili
```

In light and dark appearance, check at 1120 × 760 and 800 × 600: the toolbar
and sidebar remain usable; Tab and Enter open a card; Back restores visible
focus to that card; ⌘F focuses the global field without submitting. Report the
appearance, size and any clipped controls or lost focus. No live sign-in is
needed.

- **2026-12-02 owner verification:** On the execution Mac (`darwin/arm64`), the
  offline browse bundle was rebuilt from rebased candidate `a985000` (on
  `master` `973b930`; binary SHA-256
  `ba2c57fb92842acf5d01953004bd6051e0eccacb3068e8b6831275928fc540db`) and
  launched in `MY_BILIBILI_E2E_CLIENT_SCENARIO=browse`. The owner exercised
  the app and reported `OK，正常`; the process exited cleanly (`code 0`,
  `Resources: {Cores:0, Renderers:0, Workers:0}`). Candidate `a985000` also
  passed local `dev check --race` (7/7), `-tags e2e` race tests, 4-target
  `CGO_ENABLED=0` cross-compilation, and GitHub Actions
  `Check (ubuntu-24.04)` ([run 46875566652](https://github.com/coda1997/my-bilibili/actions/runs/46875566652)).

## Remaining

- No live recommendation fetch or real-account walkthrough is part of 0028;
  normal mode remains on P0 Search/Open/account/history.
- The [Ubuntu fullscreen observation](../STATUS.md) was stabilized separately
  in PR #17 (`c6a9152`).
- Next slice: plan and validate a real recommendation source separately under
  `0029-home-recommendations`.
