# Status

Updated 2026-12-14. **Feature work is paused for owner architecture review.**

- **Merged:** macOS P0, same-window browse and return, and guest recommendations.
- **In review:** [MyGo retained views and signals](docs/architecture.md#window-and-playback-updates),
  the desktop verification workflow, shared catalog failure codes and the
  [client core](cmd/my-bilibili/client_core.go) refactor. The [read-only
  verifier](cmd/my-bilibili/internal/liveverify) now owns its plan and checks.
- **Stack:** Go 1.27.3, MyGo `v1.0.0-beta.13`, libmpv. Playback uses software
  decoding and rendering.

## Next actions

1. Review the client architecture with the owner.
2. Review signed-in recommendations, cover handling and HD playback separately.
   Check account isolation, playback smoothness and returning from playback.
3. For GPU playback, measure hardware decoding, frame transfer and actual
   display cadence with danmaku in a macOS window.
4. After signed-in recommendations, prioritize followed updates, cloud history,
   watch later and favorites. Select multi-part queue, read-only comments or
   creator pages before a dedicated macOS 27 UX pass.

## Owner action queue

The owner architecture review is pending. Live guest and signed-in checks
each need separate approval. P0, Phase 3, `0028` and `0029` are complete.

## Verification and availability

**December 14, migration and client refactor.** Targeted race tests passed for
the desktop, mpv adapter, client, login, preview driver, catalog and danmaku.
Both the default and tagged e2e tests passed for the refactored client, the
read-only verifier and the architecture boundaries. The PR tracks results for
the [full offline and native checks](docs/testing.md#desktop-and-platform-checks).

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
