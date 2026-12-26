---
name: verify-my-bilibili
description: Run my-bilibili verification suites (dev check --race, e2e tests, 4-target cross-compile, and macOS native preview-smoke) and report platform coverage honestly. Use when verifying code changes or preparing a PR.
---

# Verify my-bilibili changes

Check [prerequisites](../../../docs/testing.md#prerequisites) and the assigned
acceptance criteria. Start with focused tests using offline fixtures.

**Cloud Linux / Ubuntu:** Run the [full offline suite](../../../docs/testing.md#cloud-linux-verification)
for every change: `go run ./cmd/dev check --race`, `go test -count=1 -race -tags e2e ./...`,
pinned `mygo vet` and four-target `CGO_ENABLED=0` vet/build with and without
`-tags e2e`. Do not run `package-preview` or `preview-smoke` on Linux. Report
macOS packaging, UI, Metal, libmpv and Windows runtime as `not-tested`.

**Local verification:** Apply every relevant check:

- **All changes:** Run the [local gate](../../../docs/testing.md#local-checks).
  Code changes require `--race`.
- **Desktop, UI, or playback:** Run [tagged e2e tests](../../../docs/testing.md#desktop-and-platform-checks).
  For MyGo views, also check UI usage.
- **Platform, adapter, or desktop:** [Cross-compile](../../../docs/testing.md#desktop-and-platform-checks)
  both default and tagged builds.
- **macOS UI, danmaku, or native playback:** On a Mac, run the relevant [native fixture stages](../../../docs/testing.md#native-macos-client-checks).
  Choose background stages by change scope. Ask the user before running
  `-stage fullscreen -allow-foreground` because it takes focus and switches Spaces.

Routine changes need no real account. Follow the [live check policy](../../../docs/testing.md#live-bilibili-checks)
on a local Mac only: transport changes, credentials or QR login/Keychain restore
changes, or milestone/RC sign-off. Live guest and signed-in checks each require
separate approval. Never put Bilibili credentials in cloud sessions, GitHub
Actions secrets or commits.

Report what ran, where, and what remains untested. Cross-compilation is not
runtime verification. Local checks are not CI, owner acceptance, or permission
to merge. Never weaken a check to make it pass.
