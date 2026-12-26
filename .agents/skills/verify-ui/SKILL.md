---
name: verify-ui
description: Verify desktop UI interaction, layout geometry and optional PNG snapshots headlessly on Linux, and identify changes needing native macOS confirmation.
---

# Verify desktop UI

1. Run `go run ./cmd/dev verify --domain ui` from the checkout root. This
   covers `./internal/desktop/...`, tagged client e2e tests and pinned
   [MyGo vet](../../../docs/testing.md#desktop-and-platform-checks).
2. Exercise the changed interaction with synthetic data. Check keyboard and
   pointer focus, Back, scroll restoration and resizing at narrow and wide
   widths. Reproduce a failure with `go test -count=1 -run '<test>' ./internal/desktop`
   or the affected page package. Fix geometry or state, not the assertion.
3. For a visual change, use a fresh directory:

   ```sh
   snapshots=$(mktemp -d) &&
     go run ./cmd/dev verify --domain ui --snapshot-dir "$snapshots"
   ```

   The flag sets `BILI_UI_SNAPSHOT_DIR` for desktop tests. On checkouts with
   `TestVisualLayout`, inspect the generated PNGs for overlap, clipping and
   alignment alongside geometry assertions. If no PNGs were produced, report
   visual inspection as `not-tested`, not a pass.
4. Repeat the domain with `--race` for asynchronous changes, then follow
   [verify-my-bilibili](../verify-my-bilibili/SKILL.md). Linux does not prove
   native font rendering, window focus, Metal or fullscreen behavior. Confirm
   those on a [local Mac](../../../docs/testing.md#native-macos-client-checks);
   ask before any foreground fullscreen stage.
