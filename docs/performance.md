# Desktop performance acceptance

Use the offline fixture for repeatable comparisons. Record the source revision,
local changes, OS build, CPU, RAM, Go version, window size and sample count.
Compare on the same host with the same power mode. Run without `-race` or a
profiler for timing. Run the [race and platform checks](testing.md#local-checks)
separately for correctness.

## Run the checks

From the repository root with the [pinned tools](testing.md#prerequisites)
and dependencies already cached, run these commands in sequence.

```sh
export GOTOOLCHAIN=local GOWORK=off GOPROXY=off
go test -tags=e2e -run='^$' -bench='^BenchmarkPerf(Browse|Library)' -benchtime=20x ./cmd/my-bilibili
go test -run='^$' -bench='^BenchmarkPerf' -benchmem -benchtime=1000x -count=5 -p=1 ./cmd/my-bilibili ./internal/desktop/pages/catalog
go test -race -tags=e2e -count=1 ./cmd/my-bilibili ./internal/account ./internal/history ./internal/adapters/localhistory ./internal/adapters/bilibili/catalog ./internal/adapters/mpv
```

For a quick diagnostic, use `-benchtime=1x` on the first command. Use 20 fresh
client instances per scenario for acceptance. The benchmark reports nearest-rank
p50 and p95 in milliseconds (samples 10 and 19 after sorting), worst request or
missing-image counts (`-max`) and the sum of incorrect route selections
(`-total`). Use the named metrics. The default `ns/op` for the client includes
startup, queue drain, navigation and teardown. Compare the median `B/op` and
`allocs/op` of the five 1,000-iteration allocation runs. Report all failures
and rerun the entire scenario after a fix. The benchmarks report performance
budgets for review. A green test exit alone establishes fixture completion.

The [client benchmark](../cmd/my-bilibili/client_perf_e2e_test.go) uses a
signed-in synthetic account, fixed recommendation rows, the client update pump,
MyGo's in-process tester, isolated memory stores and a fake playback engine.
The injected transport serves synthetic responses only. It counts requests
before any delay. Each client starts cold with disk caching disabled. A frame
means a tester frame with the expected mounted image or text labels. Native
presentation, real service latencies and libmpv teardown need separate checks.

## P0 budgets

| Issue | Action and measurement boundary | Pass condition |
| --- | --- | --- |
| P0-01 Resume | Open video 01 at 3 s from both Watch Later and Bilibili history, play to 19 s, return and reopen. Check the badge, selected part, accepted player position and local record. | Zero stale resumes or overwritten records. The original remote record stays at 3 s. Check newer remote timestamps, explicit part selection and replay separately. |
| P0-02 Delayed history | Hold local history with a previous 19 s record until playback reaches 2 s. Release the read, close and inspect the store. Repeat through lock recovery. | Zero regressions to 2 s and zero forced jumps during playback. |
| P0-03 Warm Back | `Back` starts at the click on 返回 after the first video is playing and its author avatar is present. Stop on the first complete home frame at 1120 × 760. Count image requests through the next idle update. | `back-p95-ms` ≤ 100, `back-requests-max` = 0. Reopen a fresh store on the same temporary cache directory and require zero downloads for fresh public thumbnails. |
| P0-04 Cold images | `Images100ms` adds 100 ms per image request. From the first frame showing the first title to 9 covers, 9 creator avatars and 1 account avatar at 1120 × 760. `LargeWindow` checks 12 + 12 + 1 at 1440 × 1024 after the queue drains. | `images-p95-ms` ≤ 800, `duplicates-max` = 0 and `missing-max` = 0. Total downloads include nearby prefetch. The account shares a portrait with creator 02. |
| P0-05 Open | `Back` also times the first card click up to the first loading indicator or video title. Separately hold the outgoing image or related read until the next detail request starts. | `feedback-p95-ms` ≤ 100. The new detail request starts before releasing the old read. Late results cannot replace it. |
| P0-06 Restore account | Count verification requests through first home load. Fail the first verification transiently, then simulate persistent failure and expiry in separate runs. | `startup-nav-max` = 1 on success. Recover from one transient failure. Offer direct retry after exhaustion. Show zero private rows before verification or after expiry. |
| P0-07 Library | Select 周末片单, then page 2 of 稍后再看. Time each tab click until its first rows reappear. Check the folder and page independently of elapsed time. | `favorites-p95-ms` and `later-p95-ms` ≤ 100, `wrong-routes-total` and `switch-reads-max` = 0. Confirm scroll and focus after playback. Invalidate edited or retired lists. |
| P0-08 Read recovery | Inject one HTTP 503 each for [recommendations, search and comments](../internal/adapters/bilibili/catalog/read_perf_test.go). Check the [image retry budget](../internal/adapters/bilibili/catalog/image_cache_test.go) separately. Repeat with sustained failure, cancellation and restrictions. | Recover on the second attempt within the original deadline. At most one automatic retry per transient read, zero retries for canceled or restricted reads, zero repeated writes. |

## P1 budgets

| Issue | Measurement | Pass condition |
| --- | --- | --- |
| P1-01 Idle | Native synthetic home, no playback or input, all images loaded. Use the process protocol below. | Median CPU ≤ 1% of one core. Recheck input after idle against P0-05. |
| P1-02 Search | [SortedSearch](../internal/desktop/pages/catalog/view_perf_test.go) opens 1,000 results, sorts by view count, then measures one `AcceptsInput` and `Refresh` pair without changed rows. | Median 0 B/op and 0 allocs/op. Pagination, sorting and filters must still update. |
| P1-03 History | [HistoryStatus](../cmd/my-bilibili/client_history_perf_test.go) loads 500 records and reads the production window status once per operation. | Median 0 B/op and 0 allocs/op. Edits and new progress must remain visible. |
| P1-04 Favorites | `Library` counts API requests from the first 收藏 menu click through the populated folder choices and dismissal. | `favorite-menu-reads-max` ≤ 2. A confirmed change updates the affected folder. |
| P1-05 Watch later | Open the 稍后再看 menu for that same item, then immediately reopen it. | `later-menu-reads-max` ≤ 1, `later-reopen-reads-max` = 0. An incomplete list cannot establish absence. Check fresh membership after writes. |
| P1-06 Details | `Back` opens the same video twice within one account and the metadata lifetime. | `detail-reads-max` = 1 and exactly two media resolutions. Expiry and account changes require fresh metadata. |
| P1-07 History artwork | Play a video with public artwork, close, restore local history into a new scope and inspect the row. Include older records with missing optional metadata. | Restore title, creator and eligible artwork without a detail request. Old records retain part and time. |
| P1-08 Player exit | Hold the first native loader, retire it, cancel eight queued replacements, then release the first and close. Repeat native Back during playback. | One native owner during the hold. Zero remaining cores, renderers and workers after shutdown. Back must respond while retirement is pending. |

## Native checks

Build the [macOS fixture](testing.md#native-macos-client-checks) and use the
background `recommendations-signed-in` scene at 1120 × 760. After the feed is
ready, confirm zero active image requests and at least nine retained covers.
Wait 10 seconds. Sample cumulative process CPU time (`ps -p PID -o time=`) and
monotonic elapsed time at the start and every 60 seconds for three consecutive
windows. Compute `100 × delta CPU seconds / delta elapsed seconds` per window.
Keep the window open without input, screenshots or RPC polling during each
interval. Check that image and API counts stayed constant. Record all three
results, their median and the observation mode. Repeat with a fresh process
if the machine sleeps or the test scene changes.

For a comparison across versions with different automation observers, apply
the same temporary Go overlay to both builds. In `syntheticClient.render`
in `cmd/my-bilibili/client_e2e.go`, replace the periodic observation label
with a button that publishes `clientObservation()` as JSON only on press.
Keep the real client pump, UI and controls. Request one snapshot before
settling and another after the last interval. Record this diagnostic separately
from the standard fixture and release builds.

Use `client`, `recommendations`, `recommendations-signed-in` and `full`
background smoke stages for actual playback, restored focus, covers and cleanup.
Record native first-paint timing separately from the headless timings. Live
guest and signed-in runs each need their own approval. Check service latency,
account switching and real multi-part progress separately when authorized.
Keep credentials, private media and signed URLs out of measurements.

## Reference measurements

Measured on December 20, 2026 on Apple M5 (10 cores, 32 GiB), macOS 27.3
build 26C62, Go 1.27.3 darwin/arm64, MyGo beta.13. The baseline uses the
product tree at `c4f1e7f` with the three new benchmark files copied in. The
candidate is the local performance change set. These values describe the
offline scenarios above. Repeat the checks when comparing another build.

| Metric | Baseline | Candidate |
| --- | ---: | ---: |
| Cold images with 100 ms delay, p50 / p95 | 2,276 / 2,278 ms | 405.0 / 407.9 ms |
| Cold image requests / duplicates, max | 19 / 1 | 21 / 0 |
| Missing images in the large window, max | 1 | 0 |
| Warm Back, p50 / p95 | 800.0 / 800.5 ms | 3.10 / 3.58 ms |
| Image requests after Back, max | 19 | 0 |
| Click to loading feedback, p50 / p95 | 0.98 / 2.03 ms | 1.46 / 2.03 ms |
| Verification requests on startup, max | 2 | 1 |
| Detail requests over two opens, max | 2 | 1 |
| Favorite menu / Watch Later menu / immediate Watch Later reopen, max | 3 / 2 / 2 | 2 / 1 / 0 |
| API reads across two library switches, max | 4 | 0 |
| Incorrect library destinations | 40 of 40 | 0 of 40 |
| Favorites / Watch Later return, p95 | 38.17 / 42.23 ms to wrong rows | 1.41 / 0.86 ms |
| Stable sorted search, median bytes / allocations per operation | 368,641 / 3 | 0 / 0 |
| Window status with 500 records, median bytes / allocations per operation | 57,344 / 1 | 0 / 0 |

The initial grid has 18 distinct visible image paths. The candidate also
prefetched three covers for the next row. The initial image timing ends at
the first complete visible set. The request count includes the extra row.

The native idle diagnostic used the on-demand observer above on an intermediate
candidate before the final player retirement changes. Each row covers one
process. Request counts were identical at the start and end of each run.

| Build | CPU per 60 s interval | Median | Image / API requests |
| --- | --- | ---: | ---: |
| Baseline | 1.333%, 1.366%, 0.850% | 1.333% | 19 / 3 |
| Candidate | 0.100%, 0.150%, 0.117% | 0.117% | 21 / 2 |

The final native E2E fixture also ran with the standard observer on the client
pump. Three 60-second intervals used 0.067%, 0.100% and 0.117% CPU, with a
median of 0.100%. The 21 image and two API requests stayed constant throughout
the idle period. After opening a video, the counters reached 22 and seven.
Returning to the home grid kept both counters at those values.
