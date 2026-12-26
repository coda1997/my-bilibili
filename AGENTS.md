# Repository instructions

`my-bilibili` is a Go desktop Bilibili client (macOS primary, Windows P2).

## Workflow and skills

Start with [STATUS](STATUS.md). Read only the guidance relevant to the task.
Do not read `reports/` or `experiments/` unless the task specifically asks.
Use [pstack](README.md#prerequisites) for general development and review.
Choose the workflow by risk, not by the number of files:

- **Local fix or small edit:** Reproduce the issue, make the smallest repair,
  and check the result. No new spec, run record, or orchestration by default.
- **Feature:** Define acceptance criteria, plan the change, and review the
  implementation and tests against those criteria.
- **Architecture, accounts, native lifecycles, or policy:** Agree on boundaries
  and failure cases first. Verify each step and get independent review.

Honor all assigned specs, checks, and reviews. CI uses `cmd/dev run` to record
results. The [optional tools](docs/architecture.md#delivery-control-plane)
are not daily steps. Use orchestration only for independent work with disjoint
write scopes.

## Task routing

- Architecture boundaries, module ownership, and platform constraints:
  [`my-bilibili-architecture`](.agents/skills/my-bilibili-architecture/SKILL.md)
  and [architecture](docs/architecture.md).
- Verification, race/e2e tests, cross-compilation, and macOS native smoke:
  [`verify-my-bilibili`](.agents/skills/verify-my-bilibili/SKILL.md) and
  [testing](docs/testing.md).
- Headless UI interaction, geometry, snapshots and MyGo vet:
  [`verify-ui`](.agents/skills/verify-ui/SKILL.md).
- Offline transport, account, catalog, fakebili and probe contracts:
  [`verify-bilibili-protocol`](.agents/skills/verify-bilibili-protocol/SKILL.md).
- Playback, mpv, danmaku and continuation:
  [`verify-playback`](.agents/skills/verify-playback/SKILL.md).

## Coding conventions

- Prefer a direct, scoped fix. Split files by responsibility, not line count.
  Add interfaces only for real dependencies or test boundaries.
- Keep product code and maintained tools in one Go module. Use `cmd/` for
  entry points and wiring. Put shared rules in the [package that owns the
  behavior](docs/architecture.md#packages). Reuse rules, not coincidental syntax.
- Keep UI types and transport DTOs out of business packages. Decode responses
  in `internal/adapters/`. UI actions call use cases, not the network. Painting
  must not advance a session or start network requests.
- Validate external input at the boundary that accepts it. Return errors with
  context for expected I/O and domain failures, not `panic` or empty results.
- Name the owner of each worker and resource. Preserve cancellation, deadlines,
  UI-thread access, state transitions, stale-result checks, and cleanup order.
- For a bug fix, add a regression test that fails before the fix if existing
  tests miss it. Test observable behavior, not the arrangement of the code.

## Verification and git hygiene

- Run focused tests while editing. On cloud Linux run the [full offline suite](docs/testing.md#cloud-linux-verification).
  Elsewhere run `go run ./cmd/dev check` (`--race` for code) and the relevant
  platform checks. Never weaken checks or claim unverified results. Report
  native macOS and Windows execution as `not-tested` on Linux.
- Use offline fixtures for routine work. Request [real-account verification](docs/testing.md#live-bilibili-checks)
  only on a local Mac for transport changes, credentials or login/restore
  changes, or milestone/RC sign-off. Live guest and signed-in checks each need
  separate approval. Never put Bilibili credentials in cloud sessions or
  GitHub Actions secrets. Keep secrets, cookies, signed media URLs and private
  media out of the repo, logs, screenshots and reports.
- [Protected changes](internal/rsi/tcb.go) require separate human policy and
  merge approval. A passing check is neither.
- Commit, push, open/merge PRs, or change remote settings only when the user
  asks. `pstack` autonomy does not override this rule.
