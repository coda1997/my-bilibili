# Status

Updated 2026-12-15.

- [PR #28](https://github.com/coda1997/my-bilibili/pull/28) merged the MyGo
  upgrade, desktop verification workflow, shared catalog failure codes and
  client core refactor.
- The desktop client supports signed-in home recommendations, public archive
  covers and [HD playback](docs/architecture.md#window-and-playback-updates)
  for landscape and portrait videos.
- The client uses Go 1.27.3, MyGo `v1.0.0-beta.13` and libmpv. On Apple
  silicon, libmpv prefers hardware decoding and renders into shared IOSurfaces
  with OpenGL. MyGo composites video and danmaku with Metal. GPU setup or
  rendering failures trigger software rendering in the same session.

## Next actions

1. Review the client architecture with the owner.
2. Check the signed-in feed and the transition back from playback on macOS.
   Confirm account isolation, visible covers and playback smoothness.
3. After signed-in recommendations, prioritize followed updates, cloud history,
   watch later and favorites. Select multi-part queue, read-only comments or
   creator pages before a dedicated macOS 27 UX pass.

## Owner action queue

The owner architecture review is pending. Live guest and signed-in checks
each need separate approval. P0, Phase 3, `0028` and `0029` are complete.

## Verification and availability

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
libmpv installation. Portable bundling, signing and notarization remain open.
There is no public release. [Windows is P2](docs/adr/0005-platform-priority.md);
native playback and packaging are untested.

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
