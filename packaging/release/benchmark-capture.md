# Release benchmark capture

The Go collector uses the V1 workload, including the previous release's byte-for-byte manifest. Run it from the repository root. The fixed runner is an Apple Silicon Mac with macOS 15. The benchmark uses only temporary state, a loopback HTTP server and private Unix sockets.

## Smoke test

```sh
mkdir -p target
go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w -buildid=' -o target/ratash ./cmd/ratash
go run ./scripts/benchmark smoke target/ratash
```

The smoke test exercises 100 Profiles, 10,000 Active Nodes, 20,000 Local Rules, the 32-worker Delay Probe limit, a persisted Rule Mutation, all status streams and the Core Log tail. It observes the idle and streaming phases for two seconds each. It skips privileged wakeup measurement. Smoke runs cannot produce approval evidence.

Use `go run ./scripts/benchmark generate /path/to/new-directory` to inspect the four deterministic workload files and their manifest. The generator writes 30 minutes of traffic and Core Log input. The benchmark verifies the manifest and all artifacts before each full collection.

## Fixed-runner capture

Start with a clean Git checkout and a new output directory outside the repository.

```sh
scripts/capture-release-benchmarks-macos.sh "$RUNNER_TEMP/ratash-release-benchmark"
```

The script builds the release CLI and the separate benchmark executable, runs two warm-ups, collects ten full samples and writes `benchmark-report-v1.json`. Each sample records 21 measurements and five RSS curves. Collection binds them to the source tree, Go compiler, module checksums, collector sources, executable digests, resource probe, workload and hardware. The dedicated runner needs the existing restricted permission to run the exact Apple `powermetrics` command in `scripts/macos-release-resource-probe.sh`.

- The release CLI supplies executable size, cold start and all user operations through production IPC.
- The benchmark starts the production Supervisor and scheduler with an injected CoreRuntime. A separate unprivileged service fixture verifies the canonical configuration and tracks Core Instance Generations. The privileged service metrics describe this fixture. They exclude installed-service authorization, the guardian, real Mihomo execution and TUN.
- The Core fixture serves the pinned API on a private Unix socket. It uses a five-millisecond synthetic probe delay, publishes traffic, logs and connection snapshots, and records the first probe pass and peak concurrency. Probe memory measures sampled Supervisor RSS during this pass.
- The observer subscribes through the production status client. Startup ends at the first decoded snapshot. The observer and streaming Supervisor are measured concurrently for 30 minutes. The background idle phase runs for 60 seconds before adding the first Profile. Desktop rendering has a [separate benchmark](../../mygo/BENCHMARK.md).
- Interrupting capture cancels the active collector. Worker lifetimes are tied to the parent's input pipe, and shutdown waits for the spawned processes.

## Approval

`capture_required` in `fixtures/release/benchmark-metadata-v1.json` leaves all unmeasured values null. Review the raw files, all five curves and the report before approving a reference. Copy the hardware profile into `measurement_environment.runner_profile`, the medians into `measurements` and the reference values into `baseline_measurements`. Supply the upper bound and percentage budget for every metric. Set `approved_capture.reviewed_report` to the full report and `approved_capture.reviewed_report_sha256` to its SHA-256 digest. Set `status` to `approved`.

```sh
go run ./scripts/benchmark validate fixtures/release/benchmark-metadata-v1.json --require-approved
```

Validation recomputes the reviewed report digest and medians. It checks the ten distinct sample digests, source content, Go toolchain, runner, workload, thresholds and baseline-relative budgets. Manual CI runs the smoke test independently of tag publication.
