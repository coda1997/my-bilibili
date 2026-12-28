# Architecture baseline

Current state is in [STATUS](../STATUS.md); this document describes stable
boundaries only. Decisions are listed at the end.

## Product scope

Build a Bilibili desktop client, not a replacement Bilibili service. Target
macOS as the required platform; Windows is P2 / nice-to-have, nonblocking for
M1, M2 and P0 under the owner
[platform-priority decision](adr/0005-platform-priority.md) of 2026-11-12.
The application and UI code we maintain should be Go;
operating-system media facilities are allowed. The accepted M1 decision retains mygo's native Go UI with libmpv playback
behind the existing plain boundary.

## Application shape

Use one Go module and a modular monolith. Introduce capability packages only
when implementing a real slice, such as account, catalog, and playback.
Do not create empty packages for every imagined future feature.

- UI and presenters invoke application use cases and expose observable state.
- Business modules own the interfaces they consume at external boundaries.
- Bilibili adapters own request details and external DTO conversion.
- Playback adapters own media handles, controls, events, and cleanup.
- Platform adapters own credential storage and operating-system facilities.
- One composition root wires implementations into the application.

Business modules must not import UI types, platform handles, database drivers,
or Bilibili transport DTOs. Cross-module dependencies must be explicit.
[Dependency tests](../internal/architecture/imports_test.go) check the plain
business boundary across `catalog`, `app`, `playback` and `danmaku`,
including their tests. They also keep `experiments/` out of product imports.
The [account check](../internal/architecture/account_imports_test.go) rejects
`net/http`, its subpackages and nonstandard packages. These checks cover all
four [CI cross-build targets](testing.md#desktop-and-platform-checks) with
cgo disabled, Linux amd64 with cgo off and on, and the cgo-enabled builds
for Darwin arm64 and Windows amd64.

## Packages

| Owner | Responsibility |
| --- | --- |
| `internal/account`; `internal/adapters/credentials` | Login, restore and revocation; the platform adapter stores and verifies session material in Keychain. |
| `internal/adapters/bilibili` | Private session encoding, scoped web reads and signed-in history, likes, coins, triples, favorites, Watch Later and comment changes. Catalog, playback and danmaku adapters turn service responses into plain feature types. |
| `internal/catalog` | Parse direct entries, search and paginate, and replace recommendation batches. Own video and part identities, results and the cover boundary. |
| `internal/app` | Own one video's details, selected versus playing part/quality, source requests and confirmed resume seek. |
| `internal/adapters/localprefs` | Load and atomically replace device playback and danmaku preferences in the user config directory. |
| `internal/playback`; `internal/adapters/mpv` | Validate input under the chosen policy and own the native playback engine. The mpv adapter reports when the current engine has actually painted a picture. |
| `internal/danmaku` | Load bounded segments for the accepted part/generation and schedule visible comments against native playback time. |
| `internal/desktop` | Native recommendations, discovery, history, account and player views. Render fitted video and Chinese text without owning transport data. |
| `cmd/my-bilibili` | Compose the normal or synthetic backends, publish verified account changes, retire outgoing work and close the window after ownership ends. |
| [`cmd/my-bilibili/internal/liveverify`](../cmd/my-bilibili/internal/liveverify) | Run the fixed `--verify-readonly` plan. Own the account restrictions, request limits, restart checks and sanitized receipts. |
| `internal/fixture`; `internal/previewbundle` | Verified bundled media, runtime checks, developer packaging and strict evidence formats. Product code does not import the probes in `experiments/`. |

A verified account publishes a service scope that can be revoked. Switching
account or closing the app cancels outstanding work; late responses cannot
replace the active session. Credentials stay on their permitted API routes.
The normal app explicitly opts into HTTPS media playback. The media opener
accepts only playback headers under that policy; it does not receive account
cookies. The fixture player keeps its local-file policy.

`app.Source` returns a playback input with an optional expiry. A single worker
resolves the latest requested part/quality; its timeout includes queue wait.
Only a UI-thread tick can accept the current result. The player refreshes a
cached input inside its expiry margin. A quality change keeps the current
part and restores position; an explicit part change starts a new visit. To
resume from History or Watch Later, the composition root opens the video and part returned by Bilibili,
resolves fresh media and confirms the seek before resuming playback.

The normal client owns one preferences worker across account changes. It
coalesces updates and drains the last snapshot on close. Missing or invalid
preferences use defaults. During a slow read, explicit choices (even startup
defaults) override the corresponding saved settings, including on close.
After history observes an end, the session can replay or advance a part.
For the final part, the UI pump reuses the visit's related read and navigation
guards during a cancellable three-second delay. Opening a player popup or
having one open at EOF cancels the transition. No timer owns navigation.

The danmaku loader keeps bounded current and adjacent segments. The
[schedule](../internal/danmaku/timeline.go) prefers empty lanes. Same-direction
scrolling comments can share a lane if they maintain eight logical pixels of
clearance at entry and exit. Their relative motion is linear. Fixed comments
and opposite directions require separate lanes. The schedule budgets one em
per rune and caps the total at 16 simultaneous comments. The renderer checks
actual glyph widths for active entries, retaining only the width of a rejected
layout. It clips text to the fitted video and retires the previous generation
on a part or quality change.

## Desktop design system

The application wires `cmd/my-bilibili → desktop → pages → components →
design/basic → design/internal/foundation`. Both pages and the shell may
compose Basic controls directly. Go's `internal` boundary keeps Foundation
private to the design system.

- `cmd/my-bilibili` owns the window, account scopes, controllers, image
  presenter and media workers. `desktop.Client` owns route changes, return
  bookmarks, shortcuts and search input on the UI thread.
- `pages/browse` holds separate feed, library and creator space state with a
  shared grid. The library includes Bilibili history. A creator visit retains
  its submission bookmark across playback.
  The account scope cancels hidden reads but owns an admitted follow change
  through reconciliation; a manual recheck never repeats the write.
  `pages/catalog` and `pages/account` own the search and sign-in views.
  Pages coordinate through callbacks to
  the shell. They never import each other or start requests while painting.
- `pages/player` owns the mounted controls, menus and related video rail.
  Detaching cancels captured input and delayed clicks and exits fullscreen.
  A temporary pane can then return to the same session. When a visit ends,
  `clientCore` closes the danmaku overlay, loader and session, cancels the
  visit and waits for its workers and panel operations before reclaiming resources.
  The visit's `catalog.Discussion` retains both comment pages and expanded
  threads. The UI pump runs one comment request at a time, cancels superseded
  reads on sort changes and never automatically retries a write. Hiding the
  panel defers new reads, not queued writes or completion handling.
  The standalone preview supplies its own tick loop. The embedded player
  receives updates from the client pump.
- `components` combines video cards, creator actions, navigation and feedback
  from supplied data and callbacks. `format` holds pure display rules.

Pages and shared compositions in `internal/desktop` create visual controls
through `design/basic`. Choose roles for text, actions and surfaces. Pass
available width, alignment, labels, stable keys, state bindings and callbacks.
Keep filtering, request lifetime, navigation, retries and dismissal policy
with the owner of the operation. In particular, changing language changes
the label, independently of the type of input or its appearance.

`design/internal/foundation` owns the theme, type scale, interaction timing
and material fallbacks. Use native glass for window chrome when supported,
in-frame glass over video and an opaque reading surface when transparency
is reduced or contrast increased. The menu host supplies its own backdrop.
Ordinary content uses the window background. Shared controls retain MyGo's
focus, keyboard and accessibility semantics. The application can still use
MyGo signals, effects, layout constraints, scrolling, recycled lists and window
management directly. Video composition, danmaku shaping and image resources
stay with their existing owners. Neither design package imports business code.
The [boundary test](../internal/desktop/design/boundary_test.go) scans all
production Go files, including platform and build-tag variants. It allows
timed text styling in the danmaku renderer and offscreen automation buttons
and observation text in the two E2E driver files.

## Window and playback updates

Ordinary launches use MyGo's single-instance lock. A second launch restores
the existing window. The client does not read or write device watch history.
History opens the cloud library; guests see its sign-in prompt. Progress on
library cards and the initial playback position come from the same server row.

The normal client mounts a retained mygo view once. The [client pump](../cmd/my-bilibili/client_pump.go)
dispatches one acknowledged UI-thread update at a time. It normally runs every
40 ms. After the first update for an accepted video open, it schedules up to
three updates about 16.7 ms apart to show ready details and playback state.
Idle browsing immediately restores the 500 ms interval. Navigation,
scrolling and new requests can wake it early. The [performance checks](performance.md)
exercise the same pump with offline fixtures.
The [window controller](../cmd/my-bilibili/client_runtime.go) samples visible
covers, advances the core, synchronizes the mounted views and publishes their
state through signals. Navigation and input can refresh a view before the next
tick. Painting the window does not advance the session or start network work.
The standalone fixture player owns its own timer instead of using this pump.

Picture-in-picture moves the current visit's render target, not the engine.
The main window still pumps playback, history and timed comments while it
shows the browsing route. The floating window mounts its own controls and
receives presentation updates in its MyGo context. The client waits for
native fullscreen exit before opening it. A per-window token guards queued
callbacks even across repeated transfers of one visit. Returning destroys
only the panel; closing it ends the visit without navigating the browser.
New video admission, scope retirement and application close invalidate the
panel. Automatic part changes stay in the panel, but a related video cannot
take over the browsing window at EOF.

An [account scope](../cmd/my-bilibili/client_scope.go) owns the browser,
recommendation feed, [library](../cmd/my-bilibili/client_library.go) and
[cover worker](../cmd/my-bilibili/client_cover.go).
The [client core](../cmd/my-bilibili/client_core.go) checks the scope before
processing results. A [queued video](../cmd/my-bilibili/client_video.go) waits
for the previous session worker. Images, retired panel reads and danmaku
drain independently. The scope joins those workers at shutdown. Each tick advances the
active session before updating [danmaku](../cmd/my-bilibili/client_danmaku.go)
and [cloud history](../cmd/my-bilibili/client_cloud_history.go).

The normal signed-in client sends confirmed progress through one
[history worker](../cmd/my-bilibili/client_cloud_history.go) per account scope.
User seeks require a position sample after the matching native command reply,
within target tolerance. Playing samples are
reported every 15 seconds when progress changes. Pause, confirmed user seeks,
EOF and leaving a part or video flush the last sample. The queue retains the
latest sample per visit for up to four pending visits. Sign-out cancels the
worker; app close allows one second for a final drain before revoking the
scope. Reports are best effort, never persisted for retry. Opening history
from a playing video waits for both native pause confirmation and the
controller's paused position sample. The history page waits for queued reports
before offering resume and refreshes the server rows after a successful report.
While browsing history alongside the floating player, a report preserves
visible rows and scroll position but retires their pagination cursor until
refresh or re-entry, even if the panel closes. Selecting the playing video
returns to the same session.
Guest, fixture and read-only verification clients do not enable reporting.

The [home feed](../cmd/my-bilibili/client_feed.go) admits a signed-in request
only when the verified account and service scope share the same session epoch.
The feed can reuse the verified profile's signing data within that session.
The desktop retries a transient restore failure once within the same deadline
and offers a manual retry on the home screen. A confirmed guest uses
an anonymous identity held in memory. Pending account changes hide the batch.
The visible feed checks local expiry on updates, return and input, even when
it can reuse a completed batch. A hidden feed leaves playback and search alone.
Session expiry retires the matching scope and clears its cards and covers.
The library reads followed videos, cloud history, watch later and created
favorite folders for the current signed-in account. Changing sections cancels
the outstanding read. The UI waits for that worker to finish before starting
another and discards canceled results. The current account retains one accepted
page and scroll position per section. Returning after two minutes revalidates
the page in place. Changes invalidate the affected list, including changes
whose server receipt was lost.

History search uses page numbers instead of the unfiltered cursor. Folder
search and sorting travel with each continuation. The history switch is a
separate signed-in read: an unknown value disables toggling, not browsing.
The [library worker](../cmd/my-bilibili/client_library.go) checks edits
against the displayed snapshot. Submitted edits outlive tab changes, but
sign-out or close cancels and joins them. The adapter rechecks folder IDs
against the account's created folders before writing. The first folder,
default and unknown attributes are not eligible for deletion. Cleanup,
folder deletion and history deletion require confirmation. Only reads can
be retried; Watch Later cleanup checks for delayed propagation before
reloading the list. The fixed read-only verifier never invokes these edits.

The [save dialog](../internal/desktop/saved.go) reads folder membership on open.
Watch later can reuse a complete index for 20 seconds. The adapter invalidates
it before and after writing. A scope can reuse up to 32 validated detail records
for two minutes. Every playback still resolves a fresh media input.
The [account scope](../cmd/my-bilibili/client_saved.go) accepts one explicit
change at a time for the displayed video and destination. The adapter sends
one request and confirms the result with a fresh read. After an uncertain
outcome, the user can check membership again. The read-only verifier omits
the feed, library and save actions.

The [cover adapter](../internal/adapters/bilibili/catalog/cover.go) upgrades
public Bilibili archive URLs to HTTPS and requests 320 × 180 thumbnails for
those validated archive objects. It requests 96 × 96 avatars for visible
creators and commenters using public face URLs. Six workers prioritize visible
cards and share duplicate downloads. The UI retains up to 128 covers and 512
avatars per scope. The normal client stores validated public CDN thumbnails
in the user cache with separate limits of 500 MiB and seven days for covers,
100 MiB and 30 days for avatars. All image requests omit credentials.
It checks the 2 MiB response limit after decompression, then checks dimensions
before decoding. Each side is at most 4096 pixels and the image can contain up
to 4096 × 2160 pixels. The worker scales covers to fit 320 × 180.

The [navigation ID](../internal/desktop/client_navigation.go) pairs the scope
revision with a visit sequence. A video session also checks the playback
generation when replacing its engine. These checks distinguish a new account,
a new visit to the same video and a quality change within a visit. Back restores
the originating list's focus and scroll position only in the same scope.

When leaving a video the desktop client signals the native worker and returns
control to the UI. A single cancelable slot serializes native creation and
destruction. The UI releases presentation buffers after their workers finish,
and the client joins all retiring owners before closing the window.

The [mpv control thread](../internal/adapters/mpv/engine.go) requests automatic
hardware decoding and reads the aspect-corrected display size. Both renderers
fit frames to a 1920-pixel long edge and a 1920 × 1080 pixel budget, starting
at 640 × 360 until dimensions arrive. The picture and danmaku share the display
aspect ratio, including portrait video and non-square pixels. The selected
quality supplies the initial aspect ratio. Sampled playback positions govern
danmaku admission and observed layout. The overlay owns one [presentation clock](../internal/desktop/danmaku/motion.go)
bounded by the latest confirmed media time. Each display frame derives the
scrolling positions from that clock and the comments' start times and lifetimes.
At 1× danmaku speed, scrolling comments cross in 16 seconds and fixed comments
stay for 4 seconds. The loader retains the previous segment for 32 seconds
after a segment boundary so a 0.5× scroll can finish.
An outgoing layout can survive a sample boundary until the clock reaches its
end. A stall stops motion within 150 ms. Pause and discontinuities reset the
clock to the confirmed position.

On Apple silicon, the [render worker](../internal/adapters/mpv/render.go) owns
libmpv's [OpenGL context](../internal/adapters/mpv/gl_darwin_arm64.go) on one
OS thread. It renders into a pool of up to six IOSurfaces, waits for the GPU
to finish writing and presents a retained surface to MyGo's Metal renderer.
It reuses a surface only after MyGo releases it for writing. During playback,
the [visible view](../internal/adapters/mpv/presentation.go) requests 60 Hz
updates and signals the worker to prepare the next frame after each paint.
When paint signals stop, the worker resumes polling at 60 Hz while playing
and 30 Hz otherwise.

If GPU setup fails, the worker opens the [software renderer](../internal/adapters/mpv/frame.go).
On a render error or a full second without a free surface, the control thread
[switches renderers](../internal/adapters/mpv/fallback.go) in the same session.
It disables video, joins the old worker, starts software rendering and restores
the selected video track. Recovery requires a new frame and valid tracks within
three seconds. The UI keeps the last GPU picture until it can acquire the first
software frame. Later frames update a retained bitmap. The [mounted view](../internal/adapters/mpv/surface.go)
retries busy buffers without blocking the UI and detaches its wake-up handler
on unmount.

## Async contract requirements

Specify cancellation, timeout, state transitions, goroutine ownership, callback
thread affinity, late-result handling, and resource disposal. For example,
opening video B must prevent a late result for video A from replacing B.
Go interface signatures alone do not describe this behavior.

## Test seams

Keep network access, playback, persistence, and time controllable in tests.
Default tests must not need a real account or live network access. A headless
use-case adapter and UI automation belong to the first product slice, not to
an imaginary testing layer that has no executable behavior.

## Delivery control plane

Separate the product from development tooling. The initial Go `dev` command
records evidence and runs deterministic checks. `internal/orchestrator` adds
the scoped [Phase 2 controller](../specs/0032-go-dag-orchestrator/spec.md):
`dev orchestrate plan` computes deterministic earliest execution waves with
disjoint write scopes, `packet` renders bounded assignments with exact input
hashes and resolved commit SHAs, and `run` executes those waves in isolated
detached Git worktrees. It has no dependency on product business packages.

The controller verifies write scope with `internal/spec`, runs canonical
`internal/check.Run`, persists state for resume, and enforces cumulative R4
repair/failure/review budgets through Schema v2 `internal/runlog`. Git admin
mutations and state writes are serialized; a failed wave integration rolls
back to its baseline. Task `checks` strings remain declarative and are never
executed as shell commands. Worker adapters use direct argv subprocesses.

After integration, the controller either writes an independent review handoff
packet or dispatches a distinct reviewer command in a fresh worktree and
verifies that the candidate stayed unchanged. Worktrees provide isolation,
not a security sandbox; custom commands must honor their assigned role.
`awaiting-independent-review` and `reviewed` both leave the run open. Neither
status grants technical acceptance, human policy approval, or merge authority.
The Go controller implements no push, PR creation, branch merge, or
self-approval. Controller outputs remain evidence for independent review and
the applicable merge decision.

`internal/rsi` adds validated Schema v1/v2 metrics, non-authoritative R8
reflection, and the frozen [evals/suite.json](../evals/suite.json) offline suite
under the [Phase 3 contract](../specs/0033-rsi-metrics-reflect-evals/spec.md).
`dev metrics`, `dev reflect` and `dev eval` expose these development capabilities
with zero product-package coupling. Eval harnesses call existing checks and
isolated Go/Git fixtures without live LLM/network calls or recursive test runs.

The fail-closed TCB guard classifies the canonical trusted paths in
`internal/rsi/tcb.go`. The comparator validates
reports, rejects suite drift, regressions and dirty sources, and treats empty
or unknown scope as requiring human policy approval. The CLI binds `--base` to
the validated baseline's source commit and always evaluates the live checkout.
Eval eligibility never permits autonomous promotion. Scheme B takes effect
only upon separate human policy approval and merge of the Phase 3 PR; all TCB
PRs always retain explicit separate human policy approval and merge decision.

`cmd/dev check` is the mandatory repository validation gate, and CI uses
`cmd/dev run` to record execution evidence rather than as a validation gate.
`dev orchestrate`, `dev metrics`, `dev reflect`, and `dev eval` are optional
control-plane tools; ordinary `pstack` sessions do not automatically emit
`specs/<id>/tasks.json`, `runlog` events, or R4 convergence budgets.

## Decisions

- [ADR 0007: target host policy](adr/0007-target-host-policy.md): all valid HTTPS
  hosts/ports are allowed; version-2 descriptors carry no origins and share URL
  syntax validation with the refresh helper.

- `docs/adr/0001-foundation-and-evidence.md`
- `docs/adr/0002-go-ui-and-playback-boundary.md`
- `docs/adr/0003-ascii-task-scopes.md` (adopted by the owner on 2026-11-10;
  M0 was separately accepted on the same date)
- [ADR 0005: platform priority](adr/0005-platform-priority.md): macOS is required;
  Windows is P2 / nice-to-have and does not block M1, M2 or P0.
- [ADR 0006: M1 measurement scope](adr/0006-m1-measurement-scope.md): calibrated
  physical sync/rate measurements were never performed and are not required
  for M1 or scheduled as a mandatory later check.
- [ADR0004: provisional mygo playback](adr/0004-provisional-mygo-playback.md)
  (historical temporary use, superseded by ADR 0008); [legacy playback issues](known-issues/playback.md)
- [ADR 0008: default libmpv](adr/0008-default-libmpv.md): owner-selected default
  backend with mygo UI retained; M1 accepted on 2026-11-13.
