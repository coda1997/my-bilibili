# my-bilibili

A Go desktop Bilibili client with macOS as the required platform and Windows
as P2 / nice-to-have, and an experiment in
spec-driven, independently reviewed agent development.

Browse recommendations, search for videos or creators and watch with Chinese
danmaku. Choose a part and quality. Sign in to browse followed creators' videos,
manage favorites and Watch Later, and resume from Bilibili watch history.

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

On the development Mac, open `my-bilibili.app` to connect to Bilibili. The app
restores a saved session from Keychain. To sign in by QR code, open **账号**.

- Use **视频搜索** or the toolbar search field to enter keywords, a BV/av
  identifier or a canonical video link. Sort **视频** by relevance, plays,
  publication date, danmaku or favorites. Filter by duration and category;
  **清除筛选** reloads all categories and durations in the selected order.
  Switch to **UP 主** to find creators by name and sort by fans or level.
  Changing search options restarts at page one using the submitted keyword.
  If there are no matches, **修改关键词** selects the original query.
- Click a creator search result, avatar or name to open **UP 主空间** without
  leaving the app. Scroll through up to 500 submissions. Back from a video
  restores the list position. Sign in to select **关注** or **已关注** to
  unfollow. If the result is uncertain, **重新核对** reads the status without
  repeating the change.
- Switch between **相关推荐** and **评论** without losing your reading position
  during the current video visit. Sort by **热门** or **最新** and expand
  replies inline. Sign in to like, comment or reply. **发送** or Enter sends
  the draft; **取消回复** keeps the text but removes the reply target. If
  delivery is uncertain, check the thread before sending the draft again.
- Hover over the player or comment icons to see their actions. The share
  arrow copies the current video's Bilibili link, including the part number
  after P1. No sign-in is required to copy a link.
- Select **画中画** or press **P** to keep watching while browsing. Drag the
  picture to move it or resize from an edge. The panel remembers its position
  and size. Hover or press **Tab** in the panel to reveal playback, seeking,
  volume and danmaku controls. Press **P** or choose **回到主窗口** to return
  without reloading. Closing the panel stops playback. Opening another video
  replaces it in the main window.
- Sign in to toggle **点赞**, choose one or two coins with **投币**, or confirm
  **一键三连** to like, coin and favorite together. Coins cannot be refunded.
  The player checks your account after each change. **重新核对** only reads
  the current state; it never resubmits a payment.
- Open **历史** to view Bilibili watch history. Choose a video to resume at
  the part and position Bilibili returns. The app reports progress only while
  signed in. It does not store watch history on this device. Guests start
  videos from the beginning.
- Open **连播** in the player to automatically advance parts or play a related
  video after the last part. Press Space to cancel a pending recommendation.
  Editing a comment or waiting for a post or like cancels automatic video changes.
  **单集循环** repeats the current part instead. All three switches default to
  off. This device remembers them, your preferred available quality, speed,
  volume (including mute), and danmaku settings across restarts.
- Use **我的收藏** and **稍后再看** to find saved videos. Adding or removing
  a video from either list updates your Bilibili account. The player's star
  opens the folder picker and shows the public favorite count when available.
  A highlighted star or a check mark indicates confirmed membership.
  If a change could not be confirmed, use **重新核对**
  to check its result without repeating it.

The bundle needs the existing development libmpv installation described in
[the runtime boundary](internal/previewbundle/bundle.go). It is not a portable
installer. To build a fresh bundle on that Mac from the repository root:

```sh
export GOTOOLCHAIN=local GOWORK=off
mkdir -p dist &&
  go run ./cmd/package-preview -output "$PWD/dist/my-bilibili.app" &&
  open ./dist/my-bilibili.app
```

The packager signs and verifies the app with the Mac's Apple Development
identity. The first switch from a temporary build may prompt for Keychain
access. Choose **Always Allow** for this app to reuse the grant on updates.
If several certificates match, use `security find-identity -v -p codesigning`
and pass the same `-sign <SHA-1 fingerprint>` on each build. For a temporary
build without a developer certificate, pass `-sign -`. The `-e2e` automation
bundle always skips developer signing.

The packager requires a fresh output path. For another build, choose a new
`.app` name under `dist/`. To run the offline preview, quit the app and run
`./dist/my-bilibili.app/Contents/MacOS/my-bilibili --fixture`.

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

Install Git and Go 1.27.5, the version pinned in `go.mod`, and put both on PATH.
The module name remains local (`my-bilibili`); it is not a published library
import path. The desktop client and playback experiments share the MyGo 1.0
beta pinned in `go.mod`/`go.sum`. The development check also uses Goldmark and
YAML v3 to validate the repository's agent Markdown
and skill frontmatter; product packages do not import those parsers. Initial module
download needs network access. On the development Mac, use Homebrew Go at
`/opt/homebrew/bin/go`. Check `go version` before running the commands below.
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
In trusted checkouts Claude's startup hook uses `sed` for the [status](STATUS.md)
intro. Copilot CLI uses `jq` for the same excerpt on review, planning,
architecture and status prompts. Neither utility is required for Go checks.
See the [agent context budget](docs/testing.md#agent-context-budget).

## Offline Bilibili contracts

`go run ./cmd/dev verify --domain protocol` replays the
[curated JSON envelopes](internal/adapters/bilibili/fakebili/testdata/contracts)
through the production adapters. The field names and types come from a
read-only probe; account, video, cursor, media and display values are synthetic.
The tests use fakebili for request validation and never need a real login.

The GET-only probe keeps the anonymous `Comments` check and samples up to two
pages each of hot and latest comments, then up to two pages of one thread.
`CommentPage` reports `skipped` with `login-required` if the guest preview
does not allow a complete check. `CommentReplies` can still run from a hot
preview; it reports a separate skip if no sampled root has replies.
Only `-signed-in` checks the viewer's archive `Relation`. The network budget
is 30 seconds after local session restore.

For a [separately approved local recording](docs/testing.md#live-bilibili-checks),
use a fresh private directory outside the checkout. `bili-probe -record-dir`
retains only known contract fields, at most three entries per array and the
service status. Other scalars are placeholders; binary bodies are omitted.
Review every file locally, minimize the samples and substitute synthetic
decoder inputs before reuse. Never commit the recording directory itself.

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
