# Status

Updated 2026-12-17.

- [PR #28](https://github.com/coda1997/my-bilibili/pull/28) merged the MyGo
  upgrade, desktop verification workflow, shared catalog failure codes and
  client core refactor.
- The desktop client supports signed-in home recommendations, public archive
  covers and [HD playback](docs/architecture.md#window-and-playback-updates)
  for landscape and portrait videos.
- The local macOS UI update adds a material sidebar, a shared search toolbar,
  duration filters, grid and list views, and a responsive player with theater
  mode. The player can request up to 12 related videos and the first 20
  top-level comments. Both public reads worked during live macOS checks.
- Signed-in users can browse followed videos, cloud history, watch later and
  their own favorite folders in the local build. Home recommendations, related
  videos and the player offer adding or removing a video in a chosen favorite
  folder or watch later.
  History and watch later can resume a video from a recorded part and time.
  Scrolling danmaku shares one presentation clock. Same-direction comments
  can reuse a lane with eight logical pixels of clearance and a global limit
  of 16 visible comments.
- The client uses Go 1.27.3, MyGo `v1.0.0-beta.13` and libmpv. On Apple
  silicon, libmpv prefers hardware decoding and renders into shared IOSurfaces
  with OpenGL. MyGo composites video and danmaku with Metal. GPU setup or
  rendering failures trigger software rendering in the same session.

## Next actions

1. Review the client architecture with the owner.
2. Check live account isolation across account changes and multi-part resume
   from cloud history when a suitable record is available.

For daily use, the personal library only needs browsing favorites and viewing
history. Further work on followed videos, watch later and other account
features is P3. Release and distribution are outside the project scope.

## Owner action queue

The owner architecture review is pending. Live guest and signed-in checks
each need separate approval. P0, Phase 3, `0028` and `0029` are complete.

## Verification and availability

**December 17, signed-in macOS checks.** From the home feed, adding a video
to the default favorite folder and removing it both worked. Watch later
initially needed a manual recheck after each change. The client now reads
the list again if it still shows the previous state after a successful
change. A second live check confirmed both adding and removing a video
without manual intervention. Reopening each menu confirmed the original
membership after the tests.

**December 17, local interaction updates.** Reopening a video from the feed,
search or favorites resumes the latest unfinished local part. Back retraces
related videos before returning to the list. Audio level and mute carry over
between videos. The compact player stays visible while reading comments.
Duration filters survive feed refreshes. Search filters and sorts the loaded
pages and shows the submitted query. Creator links open the public submissions
page in the default browser. Local history uses available artwork and creator
names from the current catalog session.

**December 16, local UI polish.** Recommendations, favorites and cloud history
show card placeholders on first load. Refresh and search pagination keep the
current viewport in place. Changing the recommendation layout retains the
visible video. The sidebar keeps the same width across tabs. A single history
page opens on this device's progress and can switch to Bilibili's read-only
history. The client saves playback progress on this device only.
Opening a video starts playback automatically. The search field accepts
keywords, BV/av identifiers and canonical video links. The seek bar and clock
hold the requested position while the player catches up.
In the main client, bottom comments clear the measured controls both before
first play and after pausing. A native macOS run with a synthetic fixed comment
verified both states at the same two-second position. The standalone fixture
player still dims bottom comments under its own controls.

**December 16, live macOS checks.** A temporary native harness isolated guest
and signed-in sessions and used disposable local history. Both feeds loaded,
refreshed and restored the scroll position after playback. Favorite folders,
pagination, playback from favorites, cloud history pagination and single-part
resume worked. A 1080p video advanced for ten minutes with no observed
position stall over one second. Four short samples with active danmaku
measured 59.21–60 presentations per second. Guest search required service
verification. After filtering course cards and videos with unsupported
durations, two signed-in searches returned 48 videos across three pages and
38 across two. The thumbnail fix loaded all 12 home covers and the previously
failing related-video sidebar. Local history resumed part 2 of a 30-part video
at the saved 51-second position. Cloud history returned to page 2 after playback.

**December 16, local build.** Offline tests covered the four library pages,
navigation, resume, stale requests and sign-out. Tagged race tests, MyGo UI
vet and four cross-build targets passed. After timeouts entering fullscreen
while locked, all seven macOS `preview-smoke` stages passed 169 automated
checks on the unlocked Mac. Independent review confirmed Chinese glyphs for
both parts.

With the shared clock and lane reuse, the danmaku, fullscreen, full playback
and client stages passed 128 checks. In a local MyGo benchmark with 16 warm
layouts, preparation fell from 11 allocations and 5,720 bytes per sample to
two allocations and 2,816 bytes. Repainting reused all layouts. Three short
foreground runs on the offline clip measured 59.17–59.33 presentations per
second using Metal timestamps. After the first half-second, three of 982
intervals exceeded 25 ms. Follow-ups cover
[GPU batching](https://github.com/coda1997/my-bilibili/issues/31) and
[native animation](https://github.com/coda1997/my-bilibili/issues/32).

**December 15.** All seven macOS `preview-smoke` stages passed 169 automated
checks. `recommendations` and `recommendations-signed-in` use separate
synthetic sessions to check visible covers, keyboard refresh, playback and
Back at 1120 × 760. Both stages reopen the video, resize to 800 × 600, then
check focus and visible covers on return. Independent screenshot review
confirmed the restored covers and Chinese danmaku for both parts. The `nativehd` test
`TestNativeHDDetail` verified single-pixel detail offscreen at 1280 × 720,
1920 × 1080 and 1080 × 1920 with local ffmpeg and the pinned arm64 libmpv.
Tagged race tests, MyGo UI vet and the [four cross-build targets](docs/testing.md#desktop-and-platform-checks)
passed.

The [GPU runtime](internal/adapters/mpv/runtime/README.md#gpu-developer-build)
passed native tests for normal playback and recovery after initialization,
first-frame and mid-playback failures. In four eight-second window measurements
on an M5 Mac with danmaku, H.264 and HEVC 1080p60 fixtures in both orientations
used VideoToolbox and IOSurfaces. The display showed 59.46–60 distinct frames
per second. Landscape H.264 skipped three frames.

The [developer build](README.md#run-the-macos-developer-app) requires the local
libmpv installation. [Windows is P2](docs/adr/0005-platform-priority.md) and
native Windows playback is untested.

## Product

- **macOS P0:** QR sign-in, Keychain restore, search or open, multi-part
  playback, quality selection, Chinese danmaku and local history/resume.
  See [real playback](reports/0039-p0-real-client.md) and [repairs](reports/0040-p0-focused-repair.md).
- **December 2:** The owner confirmed [browse and return](specs/0028-macos-browse-player/spec.md)
  offline ([PR #25](https://github.com/coda1997/my-bilibili/pull/25)) and
  [guest recommendations](specs/0029-home-recommendations/spec.md) live
  ([PR #26](https://github.com/coda1997/my-bilibili/pull/26)). Both passed
  independent review and candidate CI. UX polish was deferred.

## Milestones

- [Stage zero](docs/stage-zero.md): M0 accepted November 10, M1 November 13
  and M3 November 17. M2 merged in [PR #9](https://github.com/coda1997/my-bilibili/pull/9)
  with positive owner feedback but no recorded formal acceptance.
- The owner [accepted P0 at `4443b69`](reports/0041-p0-acceptance.md) on
  November 18. [PR #16](https://github.com/coda1997/my-bilibili/pull/16) merged
  as `ec4e275`; [PR #17](https://github.com/coda1997/my-bilibili/pull/17)
  stabilized the Ubuntu fullscreen fixture.
- Phase 3 [PR #24](https://github.com/coda1997/my-bilibili/pull/24) activated
  Scheme B. [Protected changes](internal/rsi/tcb.go) require separate human
  policy and merge approval.

## Follow-ups

- Investigate local resize-search and slider setup failures without weakening checks.
- Add [expiry tests](specs/0024-playback-promotion/spec.md) for `Toggle` from
  Ended and reselecting the current part.

Keep current state only here and update it when it changes. History belongs in
`reports/` and `git log`; exact base revisions belong to the run, review or PR.
