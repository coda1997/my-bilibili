---
name: my-bilibili-architecture
description: Before non-trivial design or code changes, check Go ownership, OS, Bilibili and libmpv boundaries.
---

# my-bilibili architecture and boundaries

[Current state](../../../STATUS.md) and [coding conventions](../../../AGENTS.md#coding-conventions).

- **Design:** Split files by responsibility, not length. Interfaces require
  real dependencies or test boundaries. Share rules in their owning package,
  not coincidentally similar syntax.
- **Ownership:** Find the [existing package](../../../docs/architecture.md#packages)
  and its callers. Keep the [modular monolith](../../../docs/architecture.md#application-shape).
  Do not add a JavaScript layer, database, event bus, or updater without a
  product need.
- **Async UI or playback:** Trace [window updates](../../../docs/architecture.md#window-and-playback-updates)
  and the [async contract](../../../docs/architecture.md#async-contract-requirements).
  Check [product boundaries](../../../.claude/rules/product.md) including
  cancellation, deadlines, worker ownership, callback affinity and cleanup.
  Check what happens if a result arrives after Back, an account change, or close.
- **Platform code:** Keep OS-specific imports behind build constraints. Check
  [dependency directions](../../../internal/architecture) and [cross-compilation](../../../docs/testing.md#desktop-and-platform-checks).
- **Native playback:** Follow the [libmpv decision](../../../docs/adr/0008-default-libmpv.md).
  The macOS development bundle depends on the [pinned local runtime](../../../internal/previewbundle/bundle.go).
