# my-bilibili

A Go desktop Bilibili client with macOS as the required platform and Windows
as P2 / nice-to-have, and an experiment in
spec-driven, independently reviewed agent development.

The macOS developer app restores a saved Bilibili account from Keychain. Search
for an ordinary user-uploaded video or open its BV/av identifier or canonical
link, choose a part and an available quality, and watch with Chinese danmaku.
Local history lets you continue the same part after restarting the app. The
[real playback report](reports/0039-p0-real-client.md) covers the earlier
account run; the [repair report](reports/0040-p0-focused-repair.md) records
the offline checks and native fixture results for the corrected build.

## Start here

- [STATUS](STATUS.md): current state, next actions, blockers and the owner
  action queue. Read this first.
- [Architecture](docs/architecture.md) and [decisions](docs/adr/)
- [Tests and prerequisites](docs/testing.md)
- [Milestone exit criteria](docs/stage-zero.md)
- [Native playback commands](experiments/playback/cmd/README.md#default-libmpv-playback)
- `reports/`: dated handoffs and reviews. They are history and describe their
  own candidates.

## Run the macOS developer app

On the development Mac, unzip the verified developer bundle and open
`my-bilibili.app`. The normal app uses the real service. If it already has a
saved session it restores it automatically; otherwise sign in from the account
pane. Use **发现** to search or open a video and **历史** to continue watching.
History lives on this Mac; searches and playback do not post anything to Bilibili.
If you change quality while a saved position is being restored, the new
quality resumes from that same position.

The bundle needs the existing development libmpv installation described in
[the runtime boundary](internal/previewbundle/bundle.go). It is not a portable
installer. To build a fresh bundle on that Mac from the repository root:

```sh
export GOTOOLCHAIN=local GOWORK=off
go run ./cmd/package-preview -output "$PWD/my-bilibili.app" && open ./my-bilibili.app
```

The packager signs and verifies the app with the Mac's Apple Development
identity. The first switch from a temporary build may prompt for Keychain
access. Choose **Always Allow** for this app to reuse the grant on updates.
If several certificates match, use `security find-identity -v -p codesigning`
and pass the same `-sign <SHA-1 fingerprint>` on each build. For a temporary
build without a developer certificate, pass `-sign -`. The `-e2e` automation
bundle always skips developer signing.

The output path must not already exist. For the offline preview, quit the app
and run `./my-bilibili.app/Contents/MacOS/my-bilibili --fixture`.

## Preview desktop components

Run `go run ./cmd/design-gallery` to open the offline gallery without starting
the player or restoring an account. Try Tab, arrows, Escape, the volume slider,
the quality menu and the retry action. Switch the system appearance and
accessibility settings while the window is open to check live updates.

For repeatable offline screenshots, point `BILI_GALLERY_DIR` at an existing
directory outside the checkout. The MyGo tester renders 1120 × 760 and
800 × 600 at 2× in light, dark, reduced transparency and high contrast with
reduced motion. The test simulates preferences and overwrites its eight PNGs.

```sh
BILI_GALLERY_DIR=$(mktemp -d)
export BILI_GALLERY_DIR
go test -count=1 -run '^TestGallery$' ./internal/desktop/design/gallery
open "$BILI_GALLERY_DIR"
```

See [desktop design system](docs/architecture.md#desktop-design-system) for
component ownership and [performance acceptance](docs/performance.md) for
the client benchmarks.

## Prerequisites

Install Git and Go 1.27.3, the version pinned in `go.mod`, and put both on PATH.
The module name remains local (`my-bilibili`); it is not a published library
import path. The desktop client and playback experiments share the mygo 1.0
beta pinned in `go.mod`/`go.sum`. The development check also uses Goldmark and
YAML v3 to validate the repository's agent Markdown
and skill frontmatter; product packages do not import those parsers. Initial module
download needs network access. The current macOS checkout uses the owner's global
Homebrew Go at `/opt/homebrew/bin/go`; its local toolchain is only a backup.
See [testing](docs/testing.md#prerequisites) for Windows and fresh-clone setup.
Explicit native experiment commands are in
[the experiment guide](experiments/playback/cmd/README.md); ordinary Go tests
do not establish native media or platform support.

For code changes, run the [local checks](docs/testing.md#local-checks) once
with the race detector:

```sh
export GOTOOLCHAIN=local GOWORK=off
go run ./cmd/dev check --race
```

The race detector needs a supported platform and C toolchain;
this is a testing requirement, not a production cgo dependency.

General agent workflows use the `pstack` plugin enabled in `.claude/settings.json`.
In a fresh environment, install `pstack` and run `/pstack:setup-pstack` once.

The initial macOS bootstrap also preserves a checksum-verified local toolchain
under the ignored `.agent/toolchains/go1.27.3/` directory. It is not included in
fresh clones and is not portable to other OSes. If it exists on this checkout,
enable it for the current shell without changing system configuration:

```sh
export PATH="$PWD/.agent/toolchains/go1.27.3/bin:$PATH"
```

Local toolchain provenance is recorded in `.agent/environment.json`.

## Start or resume recorded work

Use this workflow for an assigned recorded run, not for routine local fixes.
Ordinary `pstack` sessions do not create run records automatically.

```sh
go run ./cmd/dev run new --spec specs/<selected-spec>
go run ./cmd/dev run list
go run ./cmd/dev run status --id <run-id>
go run ./cmd/dev run note --id <run-id> --phase implementation --message "Describe the checkpoint and next action"
go run ./cmd/dev check --run <run-id> --race
go run ./cmd/dev run finish --id <run-id> --outcome needs-human --message "Implementation checked; independent review still required"
```

Replace `<selected-spec>` with the assigned spec directory and use the printed
run ID in place of `<run-id>`. An uncommitted development checkout
requires `run new ... --allow-dirty`; its manifest explicitly records the dirty
or unborn source baseline. Such a run is not release evidence.

`run finish --outcome succeeded` records an execution outcome only. It never
approves a specification, closes review findings, authorizes a merge, or marks
stage zero complete.

## Where work is saved

| Location | Purpose | Versioned? |
| --- | --- | --- |
| `docs/`, `specs/` | Decisions, protocol, acceptance criteria, task definitions | Yes |
| `.agent/runs/<run-id>/` | Frozen inputs, immutable event records, local evidence | No |
| `reports/` | Sanitized durable handoffs, conclusions, links to evidence | Yes |
| `.agents/skills/` | Project-specific architecture and verification skills (mirrored in `.claude/skills/`) | Yes |
| GitHub Actions artifacts | Copies of CI run evidence, not app packages; retained for 14 days | Public remote, not Git history |

Chat history is context, not the source of truth. Local runs are persistent
across process restarts but are not a backup. Before deleting a checkout,
preserve important sanitized conclusions in `reports/` and copy required
evidence to access-controlled durable storage. CI artifacts expire.
