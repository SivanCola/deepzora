# CI and release execution

[中文](CI_PERFORMANCE.zh-CN.md)

## Pull requests and main pushes

`ci.yml` uses one required result, **CI Gate**. It runs for every supported PR
and main push, even when an upstream job fails. `scripts/ci-paths.mjs` reads
the merge-base diff for a PR and `before..sha` for a push. Both sides of a
rename count. Mixed changes combine their checks. Unknown paths, an unavailable
diff or a manual dispatch select full validation. A failed detector, invalid
plan, missing result, cancellation or unexpected skip blocks merging.

| Change | Selected verification |
| --- | --- |
| Ordinary documentation | Markdown content and local links, including incoming links to removed files |
| Website | Bilingual build, R2 download inventory, deployment and mirror contracts |
| Renderer component or CSS | Frontend lint, TypeScript, build, unit tests and Chromium regressions |
| Electron, host bridge, packaging or workspace toolchain | Frontend, Electron, packaging, native three-OS Desktop tests and lint |
| Shared Go code | Root tests on three platforms, race checks, contracts, lint and affected Desktop checks |
| Release control | Workflow, release and signing contracts, plus any affected product checks |
| Reviewed release catalog pushed to main | Complete validation on the exact candidate SHA |

Shipped documentation listed by `docs/embed.go` is application input.
`website/release.mjs` also owns release contracts. Supabase keeps its dedicated
workflow. The selected CodeQL languages are Go, JavaScript/TypeScript and
Actions as applicable. The weekly schedule still covers all three.

The reusable `ci-checks.yml` only expands for application or contract work.
Its job results feed the gate along with website and CodeQL outcomes. Timing
collection is optional and only runs after application or contract jobs.
See the [CI baseline](../docs/CI_BASELINE.md) for coverage and the
[release handbook](../docs/RELEASE_HANDBOOK.md) for full qualification.

Windows native Go jobs set `TEMP` and `TMP` to an isolated directory under
`RUNNER_TEMP`. This uses the hosted runner's workspace volume rather than its
system-profile temporary volume, reducing synchronous test-file I/O. The same
setup applies to root/desktop jobs, and full main runs.
It does not change filesystem format, antivirus configuration, cache ownership,
test selection, or timeout budgets. Logs retain the old and selected paths.

Windows root validation executes the dynamically discovered `go list ./...`
inventory on one runner for PRs, main and manual CI. Every
package with production files is built; all packages, including test-only
packages, are fully tested with the original 15-minute package timeout and
`-count=1`, which disables test-result caching while preserving compilation caches.
Windows desktop also uses `-count=1`; Linux/macOS test flags stay unchanged.
Native diagnostics found minutes of result-cache input processing after successful
test output. Disabling it also executes previously cached tests, so do not add all
removed post-test waits together and present that as wall-clock improvement.
The Windows root runner runs at most two Go packages concurrently (`-p=2`), so
filesystem-heavy packages do not compete with as many process/network fixtures.
The complete `internal/cli` package runs alone first, followed by the complete
`internal/control` package, preventing bounded shell and durable-turn checks from
overlapping agent/session writers. All batches share the same deadline.
Both PowerShell runtimes are checked before the root suite, each retaining its
two-minute limit and executing uncached tests. `scripts/ci-windows-root.mjs`
fails unless every discovered package reports pass or skip. CI Gate requires
the planned `windows-root` result and rejects unexpected skips.
The job limit remains 35 minutes; build/test share a 30-minute executor budget.
PRs only restore existing caches, while main has one writer. Linux/macOS root
jobs start independently. Raw JSON, package timings and reports last 14 days.
Before parallel Go package execution, Windows records the selected SSH paths
and initializes the real client with `ssh -V`, under the same 15-second limit
as config resolution. Startup failures stop the job; no retry or parser fallback
is added. The tests still resolve their fresh config files through real SSH.
The same setup selects the installed Git Bash ahead of the WSL launcher and
requires its existing three-second startup probe to pass. The checkpoint grader
fails CI when Bash is unavailable or broken; only local runs may skip it.
The `race` job checks root concurrency owners, and `desktop-go` checks focused
desktop lifecycle races on macOS before merge.

The full Windows desktop suite has a 35-minute test-process deadline and a
65-minute job budget for cold compilation, lint and cache work. A 25-minute
suite deadline has expired while an ordinary test had run for only three seconds;
this budget covers the complete suite without skipping tests. Linux and macOS
retain their 15-minute test-process deadlines and 35-minute job budgets.

PRs and main pushes requiring native validation, plus manual CI, execute the complete desktop
suite once on each platform, including all other desktop packages, and lint.
`go test` compiles every package, including those without tests, and the
golangci-lint step runs govet natively, so no separate vet or build step repeats them. CI Gate requires every planned job to succeed.
Pure UI changes skip native Go validation on both events.

After moving temporary files to runner storage, the [three warm-cache pairs](https://github.com/SivanCola/deepzora/actions/runs/38777142608)
passed all coverage checks, but sharding reduced median test time by only 34.2%
(6m14s to 4m06s) while increasing complete desktop runner minutes by 56.0%.
Desktop PR sharding is therefore rolled back to whole-suite execution; routing
and frontend parallelism remain. The unused shard runners and the benchmark
workflows that drove them have since been removed. The current critical path
must be determined from each complete run rather than assumed from this sample.

Re-enabling desktop PR sharding requires new tooling whose results meet the 35%
test-time reduction target with no more than 25% additional compile/test/cleanup
time; use Actions job timings separately to evaluate total runner cost and queue effects.

`desktop-frontend` builds `electron/stable` once on Linux. Native changes also
regenerate the desktop host contract and fail on drift. `desktop-tests` runs
frontend unit tests, adding Electron and packaging tests for native changes.
`desktop-browser` consumes the build
and verifies its SHA, run, producer attempt, inputs, toolchain and byte hashes
before Chromium checks. Artifacts last seven days; expired artifacts require
rerunning the producer. The Go service does not embed the frontend and starts
independently without downloading it. Release artifact verification is unchanged.

The `lint` job checks formatting, repository standards and root Go platform tags.
CI Gate verifies the versioned plan. Motion unit tests run once. The browser
job retains approval, transcript and Team regressions in Chromium.
The transcript harness builds its own entrypoint separately. Installer packaging,
signed-package startup and native acceptance belong to the release workflows.
Memory screening is a separate manual workflow.

`node desktop/frontend/scripts/run-ci-tests.mjs --list` prints the unit test
plan. It expands the existing dedicated scripts and lifecycle hooks, discovers
new tests, and schedules each TypeScript suite once with its original loader.
Unsupported script syntax and conflicting explicit invocations fail closed.
CI runs two isolated processes at a time; the history performance benchmark
runs alone after them. Local dedicated `pnpm test:*` commands remain available.

## Timing reports

Partial reruns distinguish wall time since workflow creation, current-attempt
execution and cumulative runner cost across attempts. Reused job results do not
count as new execution or acquire a synthetic zero queue time; cumulative costs
deduplicate the job name, runner and execution timestamps because GitHub gives
copied results new job IDs. Historical jobs are archived alongside the latest results.

The manual memory workflow summary reports stage execution without queue time,
workflow wall time, recorded job queue time and the sum of runner execution.
Application CI uploads raw run/jobs metadata, desktop logs and timing reports for
14 days. Collection failure does not override test results. Missing queue data
is unknown, not zero; known dependency waiting is separated from queue time.
Go JSON logs report top-level tests separately from subtests to avoid double counting.

Run `node scripts/ci-collect.mjs --repository SivanCola/deepzora --run RUN_ID --output /tmp/ci-evidence`
to collect an existing run. `scripts/ci-timings.mjs` also accepts exported run/jobs
JSON. Dispatch `ci.yml` three times on an unchanged candidate branch for full
validation with read-only caches; dispatches have independent concurrency groups.
Record the exact SHA, event, attempt, runner image and cache restores for each
sample. Compare medians and ranges, separating cold caches and infrastructure
failures; never attribute improvements already present on the baseline to a new change.

## Memory screening

Protocol v4 records the selected screening profile in every manifest, shard and
aggregate. The manually dispatched App memory workflow uses `full`: three
independent processes each complete 128 full, 128 windowed, 128 safety and 512
mixed round trips. Local `short` screening remains available: one process
completes 32 full, 32 windowed, 32 safety and 128 mixed round trips. Ordinary
pull requests and main pushes do not automatically run memory screening.

Both profiles keep the same evidence requirements: exact checkpoints, five heap
snapshots per process, GC, frame settling, source/build identity and screening
thresholds. Aggregation rejects missing shards and profile or protocol mismatches.
Only the explicit mock memory-soak URL removes the fixture's artificial
1.5-second hydration latency. Hydration still crosses an asynchronous timer
task. Default browser and native geometry fixtures retain the delayed path.

The pointer rests outside topic rows and the warmed baseline follows a complete
round trip after layout switching, avoiding samples of temporary menu state.
Reports declare the profile and protocol, and aggregation rejects older protocols.
`timings.json` records host-side counts, total time and maximum time for
navigation, frame settling, GC and heap capture/analysis. Aggregate results label
their `screeningLevel`, so a passing short PR screen cannot be mistaken for full
qualification. A green gate still does not prove offline heap-retainer attribution.

## Signed release artifacts

The successful candidate signing preflight hands its full native matrix to the
desktop publisher. The publisher revalidates authorization, candidate identity,
signing contract and cache/docs guards, then verifies and publishes the same
signed bytes without rebuilding or signing them again. After the Desktop release passes
public checks, the workflow mirrors the files to R2 and verifies both website languages.

Each platform bundle binds file sizes and SHA-256 hashes to candidate/control
SHAs, version, tag, channel, signing fingerprint, run, invocation and producer
attempt. Missing/extra platforms, conflicting identities, symlinks, duplicate
filenames or modified bytes stop publication. These transport hashes supplement
the existing Authenticode/minisign checks; they are not signature verification.

A failed-job retry may reuse earlier successful platforms from the same run
and invocation. A rebuilt platform replaces only its own fully verified bundle.
New workflow runs prepare a new artifact set. Standalone recovery still builds
and validates its own full matrix. pnpm dependencies are cached by lockfile;
signed release artifacts are transported as artifacts, never dependency caches.
