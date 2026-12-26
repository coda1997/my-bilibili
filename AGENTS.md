# Repository instructions

Go desktop client (macOS primary, Windows P2). [Current priorities](STATUS.md).

## Workflow and skills

Use [pstack](README.md#prerequisites) for development and review. Honor assigned
specs, checks and reviews. Read `reports/` or `experiments/` only if requested.

- Route by risk, not file count. Small fixes need no new spec, run record or
  orchestration by default. Reproduce defects; add a failing behavioral
  regression when coverage misses one.
- Features need a plan and acceptance criteria reviewed against code and tests.
- Architecture, accounts, native lifecycles or policy: agree on boundaries and
  failure cases first; verify each step and obtain independent review.
- Orchestrate only independent work with disjoint write scopes.

## Task routing

- [`my-bilibili-architecture`](.agents/skills/my-bilibili-architecture/SKILL.md)
- [`verify-my-bilibili`](.agents/skills/verify-my-bilibili/SKILL.md)
- [`verify-ui`](.agents/skills/verify-ui/SKILL.md)
- [`verify-bilibili-protocol`](.agents/skills/verify-bilibili-protocol/SKILL.md)
- [`verify-playback`](.agents/skills/verify-playback/SKILL.md)

## Coding conventions

One Go module for product and tools; `cmd/` wires entry points. No UI types
or transport DTOs in business packages. Decode in `internal/adapters/`.
UI calls use cases, not the network; painting never advances sessions or starts
requests. Preserve [async ownership, deadlines, cancellation, UI thread,
state, stale-result checks and cleanup order](.claude/rules/product.md).
Validate external inputs at entry; expected I/O and domain failures need
contextual errors, not panic or empty results.

## Verification and git hygiene

- Cloud Linux requires the [full offline suite](docs/testing.md#cloud-linux-verification);
  elsewhere require the [local gate and platform checks](docs/testing.md#local-checks).
  Never weaken checks or claim unverified results. Native macOS and Windows
  execution remains `not-tested` on Linux.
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
