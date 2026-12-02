# Handoff: 0029 guest homepage recommendations

- Date: 2026-12-02.
- Spec: [0029-home-recommendations](../specs/0029-home-recommendations/spec.md) (`c56fc74e5b4a5f3bebcd7770ef5715475c283dce8613cc788a78d520d8ec83b9`), [tasks](../specs/0029-home-recommendations/tasks.json) (`acc08bdbf88911108fd9eb4789c5fa76c60715e07b7c449b9ccda14201cb541c`), [assignment](../specs/0029-home-recommendations/assignment.md).
- Run: `20261202T123325Z-809cee452405` (Schema v2, closed `needs-human` pending candidate PR CI and owner bounded live guest walkthrough).
- Base commit: `57c036455b7e1f20e44cc849ddcff4715a4d42e1` (`origin/master`, merged `0028` PR #25).
- Reviewed code candidate: `a274df1522b7dd67cda6e06033ba01e58ebd5855` (`4bf5cbf` freeze → `4cefd9e` `REC-001` → `b0a44c0` `REC-002` → `a274df1` `REC-003`).
- TCB boundary: non-TCB mutable product layer only (0 TCB paths modified per `internal/rsi/tcb.go`).

## Scope delivered (Option 1: Guest-only)

1. **`REC-001` (`4cefd9e`)**: Added `transport.Recommendations` (`/x/web-interface/wbi/index/top/feed/rcmd`), fail-closed anonymous-only guard (`catalog.Unsupported` on authenticated scopes), attempt-bound `nav` + `spi` cold preparation (dedicated 15-minute `buvid3` cache cleared on `retire()`, never touching `www.bilibili.com/`, `s.browser`, or detached Search/PlayURL preparation), route-scoped HTTP 200 HTML → `catalog.VerificationRequired` detection, `goto == "av"` decoder with BV dedup/cap-18/recognized-card filtering, strict `i{0,1,2}.hdslb.com/bfs/archive/<name>.(jpg|jpeg|png|gif)` cover allowlist normalizing `http://` → `https://` only after validation (zero HTTP on rejected shapes), and UI-thread `catalog.RecommendationFeed` lifecycle.
2. **`REC-002` (`b0a44c0`)**: Wired guest-only recommendations into `cmd/my-bilibili` and `internal/desktop` (default landing on 「推荐」, explicit 「换一换」/「重试」 revision-bound controls, 「暂无推荐视频」 empty state, retained viewport on refresh failure, non-error notice with zero requests and zero guest downgrade on `SignedIn`/ineligible states, preserved `0028` static `browse` scene and P0 `--verify` isolation), extended `previewbundle.ClientObservation` with bounded feed fields and `PendingOwners <= 10` (`LiveReceipt` unchanged at `9`), and added `-tags e2e` `recommendations` recording two-batch scene.
3. **`REC-003` (`a274df1`)**: Added standalone `-stage recommendations` in `cmd/preview-smoke` verifying guest cold load, real wheel scroll, keyboard 「换一换」 replacement (`BV0000000001`–`12` → `BV0000000013`–`24`), scroll reset and focus, same-window Play motion, Back anchor/focus restoration with unchanged `FeedCalls == 2`, `800×600` responsive return, and strict closed receipt without altering `-stage client` predicates or its 240s budget.

## Verification evidence (`a274df1522b7dd67cda6e06033ba01e58ebd5855`)

| Claim | Evidence | Result | Scope |
| --- | --- | --- | --- |
| Guest route source validation (pre-freeze) | Owner-authorized bounded guest-only probe (2026-12-02): `nav` (`200/-101`), `spi` (`200/0`), `rcmd` first (`12/12` `av`) and refresh (`12/12` `av`, `0` overlap / `12` new); `24/24` `pic` matched `http://i{0,1,2}.hdslb.com/bfs/archive/<file>.jpg` | Pass | Read-only in-memory guest; 0 covers/media/Keychain/redirects/retries |
| Write-scope isolation | `dev verify-scope` on `REC-001` (`4cefd9e`), `REC-002` (`b0a44c0`), `REC-003` (`a274df1`) | Pass (`ok: true`, 0 violations) | All 3 waves; 0 TCB paths touched |
| Canonical checks + race suite | `go run ./cmd/dev check --run 20261202T123325Z-809cee452405 --race` (7/7) | Pass | Local `darwin/arm64`, Go 1.27.3 (`GOTOOLCHAIN=local GOWORK=off`) |
| Tagged e2e client race suite | `go test -count=1 -race -tags e2e ./cmd/my-bilibili` (`8.278s`) | Pass | Local `darwin/arm64`, unfiltered |
| Frozen offline eval suite | `go run ./cmd/dev eval` (`6/6` required cases, `1993ms`) | Pass | Suite SHA-256 `864c57a8...` |
| 4-target cross-compilation | `CGO_ENABLED=0 go vet/build` (default & `-tags e2e`) for `darwin/{amd64,arm64}` and `windows/{amd64,arm64}` | Pass | Source compilation only; Windows runtime `not-tested` |
| Native macOS `preview-smoke` (all 5 stages) | Matched binaries (`app` `fd49f1c9...`, `driver` `425de7b6...`): `recommendations` (8), `client` (54), `full` (30), `source` (25), `danmaku` (30) | Pass (147/147 checks) | Local `darwin/arm64` synthetic fixtures under `.agent/runs/20261202T123325Z-809cee452405/evidence/` |
| Independent architecture review | Pre-freeze Round 2/3 (`0a7cddbf-65d3-4967-b180-a79ac75a8231`, neon) | **`proceed`** | Closed `REC-AR-05`..`10`; 0 open findings |
| Independent code review | Round 1/3 (`ef6edecc-4f6e-49ab-8316-d5dd84082f68`, neon) on `a274df1` | **`approve`** | 0 `BLOCKING`, 0 `ADVISORY`; 0/5 remote issues |
| Candidate PR CI (initial head `312169c`) | GitHub Actions `Check (ubuntu-24.04)` ([run 46897977182](https://github.com/coda1997/my-bilibili/actions/runs/46897977182)) | Pass | Ubuntu 24.04 `--race` + 4-target cross-compilation |
| Bounded live guest walkthrough | Rebuilt normal developer app (`.agent/0029-live-walkthrough/my-bilibili.app`, SHA-256 `31f7918064c75b20aef5692a4870c668a0868e9307b2ccd0811023ed5a9bd2c8`) launched on macOS (`darwin/arm64`, 2026-12-02); owner reported `功能正常` (exit code `0`) and noted multiple UX polish items deferred on hold for a future UX pass | Pass (functional) | Owner bounded live macOS walkthrough; UX polish intentionally deferred |

## Remaining

- Signed-in personalized recommendations remain deferred to a separate follow-up slice with dedicated test-account probe authorization.
- Desktop UX polish items observed during the 2026-12-02 live walkthrough are explicitly held for a dedicated future UX pass (not blocking functional acceptance of `0029`).
