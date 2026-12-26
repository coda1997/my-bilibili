---
name: verify-bilibili-protocol
description: Verify Bilibili transport, account and catalog contracts offline with fakebili and probe tests. Use for adapter changes or suspected upstream schema drift.
---

# Verify Bilibili protocol contracts

Run `go run ./cmd/dev verify --domain protocol` first. This tests the
adapters, account and catalog rules, fakebili and `cmd/bili-probe` without
running the live probe. Isolate failures with:

```sh
go test -count=1 ./internal/adapters/bilibili/transport ./cmd/bili-probe
go test -count=1 -tags e2e -run '^TestFakeBili' ./cmd/my-bilibili
```

Reproduce the failing route with synthetic fixtures. Check request scope,
response decoding and refusal handling; for stateful flows check account
switches, recovery and save round trips. Add a regression, rerun the domain
with `--race` and follow [verify-my-bilibili](../verify-my-bilibili/SKILL.md).

**Live is separate, read-only and local macOS only.** Apply the
[live check policy](../../../docs/testing.md#live-bilibili-checks) first.
Never put credentials in cloud sessions, Actions secrets or commits.

- After specific guest approval, run `go run ./cmd/bili-probe -json`.
- Only for an eligible signed-in check with separate approval, use
  `go run ./cmd/bili-probe -signed-in -json` with the existing local Keychain
  session. Schema drift alone is not a signed-in trigger.
- If the approved plan includes recording, add `-record-dir "$dir"` with a
  fresh, existing private directory outside the checkout. Review sanitized
  fixtures locally before reuse. Never share raw responses, session material,
  signed media URLs or private media. A probe does not authorize writes.
