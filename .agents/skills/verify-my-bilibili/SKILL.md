---
name: verify-my-bilibili
description: Run my-bilibili verification suites (dev check --race, e2e tests, 4-target cross-compile, and macOS native preview-smoke) and report platform coverage honestly. Use when verifying code changes or preparing a PR.
---

# Verify my-bilibili changes

Check [prerequisites](../../../docs/testing.md#prerequisites) and the assigned
acceptance criteria. Use offline fixtures. Apply every relevant check:

- **All changes:** Run focused checks first, then the [local gate](../../../docs/testing.md#local-checks).
  Code changes require `--race`.
- **Desktop, UI, or playback:** Run [tagged e2e tests](../../../docs/testing.md#desktop-and-platform-checks).
  For MyGo views, also check UI usage.
- **Platform, adapter, or desktop:** [Cross-compile](../../../docs/testing.md#desktop-and-platform-checks)
  both default and tagged builds.
- **macOS UI, danmaku, or native playback:** Run the relevant [native fixture stages](../../../docs/testing.md#native-macos-client-checks).
  Choose background stages by change scope. Ask the user before running
  `-stage fullscreen -allow-foreground` because it takes focus and switches Spaces.
  Real service and account checks need separate approval.

Report what ran, where, and what remains untested. Cross-compilation is not
runtime verification. Local checks are not CI, owner acceptance, or permission
to merge. Never weaken a check to make it pass.
