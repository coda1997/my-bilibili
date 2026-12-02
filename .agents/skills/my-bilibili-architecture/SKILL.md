---
name: my-bilibili-architecture
description: Project-specific architecture boundaries, module ownership, cross-OS rules, and Bilibili/libmpv constraints for my-bilibili. Use before non-trivial design or code changes in this repo.
---

# my-bilibili architecture and boundaries

Read [STATUS](../../../STATUS.md) and [architecture](../../../docs/architecture.md)
before making non-trivial structural changes.

## Hard boundaries

- **Single Go module, modular monolith.** Keep product code and maintained
  development tools in Go; do not introduce a JavaScript app layer, database,
  generic event bus, or updater without a real product need.
- **UI and transport isolation.** Keep UI framework types (`mygo` / native GUI)
  and Bilibili HTTP/JSON transport DTOs out of business domain packages
  (`internal/account`, `internal/catalog`, `internal/danmaku`, `internal/history`,
  `internal/playback`, `internal/app`). Decoding and conversion belong in
  `internal/adapters/...`.
- **Cross-OS import hygiene.** `internal/architecture` tests enforce package
  dependency direction and cross-OS import boundaries. Keep Darwin/Windows
  platform-specific code behind proper build tags so `CGO_ENABLED=0`
  cross-compilation stays green for `darwin` and `windows`.
- **macOS `libmpv` runtime boundary.** macOS is the required platform (Windows
  is P2). Default playback uses `libmpv` with `mygo` UI
  ([ADR 0008](../../../docs/adr/0008-default-libmpv.md)). Development bundles
  depend on the local `libmpv` installation defined in
  `internal/previewbundle/bundle.go` until portable bundling is designed.
- **Secret and account hygiene.** Never put live account cookies, tokens,
  signed media URLs, or private media in specs, fixtures, logs, screenshots,
  or reports. Default tests must stay offline using controlled fixtures.

## Implementation conventions

- Validate external input at its owning boundary (CLI flags, files, Bilibili
  API responses, subprocess output, native callbacks).
- Preserve cancellation, timeout, goroutine ownership, callback thread
  affinity, stale-result guards, and resource cleanup in async UI/playback code.
- Return errors explicitly with context; do not swallow failures into empty
  results or use `panic` for expected I/O or domain errors.
- Avoid speculative abstractions or compatibility shims; add interfaces only at
  real external or test boundaries.
