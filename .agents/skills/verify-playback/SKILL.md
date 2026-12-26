---
name: verify-playback
description: Verify playback state, mpv adapter and fake renderer, player controls, danmaku and history continuation offline. Use for player or rendering changes.
---

# Verify playback

Run `go run ./cmd/dev verify --domain playback` with offline fixtures. Use
`--race` for changes to worker lifetimes, callbacks or teardown.

- For state and continuation failures, isolate `go test -count=1 ./internal/app ./internal/playback`.
  Check part/quality switches, stale source results and confirmed resume
  position when opening a Bilibili history item. Reproduce cloud resume offline with
  `go test -count=1 -tags e2e -run '^TestFakeBiliCloudResume$' ./cmd/my-bilibili`.
- For rendering and controls, use `go test -count=1 ./internal/adapters/mpv/... ./internal/desktop/pages/player`.
  Check fake renderer wakeups, frame ownership and cleanup on Back or close.
- For danmaku, run `go test -count=1 ./internal/danmaku ./internal/desktop/danmaku`.
  Check seek, pause, fitted bounds and retirement of the previous generation.

Rerun the domain after a fix, then follow [verify-my-bilibili](../verify-my-bilibili/SKILL.md).
For cgo, audio or video rendering changes, confirm the relevant
[libmpv checks](../../../internal/adapters/mpv/runtime/README.md#gpu-developer-build)
and [native fixture stages](../../../docs/testing.md#native-macos-client-checks)
on a local Mac. Use `full`, `source` or `danmaku` as appropriate; get explicit
approval before foreground fullscreen. Linux cannot prove native output or
cleanup. Report unexecuted native checks as `not-tested`.
