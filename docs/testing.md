# Tests, evidence, and CI

## Prerequisites

Install Git and the exact Go version in `go.mod` (currently 1.27.5), and make
both available on PATH. Installation/global shell changes require the user's
permission. Do not silently download a different toolchain to make a check pass.

The project pins its dependencies in [go.mod](../go.mod) and [go.sum](../go.sum).
For offline checks, populate the Go module cache with the pinned versions first.
The product foundation has no parser dependency. The development checker uses
Goldmark and YAML v3 only to validate agent Markdown and skill frontmatter;
product packages do not import those parsers.

From the repository root, with Bash/zsh:

```sh
export GOTOOLCHAIN=local GOWORK=off
git --version
go version
git status --short --branch
git rev-parse HEAD
```

For PowerShell on Windows:

```powershell
$env:GOTOOLCHAIN = "local"
$env:GOWORK = "off"
git --version
go version
git status --short --branch
git rev-parse HEAD
```

If `go version` reports an older release, check which `go` comes first on
PATH. The original macOS bootstrap under `.agent/toolchains/` predates the
current pin. Use `/opt/homebrew/bin/go` on the development Mac.
If tooling is absent, report the prerequisite and stop rather than inventing
test results. `gh` is needed only for GitHub operations, not local Go checks.

The [Copilot cloud setup](../.github/workflows/copilot-setup-steps.yml) runs
on Ubuntu 24.04 once the workflow is on `master`. It installs the Go version
from `go.mod`, runs `go mod download` even on cache misses, then checks
`go mod tidy -diff`, `go build ./...` and MyGo vet. Tidy and the MyGo CLI
fetch additional dependencies needed for offline checks. Setup does not
replace verification of the changed checkout.

## Focused verification

From the checkout root, choose a domain for each affected behavior. The
[umbrella skill](../.agents/skills/verify-my-bilibili/SKILL.md) routes to:

| Offline command | Coverage and troubleshooting |
| --- | --- |
| `go run ./cmd/dev verify --domain ui` | [verify-ui](../.agents/skills/verify-ui/SKILL.md): desktop interaction and geometry, tagged client tests, pinned MyGo vet |
| `go run ./cmd/dev verify --domain protocol` | [verify-bilibili-protocol](../.agents/skills/verify-bilibili-protocol/SKILL.md): Bilibili adapters, account, catalog, probe tests and tagged fakebili integration |
| `go run ./cmd/dev verify --domain playback` | [verify-playback](../.agents/skills/verify-playback/SKILL.md): player state and controls, mpv adapter, history, danmaku and tagged client tests |

Tests are uncached. Add `--race` to a focused run for race detection.
The runner uses the local toolchain with `GOWORK=off` and `GOPROXY=off`;
populate the module cache first, including MyGo CLI dependencies. It does
not launch live probes, access Keychain or run native smoke stages.

Use `--json` for a single stdout object containing `domain` and ordered
`steps`. Each step has `name`, `command`, `status` (`pass` or `fail`) and
`duration_ms`. A failure includes a short `output` tail, stops the run and
returns nonzero. For full diagnostics, rerun the reported `command` from the
checkout root in a POSIX shell. Environment values and arguments are quoted
for that shell, not PowerShell or `cmd.exe`.
Argument errors go to stderr.

For `ui`, `cloud` or `all`, `--snapshot-dir /absolute/path` creates the
directory if needed and sets `BILI_UI_SNAPSHOT_DIR` for desktop tests.
Use a fresh directory and inspect the PNGs when the checkout includes a
snapshot producer; the flag alone does not guarantee images.

## Cloud Linux verification

Run `go run ./cmd/dev verify --domain cloud` (`all` is an alias) for the
complete gate below. Both always enable race detection for host tests.
Focused verification alone is not the cloud gate.

Use cloud Linux (Ubuntu) for deterministic verification and a local Mac for
[native checks](#native-macos-client-checks). After focused tests, run **all**
of the following in a cloud session, regardless of change scope:

1. `go run ./cmd/dev check --race`
2. `go test -count=1 -race -tags e2e ./...`
3. Run `mygo vet` from the pinned module using the [commands below](#desktop-and-platform-checks).
4. Run the [cross-compilation loop](#desktop-and-platform-checks): with
   `CGO_ENABLED=0`, vet and build both default and `-tags e2e` for
   `darwin/amd64`, `darwin/arm64`, `windows/amd64` and `windows/arm64`.

On Linux, do not run `package-preview`, `preview-smoke` or native libmpv
checks. Report macOS packaging, UI, Metal and libmpv smoke and Windows native
runtime as `not-tested`. Hand off any required native checks to the target OS.

## Local checks

Use focused tests while editing. For example:

```sh
go test -count=1 ./cmd/dev ./internal/spec
go test -count=1 -race -run '^TestRecordedCheckDisplayFailures$' ./cmd/dev
go test -count=1 -race -run '^TestUnicodeWriteScopes$' ./internal/spec
```

Outside [cloud Linux](#cloud-linux-verification), choose **one** repository
check before handoff:

- Code changes: `go run ./cmd/dev check --race`.
- Non-code changes: `go run ./cmd/dev check` unless the assignment requires `--race`.

The [runner](../internal/check/check.go) validates spec contracts, workflow
integrity and Go formatting, then runs `go mod tidy -diff`, `go vet ./...`,
uncached tests (`-count=1`) and `go build ./...`. `--race` adds the race
detector to the same tests. It needs a supported platform and C toolchain;
report a missing prerequisite rather than dropping an assigned check.

Add the relevant [desktop and platform](#desktop-and-platform-checks) and
[native macOS](#native-macos-client-checks) checks. Use [recorded checks](#recorded-checks)
only for an assigned run. Orchestration and RSI are optional tools.

Default tests must use controlled fixtures, not a live Bilibili account,
cookies, authenticated media URLs, or external network access.

| Layer | What it proves | Additional evidence needed |
| --- | --- | --- |
| Unit/package tests | Deterministic behavior and regression cases | Run command, candidate identity and result |
| CLI/integration tests | Real process/filesystem interactions where exercised | Runtime OS, fixtures and observed behavior |
| Cross-compilation | Source compiles for a target | Does not establish native execution |
| Native UI/media smoke | Target OS behavior, input, playback and cleanup | Authorized fixtures and actual OS evidence for the exact candidate |
| Developer packaging | Contents of the built bundle and whether it launches on the tested host | Verify the exact artifact and its runtime dependencies; signing and public distribution need separate evidence |

Under [ADR 0005](adr/0005-platform-priority.md), macOS is the required product
runtime for M1, M2 and P0. Windows is optional P2: missing Windows native or
package evidence does not block those milestones and stays `not-tested`, never
PASS or a support claim. CI runs the full Go race checks on Ubuntu and
cross-compiles `darwin/{amd64,arm64}` and `windows/{amd64,arm64}`;
cross-compilation validates source compatibility only and does not establish
native macOS or Windows runtime execution.

Map ACs to tests or named manual checks in the spec. Record `pass`, `fail`, or
`not-tested` per required OS/capability. Coverage percentages describe tests;
they do not prove an AC or independent approval. The canonical Go check
validates the checked workflow inventory's skill frontmatter, routing, local
Markdown links and fragments, and repository containment. It does not execute
the semantic behavior of a skill or validate the completeness of a PR
description.

### Agent context budget

`go run ./cmd/dev check` bounds repository startup text in UTF-8 bytes:
root instructions, the `STATUS.md` introduction through the line before the
first level-two heading (reserved once for the Claude and Copilot hooks),
unscoped Claude and Copilot rules, and each canonical skill name and parsed
description once. Repeated globstars like `**/**` still match the whole tree.
Scoped rules, skill bodies, Claude mirrors, personal files such as
`CLAUDE.local.md` and host plugins are not charged. Keep skill entrypoints under `.agents/skills/`;
avoid a root `CLAUDE.md` or `AGENTS.override.md` masking `AGENTS.md`.

Run `go test ./internal/check -count=1 -run 'TestRepositoryContextRatchet|TestWorkflow'`.
When the total shrinks, lower `contextBudget` in [context.go](../internal/check/context.go)
to the measured value in the same change. The repository test rejects unused
headroom. Move detail to a scoped rule or skill body instead of raising the
ceiling. The checker never edits files or reads home directories.

For a routing change, add a temporary unique marker to the scoped rule.
In two fresh sessions read just a matching file and an unrelated file,
respectively. Only the matching read should reveal the marker; remove it
before handoff. Discovery alone is not proof of injection.

For template/skill changes, instantiate templates in an isolated scratch
checkout, validate through the real CLI, and exercise a realistic workflow.
When the skill-creator tooling is available, also run its bundled
`scripts/quick_validate.py <skill-directory>` on each changed skill. Record the
tool path/version and any unavailable validation; this external authoring
check is not a Python runtime requirement for the Go project.

### Optional Staticcheck trial

Use a standalone `staticcheck` binary (trial version `2026.2.2`). Run each
command separately to check `cmd` and `internal`, including their tests:

```sh
staticcheck -checks='SA*' ./cmd/... ./internal/...
staticcheck -checks='SA*' -tags=e2e ./cmd/... ./internal/...
```

Findings return a nonzero status. Compare the results before and after the
change; preserve tests that deliberately pass nil contexts or repeat cleanup.
Staticcheck is not part of `dev check` or CI.

## Desktop and platform checks

Cloud Linux sessions run all three blocks. Elsewhere, select by change scope.
For desktop, UI or playback changes, run the tagged offline tests:

```sh
go test -count=1 -race -tags e2e ./...
```

For MyGo view changes, run the UI checker from the pinned module against
the repository root. This uses the CLI's own dependencies, not the app's
`go.mod`. Offline use requires both the module and CLI dependencies in cache.

```sh
mygo_dir=$(go list -m -f '{{.Dir}}' github.com/egoist/mygo) &&
  test -n "$mygo_dir" &&
  go -C "$mygo_dir" run -mod=readonly ./cmd/mygo vet "$PWD"
```

For platform, adapter or desktop changes, match the [CI targets](../.github/workflows/check.yml).
Stop on the first failed command:

```sh
(
  set -e
  for target in darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
    export GOOS="${target%/*}" GOARCH="${target#*/}" CGO_ENABLED=0
    go vet ./...
    go build ./...
    go vet -tags e2e ./...
    go build -tags e2e ./...
  done
)
```

## Native macOS client checks

For macOS UI, danmaku or native playback changes, use an unlocked Mac with
the development libmpv installed. Build the fixture bundle and the
[preview driver](../cmd/preview-smoke) from the same source:

```sh
fixture_dir=$(mktemp -d) &&
  go run ./cmd/package-preview -e2e -output "$fixture_dir/my-bilibili-e2e.app" &&
  go build -o "$fixture_dir/preview-smoke" ./cmd/preview-smoke &&
  "$fixture_dir/preview-smoke" -h
```

Use the driver's help for the available `-stage` values. To check the choices
without building a bundle or opening a window, run `go run ./cmd/preview-smoke -h`.

Select the stages that exercise the change. Background stages open real
windows behind the active app. MyGo delivers synthetic input to the target
window. The driver checks native keyboard focus at startup.

- The default `full` checks core playback, resizing and cleanup. Use `source`
  for loading and cancellation, and `danmaku` for overlay controls and layout.
- Use `recommendations` for the guest feed and `recommendations-signed-in`
  for the signed-in feed. Add `client` for shared navigation, Back or focus
  restoration. All three use synthetic data.
- Ask the user before taking over the desktop. With explicit approval, run
  `-stage fullscreen -allow-foreground` separately on an unlocked Mac. This
  activates the fixture windows and switches Spaces for three player cycles,
  the danmaku popup and Escape checks, and the client’s second video part.
  Background reports mark the corresponding fullscreen checks `not-tested`.
  If fullscreen verification is assigned, report it as pending until it runs.

Run the driver once per assigned stage. Pass `-app` the absolute path to
`my-bilibili-e2e.app/Contents/MacOS/my-bilibili`, supply the assigned binary
digests with `-app-sha256` and `-driver-sha256`, and use a fresh absolute
`-output` directory with an existing parent for each run.

Native fixture stages do not need a real account. For live checks, follow
the [separate approval rules](#live-bilibili-checks).

## Live Bilibili checks

Routine UI components and layout, player controls and interaction, danmaku,
local history, caches, state machines and display of existing fields **do not
require a real account**. Use offline unit tests, stateful Fake Bilibili
fixtures, contract tests and `-tags e2e` as applicable.

Request real-account verification **only on a local Mac** and only for:

1. Changes to `internal/adapters/bilibili/transport/`, such as new routes,
   WBI signing, header or cookie routing, or write endpoints.
2. Changes to `internal/adapters/credentials/`, QR login or Keychain restore.
3. Periodic milestone or release-candidate sign-off on the macOS `.app`.

These triggers do not grant permission. Live guest and signed-in checks each
require separate user approval for a specific plan. A read-only plan never
authorizes writes. Use the [normal developer app](../README.md#run-the-macos-developer-app)
for live app and playback checks.

For transport changes or suspected upstream schema drift, an approved local
headless, read-only probe on macOS can check decoder compatibility without
building or clicking through the `.app`. Prefer guest access. Schema drift
alone is not a signed-in trigger, and a probe cannot establish app sign-off.

Never put real Bilibili cookies (including `SESSDATA` and `bili_jct`) or
other credentials in cloud sessions, GitHub Actions secrets or committed
files. Cloud datacenter IPs can also trigger Bilibili risk control (`-352`).
Keep session material, signed media URLs and private media out of logs,
screenshots and reports.

## Orchestrator offline checks

The [Phase 2 controller contract](../specs/0032-go-dag-orchestrator/spec.md)
defines these CLI surfaces:

```sh
go run ./cmd/dev orchestrate plan --spec specs/<id>
go run ./cmd/dev orchestrate packet --spec specs/<id> --role implementation --task <task-id> --base <rev>
go run ./cmd/dev orchestrate packet --spec specs/<id> --role code-review --base <rev> --head <rev> --out <file>
go run ./cmd/dev orchestrate run --spec specs/<id> --run <run-id> --race
go test -count=1 -race ./internal/check ./internal/orchestrator ./cmd/dev
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

Execution requires an authorized clean control checkout and an open Schema v2
run created with `dev run new`. The default worker is a live CLI adapter;
running `dev orchestrate run` is separate from running the offline test suite.
Use the full canonical `dev check --race` for candidate verification, and
`dev verify-scope --spec specs/<id> --task <task-id> --base <rev>` for scope.

Default `go test` makes zero live LLM calls. Planner/packet tests use controlled
spec snapshots; runner/controller tests use deterministic fakes and local
helper subprocesses in temporary Git repos. `TestOrchestrate` CLI tests exercise
JSON and flag guards, resolved revisions, regular-file output, parallel waves,
handoff and command review, resume, and structured halt/failure summaries.
The CLI integration seam replaces only canonical checks with a fast injected
function while still running real custom worker/reviewer subprocesses via
`GO_WANT_HELPER_PROCESS=1`. This proves process/filesystem wiring and controller
behavior, not live model quality or a particular provider installation.

Race tests establish behavior on the actual test host. macOS/Ubuntu tests and
Windows cross-compilation leave real Windows runtime `git worktree`
orchestration **not-tested**; they do not prove Windows process, locking, or
cleanup behavior.

## RSI offline checks

The [Phase 3 contract](../specs/0033-rsi-metrics-reflect-evals/spec.md#verification-matrix)
defines:

```sh
go run ./cmd/dev metrics
go run ./cmd/dev metrics --spec <spec-id>
go run ./cmd/dev reflect --min-occurrences 2 --cross-run-only --out <reflection.json>
go run ./cmd/dev eval --suite evals/suite.json --out <candidate-report.json>
go run ./cmd/dev eval --compare <baseline-report.json> --base <baseline-commit> --out <candidate-report.json>
go test -count=1 -race ./internal/check ./internal/rsi ./internal/orchestrator ./internal/architecture ./cmd/dev
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

`metrics` and `reflect` read validated local run history without rewriting it.
Reflection defaults to two occurrences and rejects `--min-occurrences <= 0`;
`--spec` is optional on both commands. Proposals are non-authoritative R8
recommendations. Reflection prints JSON unless `--out` selects atomic output.

The frozen [evals/suite.json](../evals/suite.json) has six required deterministic
cases: workflow integrity, write scope, R4 convergence, DAG orchestration, R8
reflection and TCB promotion. `dev eval` runs the live checkout, with no `--head`
flag, no network or live LLM calls, and no recursive `go test`. Isolated Git
harnesses use sanitized subprocess environments. It records source identity,
suite SHA-256 and individual case results; it is separate from the seven-step
canonical `dev check --race` and cannot replace independent review or PR CI.

`TestMetricsCLI` uses real mixed Schema v1/v2 stores and exact JSON comparisons.
`TestReflectCLI` verifies recurrence thresholds, distinct-run filtering, output
JSON and symlink rejection. `TestEvalCLI` exercises the real six-case suite and
controlled committed temp repositories for baseline/source binding, output
preflight, same-file baseline read-before-write, mutable/TCB classification,
unknown scope, dirty sources and regression decisions. Atomic-output tests
preserve existing data on encoding failure and reject a symlink introduced
before rename. Report output uses temp-file sync/close/rename; existing
non-regular targets fail closed before evaluation and are rechecked before
rename.

Standalone required-case failure, `reject-regression`, and `reject-dirty` return
nonzero after printing JSON. `needs-human-policy-approval` and
`eligible-for-review` return zero with `autonomous_promotion_allowed: false`;
they never authorize merge. Comparison without `--base` leaves scope unknown
and requires human policy approval for a clean non-regressing result.
`--base` requires `--compare` and must resolve to the baseline source commit
before eval or output writes; the baseline is loaded before `--out` replacement
even when both paths are identical.

Race results establish behavior only on the actual test host. Default tests
are offline; no live provider/model quality, account, media or packaging result
is established. Windows cross-compilation proves source compatibility, while
**Windows runtime remains not-tested**.

## Recorded checks

The controller runs these from its checkout, substituting the selected spec
and returned run ID; workers run ordinary checks and return sanitized logs:

```sh
go run ./cmd/dev run new --spec specs/<id>
go run ./cmd/dev verify-scope --spec specs/<id> --task <task-id> --base <rev>
go run ./cmd/dev check --run <run-id> --race
go run ./cmd/dev run status --id <run-id> --events
```

`dev run note` accepts optional Schema v2 telemetry flags (`--task`, `--role`,
`--review-round`, `--fix-iteration`, `--failure-signature`, `--duration-ms`,
`--findings-file`) and enforces R4 limits in `internal/runlog`. Extending a
stopped R4 budget requires explicit human direction recorded via
`dev run override --id <run-id> ... --confirm-human-override`, which is local
observability only and never grants review, policy, or merge approval.

For an explicitly allowed dirty development baseline, add `--allow-dirty` to
`run new`. The run freezes spec/task inputs, not the entire source tree. Do not
commit just to bypass the dirty-tree safeguard when the user has not authorized
a commit.

Preserve failing evidence too. A display/terminal failure must not discard a
completed check's durable outcome, but still makes the CLI return an error.
An evidence persistence failure must not be reported as recorded success.
After interruption inspect the run; rerun operations whose completion is not
established. Only the controller attaches logs beneath its own run directory.

## GitHub Actions

The canonical definition is [check.yml](../.github/workflows/check.yml): PRs,
pushes to `main`/`master`, and manual dispatch run the complete Go checks with
`--race` on Ubuntu 24.04, followed by `CGO_ENABLED=0` cross-compilation
(`go vet` and `go build`, both default and `-tags e2e`) for `darwin/amd64`,
`darwin/arm64`, `windows/amd64`, and `windows/arm64`. Action revisions are
pinned, repository token permissions are read-only, and checkout does not
retain Git credentials. Cross-compilation verifies build and vet compatibility
only; macOS runtime, race, Chinese font, and native client checks still require
an actual Mac.

- Foundation restores Go modules and build outputs in two-day UTC windows.
  A miss falls back to the latest Foundation snapshot for the same runner
  platform, Go version and `go.mod`/`go.sum` digest. Only a successful push to
  protected `master` can save a missing window, after evidence upload. This
  refreshes active build entries before Go trims old files from an immutable
  snapshot. After a long idle period the first build may still be cold.
  PRs and manual runs only restore; tests always run with `-count=1`.
- Every Go package and active spec is checked, but the CI run recorder is
  hardcoded to `specs/0001-foundation`. Feature-specific evidence selection is
  not implemented. Record feature AC evidence separately; do not claim that
  the uploaded foundation record proves the feature's acceptance.
- Record the run URL and the revision checked out by each job in the PR or
  handoff. For a PR, record both its head and the tested merge commit. A push
  to `master` is a separate run at the merged SHA.
- Artifacts are run logs/records, not app binaries or installers. Retention is
  14 days; retain durable conclusions and required evidence before expiry.
- Remote status, protected branches, and required reviews are not established
  by this YAML. Check remote policy separately; never infer enforced gates.

GitHub Actions does not package, sign or publish the app. A release needs a
separately approved revision and credentials outside the PR workflow.
