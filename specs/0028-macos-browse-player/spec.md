# macOS 推荐浏览、同窗播放与原位返回

Spec ID: `0028-macos-browse-player`

Status: proposed, full lane, 2026-11-19. The owner selected the UI direction
and authorized planning. Architecture review and implementation authorization
are separate; this is not a frozen contract.

## User scenario and goal

As a Mac user who mostly watches UP 主 videos, I can browse covers, open a
video in the same window, and return to the card I picked without losing my
place. Search, opening a link, login and local resume still work. The agreed
concept is a quiet Finder-style sidebar, an Apple TV-style cover grid and a
QuickTime-style player; the example artwork and exact pixels are not the spec.

## Scope and non-goals

- **This slice:** build and verify that route with offline synthetic UGC in the
  existing `e2e` client harness. The fixture uses the same shell and player as the
  normal client. In the normal build the shell starts on **发现** (P0 search and
  open); only the fixture exposes **推荐** and uses it as the landing page. No
  sample recommendations, inactive sidebar destinations or fictitious account
  data in the normal build.
- **Next slice, not authorized here:** select and verify a real recommendation
  source, then enable **推荐** in the normal client. That proposal owns
  endpoint/access decisions, request and fetch lifecycle, pagination and real
  service verification. This slice adds no feed API, mock production fallback,
  timed refresh, network prefetch or account-bound feed cache.
- **Later:** 关注更新 (video posts only first), then B 站账号历史 and 收藏
  (read first; writes separately scoped). Neither sidebar placeholders nor
  cloud sync, likes/comments, categories, live or PGC are in this slice.
- Preserve the [accepted P0 contract](../0027-p0-real-client/spec.md) except for
  the navigation/presentation changes below. Keep Go/mygo and libmpv, the
  existing macOS window and 800 × 600 point minimum, system appearance and the
  standalone fixture preview. No toolkit migration, AppKit replica, new
  dependency, transport/credential or storage schema change, CI policy change,
  Windows native claim, signing or distribution.

## Boundaries and shared contracts

| Owner | Contract |
| --- | --- |
| `internal/desktop` and feature views | Own visible route, toolbar, stable UI identities, focus/scroll anchor and layout. Render copied values on the UI thread. `Client` takes a bounded snapshot of `catalog.Summary` values for the fixture feed, and invokes the composed open/leave actions. It does not own HTTP, media, account or history workers. |
| `cmd/my-bilibili` | Compose fixture cards only with the `e2e` backend. Own accepted navigation identity, scope/retirement, mount intent and the reuse of entry, Continue, Replay and Retry. Search still belongs to the existing scope's `catalog.Browser`; never use it to synthesize recommendations. |
| `internal/adapters/mpv` | Expose a read-only pause-settlement check for the current engine, backed by its existing worker and command queue. No new media worker, public `playback.Engine` method or receipt field. |
| Existing `app`, `playback`, `danmaku`, `history`, Bilibili adapters | Reuse unchanged. The desktop selection is not evidence that media is playing or was presented. History continues to sample accepted visits; normal mode uses the existing device-local store. |

### Shared navigation interface

Freeze this UI-thread contract before `BROWSE-001`; the names below identify
the boundary, not a new domain package.

- `desktop.NavigationID` is a comparable value with `ScopeRevision` and
  `Sequence` (`uint64`). The zero value means no accepted open. Composition
  assigns a new ID with a nonzero, client-lifetime increasing sequence only
  after accepting a request in the live scope. Queuing behind a draining
  owner can be an accepted open. A rejected or no-op action allocates no ID.
- Card, Search result, explicit Open, Continue, Replay, Retry and normal
  verifier opens share this accepted-open path. Composition synchronously
  notifies the shell of acceptance, with the caller's origin (or no control
  for verifier opens), on the same UI-thread action. The shell saves one
  bookmark for that ID and shows its loading surface without waiting for a
  player view. For replacement within a detail visit, carry the underlying
  browse bookmark if there is no new browse origin.
- Loading, failure, mount, Retry and Back are tagged with the ID. An update
  can change the current player surface only when its ID and scope revision
  still match. `syncViews` attaches or updates the matching view; it never
  selects a route because a worker finished. Only synchronous acceptance and
  user actions change routes. Scope revocation can remove the player and
  invalidate its bookmark without an open action.
- `Leave(id)`, `RetryOpen(id)` and `Suspend(id)` check both the current ID and
  live revision before acting; a stale action has no side effects. Leave
  ends the navigation. Retry also requires a retryable failure for that ID;
  it accepts a fresh ID with the existing bookmark and retires the failed
  navigation. Suspend follows the pause and eligibility rules below.

### Window and input

- One window and one primary content surface at all widths. Group **推荐**
  (fixture) and **发现** under 浏览, and **历史** under 我的. The sidebar is
  collapsible from the toolbar without losing the current route; a narrow
  window can show two columns instead of three. A hidden sidebar must not
  strand navigation. The toolbar keeps Back (only in a detail route), search
  and account access; opening account uses the existing QR pane, not a sidebar
  destination. Dismiss returns to the preceding surface and uses existing
  `Hide` behavior, including safe cancellation/storage-error notices.
- One global field, **搜索视频或粘贴链接**, with two explicit actions. `⌘F`
  focuses the field; typing, paste and IME composition do not submit.
  **搜索** (or Enter after composition) uses `catalog.ValidateQuery` and the
  existing search path, even if a BV is used as a keyword. **打开链接或编号**
  uses only `catalog.ParseEntry`; it preserves `p` and rejects malformed,
  scheme-less or unsupported entries without I/O. There is no heuristic
  routing or fallback from invalid Open to Search. An invalid submission
  shows a safe validation failure without retiring the current player.
- A scrollable 16:9 cover grid with title, UP 主 and duration; each card is a
  labeled keyboard-activatable control. Feed data is a fixed ordered fixture
  snapshot (18 unique synthetic IDs, no pagination). Visible or partially
  visible cover IDs only go through the existing cover presenter: at most 20
  deduplicated demand IDs, one active decode, 12 retained bitmaps; additional
  or failed covers use placeholders. Stable keys use video ID, not array
  offset. Returning may reload evicted visible covers, not the list.
- Playback replaces the grid in the same content surface; keep title, creator
  and essential playback controls visible at the window minimum. Use the same
  detail/player for recommendation, search results, direct open and history.
  Keep pause, seek, quality, volume/mute, speed, danmaku and native fullscreen;
  for multiple parts show a trailing selector if it fits, otherwise an
  accessible selector in the transport. Single-part content has no selector
  or Next action. Fullscreen uses the existing native path; exiting restores
  the same player, not the grid.

### Navigation, return and lifetime

- On a successful open action, capture the origin and a single return
  bookmark for that navigation: route, scope revision for scope-owned
  content, originating stable control/item, and visible list anchor and offset
  where applicable. Recommendation, Search and direct opens prepare paused
  (P0 default); only the existing history Continue/Replay intent autoplays.
  Show a player loading surface with Back available before backend completion.
  Synchronous rejection does not replace the origin. A still-current async
  error shows the existing safe category and applicable retry in the player
  surface, without losing the bookmark.
- Under unchanged layout, Back from a recommendation restores its viewport
  and focuses the exact card without reordering. On a column change, use the
  stable card ID and bring it into view rather than applying stale pixels.
  Search result return keeps the accepted query and pages. History return
  identifies the clicked record by `PartRef`, not row index. Direct open
  returns to its originating browse route and toolbar field. If the origin
  item is missing, focus the surviving list or its navigation control; if its
  service scope ended, discard its bookmark/results and fall back to the
  current-scope landing route. Never reconstruct old scope data.
- **Back ends the visit.** Clear retry and mount intent synchronously once the
  tagged leave is accepted. Use the existing history path to observe the last
  accepted sample before cancellation; this is not a storage acknowledgment
  and does not change periodic or close-time flush. Cancel and retire the
  video and loader and invalidate the navigation ID. A late mount, error or
  callback cannot steal focus, start playback, change route or revive Retry.
  An unstarted queued open has no native owner. Every started owner, even
  before first paint, stays accounted for through native disposal and source
  and loader `Done`; the next owner waits as required by the existing
  single-owner contract. Retirement has no paint dependency; continue
  pumping while minimized and on close. Preserve the existing deadline
  including queue time, safe failure propagation and native ownership rules.
- **Temporary pane switch is not Back.** To retain the same visit, Suspend
  requires ready detail, an accepted part, no pending resolve, selection or
  resume intent, and a native state of Ready, Paused or Playing. Opening
  History or Account before that point (including a mounted Continue with
  latent autoplay) leaves and cancels that open instead of suspending it.
  If playing or play-intended in an otherwise eligible visit, request pause
  through the existing session action. Even if the snapshot already says
  Ready or Paused with no play intent, keep the player visible until the
  current native engine proves pause settlement as specified below. Back
  remains available while waiting. A bounded pause failure or timeout shows
  a safe notice and stays on the player; a late acknowledgment cannot switch
  the route. At commit, recheck navigation ID and scope, engine generation,
  active suspend attempt, eligibility and settled pause on the UI thread.
  A new transport or navigation action that invalidates those conditions
  cancels the attempt; completions only update the live attempt.
- A suspended visit remains current. History provides a contextual return
  to it, preserving the same-visit delete → quality behavior without
  recreating the deleted record. Account dismisses to the route actually
  covered (including History or a still-current player), never to a revoked
  player. Showing the player again does not restart playback. There is no
  permanent 「正在播放」 sidebar item. A different browse destination or
  accepted new search leaves the player; a new video replaces it through
  the accepted-open path. Leave native fullscreen via the existing window
  path before switching away from the player surface.
- Mount intent is matched to the current accepted navigation and service
  scope, not triggered by any later `syncViews` tick that discovers a
  completed video. Account switch, expiry, sign-out or window close revoke
  old mount/retry/return intent through existing scope retirement. Do not
  automatically reopen anonymously. Detach hidden player input/captures
  before processing subsequent input; toolbar and popup ownership take
  precedence over player shortcuts. Unchanged fixture player-host paths must
  still present native pictures and retire resources.

### Native pause settlement

`mpv.PauseSettled(playback.Engine)` is a read-only, nonblocking check for the
specific engine; unknown, closed or failed engines never confirm. It is
stricter than the session's desired intent or a cached Paused snapshot.
Queueing any Play/Pause invalidates the settlement under the existing
command lock. The worker publishes a paused witness for the latest queued
Play/Pause revision only after the native reply acknowledges that command
and a subsequent read of the native `pause` property confirms true. For
initial ready media with no Play/Pause submitted, the worker can witness
the initial pause after load. The command queue, in-flight reply and
witness revision must rule out any newer or unacknowledged Play/Pause;
publishing or reading proof while a newer command is queued is not valid.
Use the existing native worker and property binding; no UI-thread native
call or new wait. Keep command ordering, queue bounds and error propagation
unchanged. Composition can inject a deferred witness in tests; no changes
to the shared playback engine or session interfaces.

### Offline fixture contract

- Only the new `e2e` browse scene composes the feed and its detail/media
  mapping. Cards in order use `BV` followed by the card number zero-padded
  to ten digits, from 1 through 18. For part 1 or 2, the CID is `100 × card
  number + part`, using the pinned `part-1` or `part-2` asset respectively.
  Card 18 has part 1 only. Test all mappings and the absence of a second
  part for card 18. Existing scenes keep their fixture IDs, mappings and
  disk-backed restart/recovery behavior.
- The new scene provides a scope-owned `e2e` cover source behind the existing
  bounded presenter. Feed IDs yield normalized synthetic pixels on cold
  demand; other detail/Search IDs delegate to the existing synthetic catalog
  in that scope. Neither the feed nor its cover demand may issue Search
  calls or seed a production catalog registry. Exercise cold feed covers
  and stale cover completion before any search.
- The new scene uses a process-local memory `history.Store` with the normal
  `Acquire`/`Load`/`Save`/`Close` lifetime. It accepts no history directory:
  reject a nonempty `MY_BILIBILI_E2E_HISTORY_DIR` before filesystem access,
  and omit it in the new scene's launched environment. Regression checks use
  only synthetic sentinel directories, including a symlink alias to a
  stand-in normal store, and assert rejection without mutations. No real
  services, Keychain or account/history data. Existing disk-backed smoke
  scenes stay on driver-owned scratch; broader hardening of older fixture
  entrypoints is a separate follow-up, not part of this slice.

## Acceptance criteria

### BROWSE-AC-01

The offline client opens on an ordered, cover-first recommendation grid in the
agreed shell. At 1120 × 760 and 800 × 600 points and in light/dark appearance,
the user can reach the toolbar, sidebar and all cards without clipping.
Keyboard and pointer can open a card; card focus and selected route are
visible. The normal client has no fixture entry or sample content and retains
its real P0 landing actions.

### BROWSE-AC-02

After scrolling beyond the first grid viewport, activating a card opens that
exact BV in the same window and a Play action presents the correct moving
native picture. Multi-P selection changes the actual part; single-P has no
part selector or Next. Fullscreen then exit preserves the video/part and the
same return route. Back restores the card focus and previous viewport; changing
the column count while playing restores by ID rather than stale geometry.

### BROWSE-AC-03

Back works during a held detail/resolve and after an open failure. Delayed
completion, stale retry, account revocation and closing/minimizing during
retirement do not remount retired media, double-own a native engine, lose
history ownership or conceal a cleanup error. Opening B before A drains
can only mount B. Leaving during playback ends hidden audio; the last valid
visit can be continued via existing local history (not via a fake progress
timer). A temporary pane cannot hide an unresolved Continue or a player
that did not confirm pause.

### BROWSE-AC-04

P0 search and explicit link open still work from the new toolbar with the
existing validation/submit rules and distinct error/empty states. P0 QR
restore/revocation, same-part local Continue/Replay, delete/clear/recovery and
the same-visit delete/quality guarantee remain intact. Returning from a search
result retains its accepted pages. Opening the account or history pane does not
consume player shortcuts or implicitly reopen retired playback.

### BROWSE-AC-05

Recommendation cards and visible placeholders never require unbounded
image work. Offscreen demand is retired, stale cover results cannot paint a
different card, and the fixture cannot reach live Bilibili, real Keychain or
normal history. The normal build retains its existing credential and
automation boundaries.

## Verification matrix

| AC | Procedure | Fixture and OS | Evidence required |
| --- | --- | --- | --- |
| 01 | `gui.Tester`: route/sidebar, title/creator/duration and key activation at both sizes; manual light/dark and keyboard pass using the fixture client; normal-mode constructor/route regression. | Controlled desktop tests; macOS native app | Rendered routes and positive bounds; fixture screenshots, keyboard trace; no fixture screen in normal configuration. |
| 02 | New `client` smoke scene: wheel-scroll, open a multi-part card, Play, select P2, fullscreen and exit, then Back; repeat with a column change and open card 18. | Pinned local media, native macOS; key/anchor regression in `gui.Tester` | Same window; exact synthetic BV/CID, native frames showing the correct part marker and spatial pixel change while media time advances; restored anchor and toolkit-reported focus from the rendered tree. |
| 03 | Hold A detail/resolve, Back, accept B while A drains; invoke stale A Retry while B has failed in the same scope. Close before first paint. Test held Continue detail/resolve, deferred Play/Pause, failed and late pause and revocation. Exercise native Back with active media, then Continue, plus existing held-close. | Fake clock/workers and pinned local media; native macOS | Only B can mount; stale A action changes nothing; no second owner before join, no retained native owner/loader/audio after Back, accepted part/position in history, zero retained work at close. |
| 04 | Run desktop/catalog/history/account tests and existing `client` cases, adapted only for new control locations and route evidence. Exercise temporary History starting from active fixture playback. Re-run `full`, `source` and `danmaku` using fixture preview. | `e2e` client, no real credentials; native macOS | Explicit search (including BV as keyword) and direct open with `p=2`; invalid submit makes no request and preserves current visit; no implicit submit; search paging/retry; same visit after confirmed pause and temporary History, account dismiss origin, actual quality/danmaku/resume and session expiry/close. |
| 05 | Verify normal/tagged composition, 18 mappings, cold covers with zero Search, held old decode and offscreen/resized windows. Reject history path and symlink alias with unchanged synthetic sentinels. | Fake sources and transports; native grid evidence as in 02 | IDs from actual viewport, original cache caps, canceled stale demand; no route to real Keychain/history/network in the new scene, no new live route or normal RPC. |

The new smoke scene uses real wheel input rather than forcing a scroll value.
Retain the toolkit's top-level focus ID in the driver; match it to the exact
visible card. At the same window size and column count, compare the rendered
anchor ID and its offset relative to the viewport within 1 point, not just
whether the selected card is present. After column reflow require the exact
card to be visible and focused. Capture the accepted synthetic BV/CID via a
bounded `e2e` observation, not production telemetry or a shared receipt schema
change. For each tested part, capture two frames from the fitted video surface
at stable geometry and advancing media time. Bracket captures with observations
of the same window, navigation, BV/CID and current engine generation, with
current-engine picture present. Verify the correct marker in both captures
(P1 pink at x24,y24; P2 blue at x506,y24 in the
[pinned clips](../../internal/fixture/README.md)). Compare pixels inside the
fitted picture with danmaku and transient UI overlays absent; reject identical
interior pixels even with correct markers and advancing media time. A
dedicated Back predicate verifies no retained native
owner/loader/audio while allowing the same account and renewed cover work.
Negative driver tests reject frozen correct-marker frames, wrong card or part,
top-reset, lost focus and a retained engine. Keep existing motion, session
revocation and close predicates.

The suspend regression starts paused, queues Play, then requests the pane and
holds the Play and Pause native work. A pre-command Paused snapshot and cleared
intent must not hide the player. Release Play alone: the player still stays
visible. Release Pause, observe its reply and native pause, then verify the
same visit is suspended. Independently test no witness after a failed or
stale reply, and no pane change on a late acknowledgment after timeout or
revocation.

Run `go run ./cmd/dev check --race` and the tagged client/driver regression checks
listed in [tasks.json](tasks.json); build the exact fixture app/driver and use
the [native check procedure](../../docs/testing.md#native-macos-client-checks).
Bind arguments, receipts and screenshots to that candidate. Retain all
existing semantic checks and strict native deadlines; changing control
location is not a reason to weaken required evidence. Actual service,
platform support outside macOS and packaging beyond the existing developer
bundle are not verified by this fixture.

## Risks, rollback and decisions

- The pinned mygo code has scroll tracking and element focus primitives;
  source inspection is not proof of correct focus restoration after remount.
  Prove the actual keyboard flow at both sizes. If the existing toolkit cannot
  meet the acceptance condition, stop and return with the concrete limitation;
  do not replace the toolkit or silently accept a jump to the top.
- Navigation cannot reuse an array index or wait on a worker from the paint
  path. A temporary pane and a terminal Back intentionally have different
  effects on an existing visit. Verify both, including a failed/held open.
- Roll back the shell, wiring and fixture/driver changes together. No data
  migrations, Keychain changes, feed cache or feature flags to clean up. The
  existing Ubuntu fullscreen failure in [STATUS](../../STATUS.md) is not part
  of this proposal; report any recurrence separately.

## Review and evidence

Before freeze, an independent architecture reviewer checks the single-owner
navigation contract, shell/fixture boundaries, lifetime and evidence design.
The controller records the exact spec/task hashes, base and candidate identity,
then collects separate exact-candidate code/native review and a sanitized
claim/evidence/result/scope table. A final implementation handoff updates
`STATUS.md` and adds a report only after the actual checks. Neither this draft
nor a review of it grants implementation, remote-action or merge authority.
