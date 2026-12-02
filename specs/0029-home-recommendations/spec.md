# B 站首页推荐：访客态浏览、换一换、同窗播放

Spec ID: `0029-home-recommendations`

Status: candidate for freeze, full lane, 2026-12-02. Both pre-freeze gates are
now resolved on merged `0028-macos-browse-player` (`57c0364`):
1. The owner completed the `0028` offline macOS walkthrough and PR #25 landed on
   `master` (`57c0364`).
2. Under separate owner authorization on 2026-12-02, a bounded in-memory
   guest-only read-only probe verified first-batch and explicit-refresh reads on
   `api.bilibili.com`, and the owner selected **Option 1 (Guest-only)** for this
   slice. Signed-in personalized recommendations remain out of scope and are
   deferred to a separate follow-up slice with no silent fallback to guest
   results.

## User scenario and goal

在未登录（访客）状态下打开 Mac 客户端，不必先想搜索词，就能在「浏览 → 推荐」看到
B 站提供的普通视频。想看别的就点「换一换」；选中视频后在原窗口播放，返回时还在刚才
那张卡片。已登录态下绝不静默降级为访客推荐，而是给出明确说明并保持「发现」「历史」
与账号功能完整可用；推荐暂不可用时，仍能搜索、打开链接和使用本地历史。

## Source evidence and decision gate

| Evidence checked | What it establishes | What it does not establish |
| --- | --- | --- |
| [B 站热门](https://www.bilibili.com/v/popular/all/) and [B 站推荐算法说明](https://www.bilibili.com/blackboard/activity-gPIvOmhxbh.html) (2026-11-19) | 热门是独立入口；B 站另有首页推荐系统。 | 热门不是首页推荐的替代来源；算法说明不是接口文档。 |
| Anonymous HTTPS GET of [www.bilibili.com](https://www.bilibili.com/) without cookies (2026-11-19) | HTTP 200 returned a verification page HTML rather than usable homepage content. | Confirms `0029` must not depend on `www.bilibili.com/` HTML for cold preparation. |
| [Official Open Platform catalog](https://open.bilibili.com/doc) and [bpi-rs homepage probe contract](https://github.com/Yuelioi/bpi-rs/blob/main/tests/contracts/video/player-read/homepage-recommendations/contract.json) (2026-11-19) | No homepage-feed API appears in the checked official catalog; third-party contract points to `api.bilibili.com` WBI feed read route. | Not official API permission; live behavior for our transport required direct bounded verification. |
| **Owner-authorized bounded guest-only read-only probe (2026-12-02, `my-bilibili-p0/1`, in-memory guest, zero redirects/retries/covers/Keychain/history, 30s deadline)** | 1. Prereq 1/2 `GET https://api.bilibili.com/x/web-interface/nav`: HTTP 200 JSON (`code: -101`, 259 B), extracted valid 32-byte WBI `wbi_img` mixin key.<br>2. Prereq 2/2 `GET https://api.bilibili.com/x/frontend/finger/spi`: HTTP 200 JSON (`code: 0`, 214 B), returned `data.b_3` (anonymous `buvid3`) and `data.b_4` without touching `www.bilibili.com/`.<br>3. Feed 1/2 (first) `GET https://api.bilibili.com/x/web-interface/wbi/index/top/feed/rcmd?fresh_idx=1&fresh_idx_1h=1&fresh_type=4&ps=12&version=1&wts=...&w_rid=...` with `Cookie: buvid3=<b_3>`: HTTP 200 JSON (`code: 0`, 10,971 B), `data.item` array with 12/12 `goto=av` ordinary videos (12 unique valid BVs, positive duration <= 7d, non-empty title & owner).<br>4. Feed 2/2 (refresh) with `fresh_idx=2&fresh_idx_1h=2`: HTTP 200 JSON (`code: 0`, 11,076 B), 12/12 valid `goto=av` ordinary videos, **0 overlap / 12 new** relative to first batch.<br>5. All 24 observed `pic` fields matched `http://i{0,1,2}.hdslb.com/bfs/archive/<file>.jpg` with zero query/fragment/port/userinfo. | Does not authorize signed-in `SESSDATA` feed requests, commercial distribution, anti-bot evasion, or unreviewed cover origins. A refresh request may still legitimately overlap earlier items on future calls; never promise strictly new items. |

### Frozen source contract (Option 1: Guest-only)

- **Supported access mode:** Guest-only (`SignedOut`, no stored or unsaved
  session, live anonymous `transport.Scope`, no pending account or close work).
  Signed-in mode (`SignedIn`) is explicitly **disabled** for `0029` (zero feed
  requests, zero cover requests, clear UI explanation, zero silent fallback to
  guest feed).
- **Fixed host & read method:** `GET https://api.bilibili.com` only, using the
  existing `publicReferer` (`https://www.bilibili.com/`), `publicUserAgent`
  (`my-bilibili-p0/1`), 1 MiB JSON response bound, 4 shared API concurrency
  slots, no redirects, and no automatic retries.
- **Cold preparation (attempt-bound, anonymous-only):**
  - Needs valid WBI signing keys (`GET /x/web-interface/nav`, reusing an already
    valid unexpired `s.keys` on the current anonymous scope if present) and an
    anonymous `buvid3` value (`GET /x/frontend/finger/spi`, HTTP 200 JSON
    `code == 0`, non-empty `data.b_3` of `1..1024` bytes validated via
    `(&http.Cookie{Name: "buvid3", Value: b3}).Valid() == nil` with no
    whitespace/control characters, cached in a dedicated scope field with a
    15-minute lifetime matching `signingLifetime` and cleared in `s.retire()`).
    Never mutates `s.browser` (keeping `Search` bootstrap isolated) and never
    attaches `b_nut` or any cookie other than `buvid3` on `Recommendations`.
  - Never calls `www.bilibili.com/` for recommendations, never persists `b_3` to
    disk/Keychain/account material, and never starts or extends the existing
    detached `Search`/`PlayURL` `s.preparing` worker.
  - Any cold preparation triggered by a feed attempt runs strictly inside that
    feed attempt's `ctx` (10s deadline from admission, sharing the 4 transport
    slots), aborts on route exit/scope revocation/timeout, and drains before
    re-admission. Canceling a feed attempt never cancels an independent P0
    Search or PlayURL waiter.
- **Fixed feed route (`transport.Recommendations`):**
  - Path: `/x/web-interface/wbi/index/top/feed/rcmd`
  - Session boundary: **anonymous scope only**. Calling `Recommendations` on an
    authenticated scope fails closed with `catalog.Unsupported` before any
    preparation or HTTP I/O; zero credentials (`SESSDATA` / `bili_jct` /
    `DedeUserID`) may ever attach to this route. Only memory-only
    `Cookie: buvid3=<b_3>` attaches.
  - Parameter allowlist (all single-valued, WBI-signed with `wts` and `w_rid`):
    - `fresh_type`: constant `"4"`
    - `version`: constant `"1"`
    - `ps`: positive decimal `1..18` (normal client requests `"12"`)
    - `fresh_idx`: positive decimal (`uint64`, starts at `1` per scope for first
      batch; increments by `1` on each explicit refresh; explicit retry of a
      failed attempt reuses the failed `fresh_idx`; memory-only and opaque to UI)
    - `fresh_idx_1h`: positive decimal equal to `fresh_idx`
- **Safe error mapping & retry policy:**
  - HTTP `429` or business code `-509` → `catalog.RateLimited` (non-retryable in
    the same scope; stops further feed requests in that scope until restart or
    scope replacement).
  - Business code `-352` or `-412` → `catalog.VerificationRequired`; HTTP `403`
    or business code `-403` → `catalog.Restricted` (non-retryable in the same
    scope).
  - HTTP `401` or business code `-101` → `catalog.LoginRequired` (non-retryable
    in the same scope; never marks an account session expired).
  - HTTP `5xx` or business code `-500`/`-503` → `catalog.ServiceUnavailable`
    (explicit manual retry allowed).
  - Network, timeout, or malformed envelope/payload → `catalog.Network`,
    `catalog.Timeout`, or `catalog.InvalidResponse` (explicit manual retry
    allowed).
  - HTML/verification page returned with HTTP 200 (`Content-Type` media type
    `text/html` or trimmed non-JSON body starting with `<`) on
    `transport.Recommendations` or its attempt-bound `nav`/`spi` preparation
    maps to `catalog.VerificationRequired` (non-retryable in that scope). This
    detection is strictly scoped to `Recommendations` and its attempt-bound cold
    preparation; existing P0 `Detail`/`Search`/`PlayURL`/`DanmakuSegment`
    `catalog.InvalidResponse` mappings remain unchanged.
- **Reviewed CDN cover URL allowlist (recommendations only):**
  - Exact host allowlist (case-insensitive, default port only):
    `i0.hdslb.com`, `i1.hdslb.com`, `i2.hdslb.com`.
  - Exact path allowlist: `/bfs/archive/<filename>.<ext>` where `<filename>` is
    a single path segment of `1..128` ASCII `[A-Za-z0-9_-]` characters (no `/`,
    no `..`, no `%` escapes) and lowercase `<ext>` is one of `.jpg`, `.jpeg`,
    `.png`, `.gif` (matching `decodeCover`'s supported formats; `.webp` is
    rejected before registration with zero HTTP requests and zero `go.mod`
    changes).
  - Reject any userinfo, explicit port, fragment, query component (including a
    bare `?`), whitespace, or control character. Never strip disallowed parts
    and retry.
  - Because live probe evidence confirmed Bilibili returns `http://` on all 24
    items, input scheme `http` or `https` is accepted **only after** host and
    path pass the strict allowlist above, and is normalized to
    `https://<lowercase-host><path>` before opaque cover ID registration. Any
    rejected shape yields `CoverID == ""` (placeholder) and **zero HTTP cover
    requests**. Existing Search/Detail `validCoverURL` policy remains unchanged.

## Scope and non-goals

- Build directly on merged [0028 shell, grid and player](../0028-macos-browse-player/spec.md)
  (`master` `57c0364`), reusing its accepted-open identity, return bookmark and
  two-column minimum layout.
- First batch and explicit replacement on 「换一换」. Up to 18 cards per
  accepted batch (normal client requests `ps=12`), in upstream order after
  filtering and deduplication. No infinite scroll, append paging, automatic
  fill, timed refresh or disk cache.
- With the verified guest source enabled in the normal developer build, 「推荐」
  is the default landing and a stable sidebar destination regardless of card
  count, loading, empty, failure, or signed-in notice state. 「发现」
  (search/open) and 「历史」 (device-local) keep their existing meaning. Do not
  redesign the player, sidebar or toolbar.
- Only supported ordinary video card candidates (`goto == "av"`); omit known
  non-ordinary kinds (`ad`, `live`, `ogv`, `banner`, `picture`, `article`,
  `game`, `vertical_av`, `cheese`, `special`, `bangumi`). Detail remains
  authoritative for playability. No detail or media preflight per card,
  impressions, feedback, or account writes.
- Signed-in personalized recommendations, followed video updates, B 站 history
  and favorites, popular/category browsing, creator pages and release/packaging
  policy are explicitly out of scope.

## Boundaries and shared contracts

| Owner | Contract |
| --- | --- |
| `internal/catalog` | Own a small recommendation batch source (`RecommendationSource`), request/batch types, and UI-thread lifecycle (`RecommendationFeed` / `RecommendationState` / `RecommendationPhase`) with plain snapshots. Request is initial or explicit replacement; any cursor (`fresh_idx`) stays opaque to UI, memory-only and scope-owned. Search `Browser`/`Page` stay search-only. |
| `internal/adapters/bilibili/transport` | Add fixed read route `Recommendations` (`/x/web-interface/wbi/index/top/feed/rcmd`) and attempt-bound anonymous cold preparation (`/x/web-interface/nav` WBI keys + `/x/frontend/finger/spi` anonymous `buvid3` in a dedicated 15-minute scope field cleared on `retire()`). Enforce anonymous-only guard (`catalog.Unsupported` on authenticated scopes), parameter allowlist, route-scoped HTTP 200 HTML → `catalog.VerificationRequired` detection, 1 MiB JSON limit, 4 shared API slots, cancellation and zero redirects/retries. Never weaken existing routes, alter existing P0 `InvalidResponse` mappings, mutate `s.browser`, or start/extend detached `s.preparing` for feed calls. |
| `internal/adapters/bilibili/catalog` | Decode `Recommendations` responses, classify `goto` kinds, validate canonical 12-char BV, bounded plain title/creator, positive duration <= 7 days, preserve first valid BV occurrence and order (cap 18). Invalid envelope/missing or non-array `data.item` is `catalog.InvalidResponse`. Empty `data.item` or only recognized non-ordinary kinds is an empty success; invalid/unrecognized rows may be omitted alongside valid cards, but a batch with 0 valid cards and >=1 invalid/unrecognized rows is `catalog.InvalidResponse`. Apply the strict recommendation cover allowlist (`i{0,1,2}.hdslb.com` + `/bfs/archive/<name>.<ext>` for `.jpg`/`.jpeg`/`.png`/`.gif`, normalized to `https://`) before cover registration; rejected URLs register nothing and cause zero HTTP requests. |
| `cmd/my-bilibili` | Compose guest recommendation source, lifecycle, eligibility checks and route actions per current `clientScope`; tick and revoke with the existing UI pump. No production sample feed. Preserve `e2e` source isolation (retaining the static `browse` scene — whose static `config.feed` path stays distinct from live guest-only `RecommendationFeed` gating so its synthetic `SignedIn` state keeps working unchanged) and add a separate `-tags e2e` recording two-batch scene (`recommendations`). Keep recommendations disabled in the existing P0 read-only verifier (`--verify`); its route allowlist and budgets do not change. |
| `internal/previewbundle` | Extend `ClientObservation` with token-free bounded recommendation fields (`FeedPhase`, `FeedError`, `FeedCalls`, `FeedActive`, `FeedPeak`, `FeedCount`), assert `FeedActive == 0` and closed feed phase when `o.Closed` is true, and raise `ClientObservation`'s `PendingOwners` cap from `9` to `10` to account for `RecommendationFeed.Done()` during shutdown. Keep `LiveReceipt`'s `PendingOwners` cap unchanged at `9` (recommendations remain disabled in `--verify`). |
| `internal/desktop` | Render recommendation snapshot (`available` independent of card count: loading, ready, empty, error, signed-in/ineligible notice, explicit 「换一换」 and 「重试」 controls bound to scope + lifecycle revision), accept user actions, and reuse existing keyed cards and bookmarks. No adapter DTO, endpoint, credential or HTTP inside UI. Leave playback/domain reducers and local history schema unchanged. |

### Request and view lifecycle

- Availability is configured by composition, not by whether cards have arrived.
  Composition allows live feed work **only** for `SignedOut` with no stored or
  unsaved session, a live anonymous `transport.Scope`, and no pending account or
  close work.
- For `SignedIn`, show a clear, safe non-error notice explaining that signed-in
  homepage recommendations are not enabled in this slice and directing the user
  to 「发现」 or guest mode; suppress feed cards/actions and cover demand, emit
  **zero** feed/cover requests, and never downgrade to guest recommendations.
- Other unresolved/error account states (`VerifyFailed`, `Expired`, storage
  failures, account busy) are also ineligible: show an appropriate notice,
  suppress feed cards/actions and cover demand, cancel pending attempts, and
  keep 「发现」, toolbar and account usable. Recheck eligibility on UI-thread
  admission and result acceptance. Never auto-navigate back to 「推荐」 when a
  request completes.
- While 「推荐」 is selected in an eligible guest scope, request the first batch
  once unless one already completed (success, empty, or failure). Use a
  non-blocking loading state. No scroll-triggered calls and no refresh on
  returning to a completed batch. Changing scope discards cards, failure,
  blocked state, and retry/return intent. If still on 「推荐」 load anew when
  the new scope becomes eligible; if on another surface make zero hidden feed
  requests. Existing scope revocation still ends an old player visit and
  invalidates its bookmark.
- In ready/empty state, 「换一换」 requests one replacement. While pending,
  coalesce duplicate refresh/retry actions; retain the old batch, order and
  viewport and allow card opens. Successful replacement atomically replaces the
  list and resets scroll to top, with a coherent keyboard focus destination
  (retain 「换一换」 focus if still present, otherwise focus the list/heading).
  Valid empty replacement shows 「暂无推荐视频」 while keeping 「换一换」
  available. Failed replacement retains the previous batch and viewport with an
  inline error; first failure renders an empty error surface. Neither state is a
  fake success.
- User-triggered 「重试」 uses the last failed intent (`fresh_idx`) in the same
  live scope and submits once. Bind refresh/retry controls to `scopeRevision`
  and `lifecycleRevision` (incremented on committed batch/empty state, specific
  failure, eligibility loss, or route exit). Admit only a current control on the
  current eligible route with no outstanding worker call; controls from a
  replaced batch, prior failure, or earlier route visit are rejected before I/O
  even if their label matches.
- Retryable errors: `Network`, `Timeout`, `ServiceUnavailable`,
  `InvalidResponse`. Non-retryable blocked errors in the current scope:
  `Restricted`, `VerificationRequired`, `LoginRequired`, `RateLimited`,
  `Unsupported` — display a safe message and disable retry/refresh for the
  remainder of that scope until restart or scope replacement.
- At most one executing feed call with a 10-second deadline from admission
  (including transport queue and attempt-bound cold preparation). One
  scope-owned worker transfers an immutable result to the UI thread; no worker
  edits views or navigation. Scope revision, attempt ID, non-expired context,
  and current route eligibility gate publication. Revoke an attempt on leaving
  「推荐」 (including accepted card open), close, or scope change; cancel I/O
  and discard late success/failure even on re-entry. Keep previously committed
  same-scope cards; a canceled first load with no completed state may start
  again on explicit return to 「推荐」. An obsolete worker call must drain
  before another is admitted without blocking UI. Include feed `Done` in scope
  retirement and app close, even when minimized or no frame paints.
- Card activation passes the exact BV through the existing `OpenEntry` and
  `NavigationID` path. Rejected open leaves the list and load intent untouched.
  On accepted open preserve the last committed batch and bookmark; Back restores
  focus and scroll anchor (stable ID across width changes), makes zero extra
  feed calls, and cannot remount a retired player.
- Covers use scope-local opaque IDs and the shared cover presenter with
  visible/partially visible demand only (at most 20 unique IDs, 1 active
  fetch/decode, 12 retained bitmaps), no redirects, no credentials. Do not
  consume tracking URLs, persist batches, or log raw responses/cookies/titles.

### Offline verification seam

Keep the existing static `browse` scene untouched (preserving its synthetic
`SignedIn` static `config.feed` behavior). Add a separate `-tags e2e` recording
scene (`MY_BILIBILI_E2E_CLIENT_SCENARIO=recommendations`) driven by a dedicated
`-stage recommendations` stage in `cmd/preview-smoke` (leaving `-stage client`
and its 240s budget untouched) that exercises the real scope-owned
`RecommendationFeed` lifecycle, actions, and grid with synthetic in-memory guest
account and history, authorized bundled media, and zero external
network/Keychain/disk-history access. Supply two distinct, ordered, scrollable
batches (12+ synthetic cards each) with valid synthetic detail/media/cover
mappings, and expose actual admitted feed call counts in
`previewbundle.ClientObservation` so the native driver asserts real batch
lifecycle counts rather than UI click counts.

## Acceptance criteria

### REC-AC-01

In eligible guest mode, the normal build opens on 「推荐」 and shows real
ordered B 站 ordinary videos after one first-batch attempt using the verified
`api.bilibili.com` route and attempt-bound anonymous preparation (`nav` + `spi`).
The adapter outputs only bounded, validated ordinary-video summaries; zero
search requests, `www.bilibili.com/` calls, arbitrary URL calls, account writes,
fixture substitutions, or credential-bearing cover calls. In `SignedIn` mode,
「推荐」 displays an explicit notice with zero feed/cover requests and no silent
fallback to guest recommendations. 「发现」 remains an independent route.

### REC-AC-02

The user can distinguish loading, loaded, legitimate empty, signed-in notice,
and safe failure. 「换一换」 requests a replacement, not an appended page.
Duplicate actions coalesce, refresh failure retains the old grid and viewport,
and permitted retry is explicit and revision-bound. Server restrictions,
verification responses (including HTTP 200 HTML), and rate limiting stop further
feed requests in the same scope without workarounds or automatic retries. Search
and direct open remain usable on failure.

### REC-AC-03

A slow, canceled, or timed-out feed (including held attempt-bound cold
preparation) never overwrites newer or hidden state and never cancels an
independent P0 Search/PlayURL preparation waiter. Switching account, signing in,
expiry, sign-out, or closing clears old scope state and retires/joins feed work
without blocking UI. No old cards, errors, retry intents, or cover pixels
reappear, including during delayed completions.

### REC-AC-04

Activate a recommendation by keyboard or pointer, explicitly Play in the same
window, and Back to the same committed batch, card focus, and scroll anchor
without a new feed call. Covers are visible-demand-only and bounded, including
on cold load before any Search, with disallowed/query/non-allowlisted cover URLs
producing placeholders and zero HTTP requests. Changing width retains stable-ID
return. P0 navigation, the existing `--verify` read-only verifier, and the
isolated 0028 `browse` fixture/native behavior remain intact.

## Verification matrix

| AC | Procedure | Fixture and OS | Required evidence |
| --- | --- | --- | --- |
| REC-AC-01 | Route table, `spi` + `nav` attempt-bound preparation, and adapter tests covering host/method/params, anonymous-only guard (`Unsupported` on authenticated scope), mixed `goto` types, duplicate BVs, invalid/empty payloads, limits, HTTP 200 HTML detection, and `http://` → `https://` allowlisted cover normalization. Include same-origin query/tracking/non-`/bfs/archive/` cover URLs proving placeholders and zero HTTP. Normal composition tests for guest cold load and `SignedIn` zero-request notice. | Offline Go race tests on macOS & Ubuntu CI; 4-target `CGO_ENABLED=0` cross-compile; separately approved bounded live guest developer build check on macOS. | Exact request/slot, zero-credential, and conversion assertions; live guest first batch with sanitized counts only. |
| REC-AC-02 | State/route tests with held initial/refresh request, empty result, structural error, retry (`fresh_idx` preservation), refresh failure (retained grid/viewport), doubled clicks, stale control rejection (prior batch/failure/route), restriction/verification/rate-limit scope lock. Drive scrolled synthetic `recommendations` grid, activate 「换一换」 by keyboard, assert distinct replacement batch, scroll reset, focus, and exact admitted feed count. | Offline Go race tests; tagged macOS `recommendations` recording-feed scene (`cmd/preview-smoke`); separately approved bounded macOS normal guest UI walk (one explicit refresh). | Negative assertions distinguish append vs replace, failure vs empty, blocked vs retryable, and stale vs current control revisions. |
| REC-AC-03 | Hold feed attempt and cold `spi`/`nav` preparation past route exit, re-entry, timeout, scope swap, sign-in, and close; inject late success/error and verify `Done` stays pending until worker returns. Run concurrent independent Search preparation alongside canceled feed preparation to prove isolation. Test zero requests for `SignedIn`, `VerifyFailed`, `Expired`, and hidden route. Hold a cover across scope replacement. | Offline Go race tests with controlled workers and fake clocks/transports. | Zero stale publish, zero extra admission, zero cross-scope reuse, independent Search completion, and non-blocking `Done` drain. |
| REC-AC-04 | Drive scrolled `recommendations` scene: 「换一换」 → open known card → Play → Back, asserting exact BV, retained batch order, restored focus/anchor, and unchanged admitted feed call count. Retain all existing `cmd/preview-smoke` stages (`client`, `full`, `source`, `danmaku`) without weakening predicates. Separately walk real guest card → Play → Back in normal macOS build. | Offline synthetic macOS (`preview-smoke`) at 1120 × 760 and 800 × 600; separately authorized normal macOS developer build. | Exact BV, stable anchor/focus with zero feed reload, bounded public covers, rendered native playback, intact P0 and 0028 `browse` stages. Windows native runtime remains `not-tested`. |

Run `go run ./cmd/dev check --race`, `go test -count=1 -race -tags e2e ./cmd/my-bilibili`,
4-target `CGO_ENABLED=0` cross-compilation, and macOS native `cmd/preview-smoke`
for the exact implementation candidate. Default tests and CI remain offline.
Before final acceptance/merge of `0029`, perform a separately confirmed bounded
live guest walkthrough on the rebuilt normal macOS developer build (at most 1
first batch, 1 manual 「换一换」, and 1 real video Play/Back; zero account login
or Keychain access; sanitized outcome only).

## Risks, rollback, and open decisions

- **Main risk:** Undocumented B 站 web endpoints may change schema or tighten
  guest rate-limiting/WBI rules. All failures stay isolated to the 「推荐」
  surface with fail-closed error handling and zero impact on 「发现」/「历史」.
- **Rollback:** Disable recommendation source wiring in `cmd/my-bilibili`
  composition to fall back cleanly to the `0028` 「发现」 landing (zero
  persisted feed state to migrate).
- **Deferred follow-up:** Signed-in personalized recommendations require a
  separate test-account probe authorization and spec slice.

## Review and evidence

Independent architecture review verifies this frozen Guest-only contract against
the 2026-12-02 probe evidence and merged `0028` base (`57c0364`) before
implementation dispatch. Implementation proceeds serially (`REC-001` → `REC-002`
→ `REC-003`) in isolated worktrees with `dev verify-scope` and host
`dev check --race`, followed by independent code review on the exact candidate,
`dev metrics`/`dev reflect`/`dev eval` verification, candidate PR CI, and owner
confirmation of the live guest walkthrough before Scheme B merge.
