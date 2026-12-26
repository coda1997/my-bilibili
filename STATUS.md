# Status

Updated 2026-12-26.

Favorites and history are the daily-use priorities. Further work on followed
videos, Watch Later and other account features is P3. Windows is
[P2](docs/adr/0005-platform-priority.md) and native Windows playback is
untested. Release and distribution are outside the project scope.

## Product

The [macOS developer app](README.md#run-the-macos-developer-app) supports QR
sign-in and Keychain restore. Guests and signed-in users can browse
recommendations, filter by duration and switch between grid and list views.
Use **视频搜索** or the toolbar for keywords, BV/av identifiers and video links.
Guest search can require service verification.

- **Creator spaces** show a profile, counts and paginated uploads in the app.
  Guests can browse. Signed-in viewers can follow and unfollow creators.
- **Playback** supports HD landscape and portrait videos, part and quality
  selection, theater mode and Chinese danmaku. The player shows up to 12
  related videos and paginated hot or latest comments with expandable replies.
  Signed-in viewers can like, comment and reply. Back retraces related
  videos before restoring the original list, scroll position and focus.
- **History** saves progress, creator names and eligible artwork on this Mac.
  The history page opens on **本机**. Signed-in users can switch to **B 站**
  for cloud history. Signed-in playback also reports progress to Bilibili.
  Resume uses the newer visit. Watch Later has
  no watch timestamp, so a local visit takes precedence.
- **Library** includes followed videos, favorite folders and Watch Later.
  Signed-in users can add and remove videos from favorites and Watch Later.
  The client remembers the page and scroll position for each section within
  the active account.

## Architecture and runtime

- The macOS bundle includes [light and dark app icons](https://github.com/coda1997/my-bilibili/pull/81).
  The [macOS UI update](https://github.com/coda1997/my-bilibili/pull/82) added
  avatars and automatic recovery when another process holds the history lock.
- [PR #83](https://github.com/coda1997/my-bilibili/pull/83) added memory and
  disk caching for public covers and avatars, protected resume positions
  while history loads and moved playback cleanup off the UI thread.
  See [performance budgets and measurements](docs/performance.md).
- [PR #107](https://github.com/coda1997/my-bilibili/pull/107) merged the
  [desktop design system](docs/architecture.md#desktop-design-system), shared
  components, page boundaries and [offline gallery](README.md#preview-desktop-components).
- [go.mod](go.mod) pins Go 1.27.5 and MyGo `v1.0.0-beta.14`. The app requires
  the local [libmpv developer build](internal/adapters/mpv/runtime/README.md#gpu-developer-build).
  On Apple silicon, libmpv prefers hardware decoding and renders into shared
  IOSurfaces. MyGo composites video and danmaku with Metal. GPU failures
  trigger [software rendering in the same session](docs/architecture.md#window-and-playback-updates).

## Acceptance and owner actions

- The owner architecture review is pending. Track the remaining macOS
  interaction checks in [#59](https://github.com/coda1997/my-bilibili/issues/59)
  and design system acceptance in [#84](https://github.com/coda1997/my-bilibili/issues/84).
- Verify account isolation when switching accounts and resume from a multi-part
  cloud history record. [Live guest and signed-in checks](docs/testing.md#native-macos-client-checks)
  each require separate approval.
- [Stage zero](docs/stage-zero.md) milestones M0, M1 and M3 have owner
  acceptance. [M2](https://github.com/coda1997/my-bilibili/pull/9) merged with
  positive feedback. Formal M2 acceptance is still unrecorded.
- The owner accepted [P0](reports/0041-p0-acceptance.md), [browse and return](specs/0028-macos-browse-player/spec.md)
  offline and [guest recommendations](specs/0029-home-recommendations/spec.md)
  live. [Phase 3](https://github.com/coda1997/my-bilibili/pull/24) activated
  Scheme B. [Protected changes](internal/rsi/tcb.go) require separate human
  policy and merge approval.

## Follow-ups

- Investigate the reported local search resize and slider setup failures.
- Evaluate [GPU batching](https://github.com/coda1997/my-bilibili/issues/31)
  and [native danmaku animation](https://github.com/coda1997/my-bilibili/issues/32).

Keep current state here. Record historical results in `reports/` and `git log`.
