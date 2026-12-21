# Repository Instructions

## Working Style

- State assumptions and unresolved tradeoffs before implementation.
- Prefer the smallest change that satisfies the request.
- Keep every changed line traceable to the requested behavior.
- Preserve unrelated work and follow the established style.
- Update this file when stable architecture or directory boundaries change.

## Documents and Language

- Use English for committed documentation, source code, code comments, identifiers, UI text, CLI help, errors, tests, and commit messages.
- Use English comments only. When a section comment helps readability, use an ASCII separator such as `// -----------------------------------------------------------------------------`.
- Keep `README.md` user-facing. It contains only the product introduction, current status, installation, and usage.
- Keep stable contributor rules, architecture boundaries, and domain vocabulary in `AGENTS.md`.
- Keep `SPEC.md` and `USER_STORIES.md` as local planning artifacts. They may remain in Chinese and are excluded from Git.
- Never stage, commit, or link local planning artifacts from committed files.
- Keep committed code and documentation self-contained while consulting local planning artifacts when they are present.

## Product and Platform

- The product name is Ratash, the repository is `ratash`, and the executable is `ratash`.
- Ratash is a Rust control-plane wrapper around Mihomo. Mihomo remains the data plane for proxy traffic, rule matching, connections, logs, traffic telemetry, and network delay measurement.
- Target macOS 14 or later on Apple Silicon, Linux, and Windows. Publish macOS installers for Apple Silicon only. TUN Capture and Rule Routing Mode are the only supported modes. Never manage system proxy settings.
- Keep the CLI, Supervisor, and privileged service in the root Cargo package and its single `ratash` executable. Build `Ratash.app` separately using Native Shell, AppKit, TSX, and a small Rust foreground module.
- Use stable Rust, Tokio, and Clap. Keep the root package compatible with Rust 1.88. Isolate the Native Shell toolchain in `gui/` and the independent Go module in `mygo/`.
- Keep the first package organized around `cli`, `ipc`, `application`, `domain`, `persistence`, `profile`, `config`, `core`, `scheduler`, and `telemetry` modules. Split crates only after a concrete boundary appears.
- Keep Tauri, WebView, and browser frontend dependencies outside the project.

## Architecture Boundaries

- Foreground clients use the same application operations over user-local IPC. The One-shot CLI prints one text or JSON snapshot for `ratash status`.
- The Supervisor is the sole authoritative owner and writer of Profiles, the Local Rule Set, Effective Configuration, Runtime Apply state, Probe Queue state, and telemetry buffers.
- A zero-Profile Supervisor is ready while the Core state is `unconfigured`. The first valid Profile creates the initial Local Rule Set, Active Profile, Runtime Generation, and Managed Core through one recoverable transaction.
- The macOS privileged service implements the narrow `CoreRuntime` boundary. It authenticates owner sessions, stages verified runtime bundles, performs Core process operations, and forwards process logs. It owns no product or domain state.
- Production Core-service connections bind the owner session to the kernel-reported UID, PID, and audit token. Signed releases validate the root-owned canonical `/usr/local/bin/ratash` dynamic guest against the packaged Developer ID requirement without network access. Explicit `local-unsigned` builds validate an ad-hoc code identity plus the same canonical path and kernel identity boundary.
- The privileged service independently revalidates application-authoritative controller, secret, TUN, DNS, listener, and provider-path policy before any Core spawn or recovery. Each Runtime Generation transition uses a controlled Core stop and spawn so the generation root remains the Core home. Its macOS TUN capability preflight only opens and closes a `PF_SYSTEM` control socket.
- Route every Core configuration change through `CoreRuntime.apply_candidate`. Keep readiness, proxy queries, node selection, delay checks, bounded active-connection projections, traffic, and logs behind the Mihomo adapter.
- Use separate operating-system locks for Supervisor singleton ownership and cross-process lifecycle operations. Verify the PID, process-start identity, instance token, and Core Instance Generation before controlling a process.
- Serialize every Runtime Generation producer through one Config Transaction Coordinator. Use the lock order `Config Transaction Coordinator -> lifecycle lock` and revalidate captured revisions before apply.
- Persist immutable objects and transaction bundles. Commit through one manifest pointer and journal `Prepared(candidate, previous)` before changing the Core. Recovery converges the Core to the committed pointer.
- Keep Runtime Generation, Core Instance Generation, and Probe Generation as distinct concepts. Carry the appropriate generation or revision through asynchronous work and discard stale results.
- Keep CLI, GUI, persistence, scheduling, HTTP, IPC transport, and Mihomo integration behind explicit application boundaries.

## Current Source Layout

- `mygo/` is the independent Go and MyGo desktop. `status.go` owns the V1 stream and legacy fallback. `proxy_updates.go` merges Node readings into the paginated catalog owned by the visible Proxies view. `mygo/build.py` builds separate bundles under `target/mygo/`. Release packaging still targets Native Shell.
- `gui/App.tsx` is the Native Shell entry. `gui/src/shell.tsx` owns the window and navigation, `desktop.ts` owns the menu bar and shortcuts, and `model.ts` owns subscription lifetimes, stale state, and foreground intents.
- `gui/src/proxies.tsx` presents Nodes in an adaptive, virtualized grid with shared pointer and keyboard selection. `places.tsx` maps display names to local artwork in `gui/assets/` without changing Node identities. `list.ts` windows Nodes and Routing Rules. `profiles.tsx`, `rules.tsx`, `diagnostics.tsx`, and `settings.tsx` own their views.
- `gui/ext/ratash-native/` is a separate Cargo workspace. It bridges typed operations to the installed CLI and user IPC. `catalog.rs` filters bounded native catalogs and returns pages to JS. `status.rs` owns interruptible summary and connection subscriptions.
- `gui/src/updates.ts` coordinates startup and six-hour checks, signed NSH UI updates and explicit restarts. `gui/ext/ratash-native/src/update.rs` reads the version-only `latest.json` and tag-pinned `desktop.json` from GitHub Releases, stages verified full installers and hands them to `update.sh` or `update.ps1` after user consent. Only a full installation may stop the Supervisor and restore a previously active connection.
- `scripts/desktop-build.py` assigns increasing NSH build numbers and fingerprints native inputs across all targets. Release publishes a signed UI package and manifest keyed to this fingerprint. Keep the OTA root private key out of GitHub and the release and manifest signing keys in the main-only `release` environment.
- `gui/tests/` uses a fake foreground module for optional AppKit interaction tests. Run them manually with `scripts/desktop-macos.sh test-ui`. `scripts/desktop-macos.sh check` runs static checks and `scripts/desktop-macos.sh build` produces `target/desktop/Ratash.app`.
- `scripts/package-desktop.sh` builds the Linux GTK application, CLI, pinned Mihomo and Geo data into a native archive. `packaging/linux/` owns the desktop entry, installer and systemd unit. The Linux service verifies the kernel peer UID and PID and the installed executable identity through procfs.
- `platform/macos/` isolates the libSystem allocator call that returns unused pages after configuration changes. Keep allocator calls outside the Supervisor state lock and the regular telemetry path.
- `src/windows/` implements local, SID-restricted named pipes. `platform/windows/` isolates the Win32 handle, token, file identity, job and pipe security calls from the safe Rust control plane. `src/production/windows.rs` hosts the privileged Windows service. Only the desktop user reads user files. `src/core_service_ipc/transfer.rs` sends bounded configuration and provider bytes for independent staging with service-owned binaries and Geo data.
- `scripts/package-windows.ps1` packages the x64 desktop, CLI, Core and Geo data. `packaging/windows/install.ps1` registers the single-owner Windows service and Start menu shortcut. The `verify` action checks the payload without making system changes.

- `src/application.rs` defines transport-independent operations, outputs, errors, and the application service seam.
- `src/background.rs` owns bounded Profile refresh, an on-demand blocking pool for Delay Probes, and generation-scoped Mihomo telemetry workers with wakeable shutdown and reconnect backoff.
- `src/supervisor.rs` coordinates copy-on-write Profile, proxy, latency, rule, refresh, probe, telemetry, cause-scoped Wrapper health reasons and diagnostic transitions, public Core health projection, and bounded list-page projection through injected persistence, Runtime Apply, Profile source, and Core ports.
- `src/supervisor/ports.rs` defines injected Supervisor boundaries; `transactions.rs` owns candidate assembly and transaction execution; `projections.rs` owns transport-independent status and list projection; `errors.rs` owns safe error translation; `outcomes.rs` owns operation result types; `tests.rs` owns focused unit fixtures.
- `src/domain.rs` defines shared lifecycle, identity, status, and validated value types.
- `src/diagnostics.rs` owns safe typed Wrapper diagnostic categories, structured transition records, and bounded tail and gap semantics.
- `src/contract.rs` owns the versioned JSON V1 envelope and explicit status DTO projection.
- `src/ipc.rs` owns the versioned local wire protocol, bounded JSON framing, private Unix socket boundary, and per-subscriber status and log backpressure state.
- `src/ipc_runtime.rs` is the public facade for the live user-local IPC runtime.
- `src/ipc_runtime/client.rs` owns cancellable deadline-bounded request and streaming clients. `client_error.rs` owns safe client error translation. `server.rs` owns same-user authorization and the stoppable bounded Unix socket server. `stream.rs` owns bounded status and Core Log fan-out. Only `subscribe_proxies` adds Node changes to summary events. `wire.rs` and `wire/status.rs` own private application DTO projections.
- `src/frontend_ipc.rs` adapts status and Core Log streams for foreground clients with a count-and-byte-bounded delivery queue that preserves dropped and gap signals.
- `src/cancellation.rs` owns the shared operation cancellation token and interrupt-registration boundary used to wake blocking foreground work.
- `src/lifecycle.rs` owns state-root discovery, process identities, recoverable directory leases, instance records, and verified stale-socket cleanup. On macOS, check the kernel on each lookup and cache only the V1 start-time formatting keyed by PID and microsecond creation time.
- `src/profile.rs` owns sanitized Subscription URLs, validated Profile Snapshots, Profile naming, catalog selection, and refresh revision checks.
- `src/profile_source.rs` owns bounded HTTP(S) Profile downloads, redirect policy, metadata extraction, and safe download errors.
- `src/persistence.rs` owns private content-addressed objects, recoverable transaction journals, the committed manifest pointer, and bounded reachability pruning after durable journal cleanup.
- `src/state.rs` stages and hydrates the complete authoritative Supervisor state through immutable objects and the committed transaction pointer.
- `src/transaction.rs` serializes every Runtime Generation producer, revalidates revisions, confirms Core identity and health, and converges failures to the committed pointer.
- `src/config.rs` compiles Profile Snapshots through the bundled configuration policy, owns security-sensitive and authoritative fields including disabled Geo-data auto-update, validates structural fields consumed by Ratash, and exposes both user-side Core validation and privileged authoritative-policy validation seams.
- `src/validator.rs` verifies the pinned Mihomo binary, stages a verified Geo-data snapshot, and runs bounded `-t` validation inside the private staging root without starting the Core.
- `src/geodata.rs` validates the pinned Geo-data manifest and stages verified databases. `src/geodata/needs.rs` selects databases from the Effective Configuration. `src/geodata/updates.rs` owns the service-managed cache, on-demand downloads and daily checks against MetaCubeX release checksums. Validation and privileged ingress share one snapshot ID. Only the service writes the cache and stages regular files into privileged Runtime Generations.
- `src/mihomo_command.rs` removes Mihomo configuration, lifecycle-hook, controller, secret, and path-safety override environment variables from validation and runtime processes.
- `fixtures/mihomo/v1.19.28/config-policy.yaml` is the compact configuration policy bound to the bundled Core version. It records security-sensitive and authoritative field ownership plus the structural fields Ratash consumes; native Mihomo fields pass through to the pinned `mihomo -t` parser and semantic validator.
- `src/core.rs` defines the authenticated CoreRuntime boundary, Mihomo adapter contract, versioned Proxy View, selection resolution, and fixed API codecs.
- `src/core_service_ipc.rs` implements the versioned privileged CoreRuntime Unix socket protocol, kernel-identity-bound owner sessions, injectable dynamic-peer authorization, and secure Runtime Bundle ingress.
- `src/core_service_ipc/authorization.rs` owns peer identity and authorization; `client.rs` owns the CoreRuntime client; `error.rs` owns shared transport, authorization, and protocol error translation; `ingress.rs` owns secure Runtime Bundle and verified Geo-data staging; `server.rs` owns dispatch and bounded lifecycle; `socket.rs` owns private socket setup and cleanup; `wire.rs` owns private protocol DTOs.
- `src/daemon.rs` owns lifecycle-operation serialization, Supervisor singleton ownership, detached internal launch, one-time readiness, identity-bound shutdown, and validated stale-state cleanup.
- `src/mihomo.rs` implements bounded authenticated Mihomo REST and WebSocket access over the private Core Unix socket.
- `src/service.rs` owns the injected privileged CoreRuntime state machine, authenticated owner sessions, verified runtime bundles, process identity enforcement, retained cleanup authority for uncommitted Core candidates, count-and-byte-bounded log forwarding, and bounded restart policy.
- `src/service/bundle.rs` owns Runtime Bundle manifests and verification; `error.rs` owns safe platform-to-runtime error mapping; `generation_state.rs` owns durable generation high-water marks and private service directories; `platform.rs` defines injected process, credential, TUN preflight, and secret-generation boundaries.
- `src/process_controller.rs` launches the same-binary Core guardian, uses EOF-first containment until the bounded PID handshake transfers cleanup authority, performs the open-and-close-only macOS TUN capability probe, and implements bounded readiness, controlled stop, and count-and-byte-bounded stdout/stderr capture for the privileged runtime service; its injected constructor retains direct fixture process control.
- `src/core_guardian.rs` owns and reaps one verified Mihomo child, forwards its output after a versioned handshake, and terminates that exact child when the privileged service control pipe closes.
- `src/runtime_bundle.rs` atomically stages private Runtime Generations, names the staged Core executable `ratash-mihomo`, and binds the Effective Configuration, bundled Mihomo executable, and local provider files to one verified manifest.
- `src/installed_asset.rs` stages independent, digest-checked copies of installed assets using macOS copy-on-write clones when available. Privileged ingress may clone only verified service-owned Geo data and the service-owned Core opened at startup. It verifies the full client executable against the manifest and compares each byte to the private clone. Client files never supply clone metadata.
- `src/runtime_adapters.rs` confirms pinned Mihomo readiness, classifies uncertain CoreRuntime outcomes, and resolves previously staged Runtime Generations for recovery.
- `fixtures/mihomo/v1.19.28/*.json` are the pinned Core API contract fixtures for projection, readiness, probes, and telemetry.
- `tests/support/configuration.rs` owns shared Effective Configuration canonicalization and legacy-policy fixture helpers used across integration-test crates.
- `fixtures/release/product-contract-v1.json` freezes protocol versions, user-visible timing, capacities, size limits, and process exit codes for the first release contract; `benchmark-metadata-v1.json` freezes the release workload and measurement schema.
- `src/rule.rs` owns Rule String parsing, ordered Local Rule Set mutations, revisions, and deterministic `rules.yaml` serialization.
- `src/scheduler.rs` owns deterministic bounded Profile Refresh and Active Profile Delay Probe scheduling state.
- `src/telemetry.rs` owns generation-scoped latest values, fixed traffic history, bounded active-connection snapshots, the count-and-byte-bounded authoritative Core Log ring, and bounded latest-tail projection.
- `src/signals.rs` owns process shutdown signals, monotonic timing, and wakeable waits.
- `src/constants.rs` centralizes versioned product intervals, capacities, and input-size boundaries.
- `src/digest.rs` is the internal SHA-256 helper shared by stable identities, immutable storage, and compiler policies.
- `src/cli/command.rs` defines the public Clap command tree and maps parsed commands to typed invocations.
- `src/cli/process.rs` owns process argument errors, JSON usage envelopes, and sensitive argument redaction.
- `src/cli/help.rs` generates Agent Help from the Clap command tree plus the fixed recovery workflow.
- `src/cli/runner.rs` executes typed invocations against an injected application client and owns stdout/stderr formatting.
- `skills/ratash/` is the packaged AI Skill and treats `ratash help agent` as the live command authority.
- `examples/generate-release-assets.rs` derives Bash, Zsh, Fish, and `ratash(1)` assets from the public Clap command tree and verifies committed copies.
- `examples/release-benchmark.rs` is the command facade for the deterministic fixture-backed release workload; `examples/release_benchmark/` separates fixture generation, workload execution, collection orchestration, process sampling, profile serving, reporting, runtime support, and tests. `support.rs` owns leaf helpers, `process_support.rs` owns child-process guards for the fixture and IPC observer, and sibling dependencies remain acyclic. The collector digest covers every collector source file.
- `scripts/capture-release-benchmarks-macos.sh`, `scripts/macos-release-resource-probe.sh`, and `packaging/release/benchmark-capture.md` define fixed-runner capture, resource sampling, provenance approval, and the release gate without exercising live network capture.
- `scripts/publish-cloudflare-r2.sh` is an inactive mirror tool. Keep it outside the GitHub release workflow.
- `scripts/test-profile-connectivity-docker.sh` runs an explicit local Profile and Mihomo data-plane acceptance test through digest-pinned Alpine containers and disposable Docker networks.
- `install.sh` is the public lifecycle entry point. Upgrades preserve Profile and rule data and restart only a previously running Supervisor.
- `packaging/macos/` and `scripts/package-macos.sh` package the architecture-specific desktop at `/Applications/Ratash.app`, install the privileged service executable as `ratash-core-runtime` and the bundled Core as `ratash-mihomo`, and retain `io.ratash.core-runtime` as the stable LaunchDaemon label. They also own the pinned Mihomo and Geo-data artifacts and uninstaller without performing installation during development. `scripts/package-local-macos.sh` builds a personal `local-unsigned` package with the same payload and pinned resources using credential-free ad-hoc code identities. `scripts/validate-pinned-mihomo-geodata.sh` runs parse-only MMDB and DAT acceptance checks through pinned Mihomo without starting the Core data plane.
- `.github/workflows/ci.yml` runs one Linux compiler check for root Cargo package changes. Manual dispatch also runs macOS compatibility, formatting, lint, tests, desktop type checks, generated asset checks, Windows IPC tests, and release-scale checks.
- `.github/workflows/release-tag.yml` dispatches `.github/workflows/release.yml` on `main` when a new `vX.Y.Z` tag is pushed. The optional `scripts/release.sh` retries an existing tag. Verify the tag points to a commit on `main` matching the Cargo version. Pin all packages, receipts and publication checks to that commit even if `main` advances. Keep Apple credentials in the main-only `release` environment and restrict them to signing or notarization steps. Release builds all four targets and signs the UI update in parallel, independently of CI. `scripts/sign-release-macos.sh` signs the Apple Silicon inputs from the same run using a temporary keychain on a separate runner.
- `scripts/notarize-release-macos.sh` submits the installer and resumes from its original receipt. `.github/workflows/notary-check.yml` separates credential-free environment timers from Apple status checks. Only Apple acceptance permits stapling. `scripts/verify-release-macos.sh` verifies the stapled installer before checksumming. `.github/workflows/desktop.yml` builds unsigned Linux x64, Linux ARM64 and Windows x64 archives in parallel. Only the publish job can write the GitHub Release, after verification of all four packages. See `packaging/release/macos.md` for the release procedure.
- `src/production.rs` composes privileged-service startup, Supervisor ownership, independent status and Core Log workers, shutdown coordination, and production adapters; `src/production/foreground.rs` owns the public application client, CLI and log runners, lifecycle error projection, shutdown control, and foreground log signal bridge; `src/production/tests.rs` owns focused unit fixtures and lifecycle tests.
- `src/main.rs` remains the thin executable composition root.

## Product Constraints

- Profiles originate from remote HTTP(S) Subscription URLs. A Profile Snapshot is read-only and retains the latest validated content.
- Exactly one Active Profile participates in Effective Configuration composition, Runtime Apply, proxy selection, and Delay Probes.
- An Inactive Profile refresh updates stored state only. An Active Profile refresh commits after a successful Runtime Apply.
- Treat every Profile Snapshot as untrusted input. Apply the bundled configuration policy to security-sensitive, authoritative, and Ratash-consumed structural fields; preserve Core-owned fields and require the pinned `mihomo -t` validator to accept the Effective Configuration.
- Ship digest-pinned `Country.mmdb` and `GeoSite.dat`. Fetch `GeoIP.dat` and `ASN.mmdb` only when required. Keep Core downloads disabled and ignore Profile Geo-data URLs. Never restart the Core for a database update. Keep the last applied snapshot available for rollback.
- The Local Rule Set fully replaces the Profile Snapshot's top-level `rules` field.
- Effective Configuration always uses Rule mode, TUN DNS hijacking, dual-stack Fake-IP ranges, and the fixed HTTP/TLS/QUIC domain sniffer. Sniffed domains become the routing destination so Core Info logs and Routing Rules retain domain context. These domain-recovery settings are Wrapper-owned and have no user-facing configuration surface.
- Rule mutations use complete, case-sensitive Rule Strings and the shared configuration transaction path.
- Delay Probes cover the deduplicated Node set of the Active Profile only. Manual probes advance existing deadlines and individual requests get priority for up to one worker batch. Keep the last sample until a replacement arrives. Manual and scheduled Profile Refresh share the same bounded reservations through completion.
- Desktop Node selections, Rule Mutations, and Delay Probes carry the displayed Runtime Generation. Check it under the Supervisor state lock before acting. The status summary subscription omits connection records before they enter subscriber queues.
- V1 `subscribe_proxies` starts with a summary snapshot. Subscribe before requesting `proxy_list_page`. Each optional `item.event.proxy_update` carries the opaque 64-bit `snapshot_id`, the `probe_generation` and a `nodes` array keyed by Node record ID. Each entry replaces all four observation fields, including null delays. Never retain the event in the next status patch. Reload the baseline on a different snapshot or Probe Generation, a sequence gap or a new subscription. `mygo/bench/contract.rs` and `mygo/contract_test.go` exercise this boundary across languages.
- A deliberate disconnect may retain the last Proxy Group in the open window for offline selection. A draft can be applied only after an explicit connect and a fresh status confirming the same Active Profile and Runtime Generation. Closing the window drops the catalog and any unsubmitted draft.
- Expose Core proxies through a versioned projection with source-aware Node identities and explicit missing, ambiguous, and provider-unavailable states.
- Keep queues, channels, buffers, histories, stream subscribers, task concurrency, and retry policies bounded.

## Development Host Safety

- Treat the development host's network state as read-only.
- Keep TUN devices, system proxy settings, DNS settings, routes, firewall rules, privileged-service installation, and live Mihomo traffic capture unchanged during development and verification.
- Exercise CoreRuntime, privileged-service, and Mihomo lifecycle behavior through fakes, fixture subprocesses, temporary directories, and contract tests.
- Use loopback-only HTTP servers and Unix sockets for integration fixtures.
- Keep the Docker Profile connectivity acceptance unprivileged and ephemeral. Place its probe client on an internal-only network, connect Mihomo to a separate disposable egress network, mount the Profile read-only, and keep host networking, published ports, Docker socket mounts, TUN devices, and added capabilities outside the test.
- Reserve real TUN and privileged-service end-to-end validation for a disposable isolated environment outside this development host.

## Domain Vocabulary

Use these terms with their exact meanings and capitalization:

- **Core**: the Mihomo process that handles proxy traffic and runtime telemetry.
- **Wrapper**: all Ratash functionality around the Core.
- **Supervisor**: the background Wrapper process that manages Profiles, the Managed Core, and background work.
- **Managed Core**: the Core instance logically owned by the Supervisor.
- **Profile**: one remote subscription and its latest validated Profile Snapshot.
- **Profile Snapshot**: validated, read-only YAML downloaded from a Subscription URL.
- **Profile Refresh**: the operation that downloads and validates a new Profile Snapshot.
- **Active Profile**: the single Profile used for runtime composition and probing.
- **Effective Configuration**: the validated configuration ready for the Managed Core.
- **Runtime Apply**: the transition that makes an Effective Configuration current.
- **Proxy Group**: a group exposed by the Core. Selector groups allow manual Node changes; automatic groups expose Core-managed selection.
- **Node**: one proxy target selectable through a Proxy Group.
- **Delay Probe**: a Core-executed latency measurement through one Node.
- **Probe Generation**: the probe scheduling scope created by an Active Profile activation.
- **Latency Sample**: one Delay Probe result with its time and Probe Generation.
- **Routing Rule**: one ordered Mihomo matching rule.
- **Rule String**: the complete, case-sensitive Mihomo YAML string for a Routing Rule.
- **Local Rule Set**: the authoritative ordered rules stored locally.
- **Rule Mutation**: one atomic add, replace, or remove operation.
- **Policy Target**: the Proxy Group, Node, or built-in action selected by a rule.
- **One-shot CLI**: one `ratash` command that performs an operation and exits.
- **Core Log** and **Traffic Sample**: runtime data emitted by the Core.

Keep Core, Wrapper, Supervisor, Profile selection, Node selection, Profile Refresh, Runtime Apply, and Delay Probe separate in code and documentation.

## Rust and GUI Constraints

- Keep domain and application logic independent from Clap, GUI rendering, IPC transport, persistence, HTTP, and Mihomo adapters.
- Keep blocking I/O and long-running work outside the GUI event loop.
- Model GUI behavior with typed events, intents, state transitions, and cancellable commands.
- Preserve the last confirmed connection view during transient status delays and subscription retries. Log interruptions silently. Keep the right content pane and telemetry updates immediate. Keep sidebar transitions brief and honor reduced motion.
- Map keyboard and mouse input to the same intent and application operation.
- Keep rendering free of domain side effects. Keep dense Node grids virtualized, including when filtering or sorting large groups.
- Closing a window releases list data and detail subscriptions. Quitting the app leaves the Supervisor running. Only explicit user actions may start, restart, or stop TUN.
- Keep unsafe code outside the project unless a documented platform boundary requires it.

## Testing

- Test user-observable behavior at the highest practical seam.
- Use the application service as the primary behavior seam with real domain logic and persistence plus a fake clock, subscription source, Mihomo adapter, and CoreRuntime adapter.
- Keep focused contract suites for IPC framing, CLI JSON and exit codes, Mihomo APIs, and privileged process boundaries.
- Test keyboard and mouse parity through shared intents.
- Inject failures around validation, atomic commit, Runtime Apply, and rollback.
- Test scheduler generations, cancellation, bounded concurrency, stale results, and deterministic deadlines with a fake clock.
- Include regression coverage for 100 Profiles, 10,000 Active Nodes, 20,000 Local Rules, sustained Core Log and Traffic Sample input, and long-running GUI resource bounds.
- Run `scripts/test-profile-connectivity-docker.sh <profile.yaml>` explicitly when validating a real Profile against the pinned Mihomo data plane. Keep this credential-bearing network acceptance outside deterministic CI and treat it as separate from Ratash control-plane, privileged-service, and TUN end-to-end coverage.
- Run extended checks locally or dispatch CI when the change warrants them. Keep general test suites and benchmarks out of the release path.

## Git and GitHub

- Commit completed tracked changes after verification unless the user explicitly requests a working-tree-only change.
- Never stage or commit `SPEC.md` or `USER_STORIES.md`.
- Preserve unrelated dirty work and stage only the requested changes.
- Use Conventional Commit subjects.
- Every commit body must describe the user's original intent and the rationale for the change.
- Pass the subject and body as separate `git commit -m` arguments. Never embed literal `\n` sequences.
- Update branches with fetch and rebase.
- Use neutral repository or business wording for branches and pull-request titles. Exclude `codex`, `[codex]`, and agent-branding labels.
- When using `gh`, rely on the keyring-authenticated account and ignore `GITHUB_TOKEN`.
- When addressing a review comment, reply to the exact thread and resolve it after the fix or explanation is complete.
