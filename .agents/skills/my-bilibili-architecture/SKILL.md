---
name: my-bilibili-architecture
description: Project-specific architecture boundaries, module ownership, cross-OS rules, and Bilibili/libmpv constraints for my-bilibili. Use before non-trivial design or code changes in this repo.
---

# my-bilibili architecture and boundaries

Start with [STATUS](../../../STATUS.md) and the [coding conventions](../../../AGENTS.md#coding-conventions).
Before a structural change, check the relevant boundary:

- **Ownership:** Find the [existing package](../../../docs/architecture.md#packages)
  and its callers. Keep the [modular monolith](../../../docs/architecture.md#application-shape).
  Do not add a JavaScript layer, database, event bus, or updater without a
  product need.
- **Async UI or playback:** Trace [window updates](../../../docs/architecture.md#window-and-playback-updates)
  and the [async contract](../../../docs/architecture.md#async-contract-requirements).
  Check what happens if a result arrives after Back, an account change, or close.
- **Platform code:** Keep OS-specific imports behind build constraints. Check
  [dependency directions](../../../internal/architecture) and [cross-compilation](../../../docs/testing.md#desktop-and-platform-checks).
- **Native playback:** Follow the [libmpv decision](../../../docs/adr/0008-default-libmpv.md).
  The macOS development bundle depends on the [pinned local runtime](../../../internal/previewbundle/bundle.go).
