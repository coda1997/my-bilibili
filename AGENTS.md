# Repository instructions

`my-bilibili` is a Go desktop Bilibili client (macOS primary, Windows P2).

## Workflow and skills

- Start with [STATUS](STATUS.md) for current product state and next actions. Do
  not read `reports/` or `experiments/` unless the task specifically asks for
  them.
- Use `pstack` (configured in `.claude/settings.json`; setup in
  [README](README.md#prerequisites)) for general planning, implementation,
  debugging, refactoring, and review workflows.
- `go run ./cmd/dev check` is the mandatory validation gate; CI uses
  `cmd/dev run` to record execution evidence. `cmd/dev orchestrate`, `metrics`,
  `reflect`, and `eval` are optional tools; ordinary `pstack` sessions do not
  automatically emit `runlog` or R4 evidence.
- Repo-specific skills live in `.agents/skills/` and are mirrored via symlinks
  in `.claude/skills/` (validated by `go run ./cmd/dev check`).

## Task routing

- Architecture boundaries, module ownership, and platform constraints:
  [`my-bilibili-architecture`](.agents/skills/my-bilibili-architecture/SKILL.md)
  and [architecture](docs/architecture.md).
- Verification, race/e2e tests, cross-compilation, and macOS native smoke:
  [`verify-my-bilibili`](.agents/skills/verify-my-bilibili/SKILL.md) and
  [testing](docs/testing.md).

## Core boundaries

- Keep product code and maintained dev tools in Go as a single-module modular
  monolith.
- Keep UI framework types and Bilibili transport DTOs out of business domain
  packages; keep transport decoding in `internal/adapters/...`.
- Validate external input at its owning boundary (CLI, files, network,
  subprocess, native callbacks). Return errors explicitly; do not use `panic`
  for expected I/O or domain failures.
- Preserve cancellation, state-transition, stale-result, and resource-ownership
  checks in async UI and playback code.
- Never commit secrets, live account cookies, signed media URLs, or private
  media to specs, fixtures, logs, screenshots, or reports.

## Verification and git hygiene

- Run `go run ./cmd/dev check --race` for code changes. Do not claim a
  playback, native macOS, Windows runtime, packaging, or CI check that was not
  actually run.
- Do not weaken existing checks or tests to make a change pass.
- Commit, push, open/merge PRs, or change remote settings only when the user
  asks. `pstack` autonomy does not override this rule.
