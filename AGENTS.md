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
- Ratash is a Go control-plane wrapper around Mihomo. Mihomo remains the data plane for proxy traffic, rule matching, connections, logs, traffic telemetry, and network delay measurement.
- Target macOS 14 or later on Apple Silicon, Linux, and Windows. Publish macOS installers for Apple Silicon only. Use TUN Capture with Rule, Global or Direct routing. Never manage system proxy settings.
- Keep the CLI, Supervisor, privileged service and Core guardian in one executable built from `cmd/ratash`. Use the root Go module for the control plane and the separate `mygo/` module for the native desktop.
- Use the Go toolchain specified by each module. Keep the release number in `VERSION`. Regenerate the manuals with `go generate ./internal/cli` after a version or command change.
- Keep Tauri, WebView, and browser frontend dependencies outside the project.

## Architecture Boundaries

- Foreground clients use the same application operations over user-local IPC. The One-shot CLI prints one text or JSON snapshot for `ratash status`.
- The Supervisor is the sole authoritative owner and writer of Profiles, the Local Rule Set, Effective Configuration, Runtime Apply state, Probe Queue state, and telemetry buffers.
- A zero-Profile Supervisor is ready while the Core state is `unconfigured`. The first valid Profile creates the initial Local Rule Set, Active Profile, Runtime Generation, and Managed Core through one recoverable transaction.
- The privileged service implements the narrow `control.Runtime` boundary. It authenticates owner sessions, stages verified runtime bundles, performs Core process operations, and forwards process logs. It owns no product or domain state.
- Production macOS Core-service connections bind the owner session to the kernel-reported UID, PID, and audit token. Signed releases validate the dynamic guest at the root-owned launcher `/usr/local/bin/ratash` or `/Applications/Ratash.app/Contents/Helpers/ratash` against the packaged Developer ID requirement without network access. Explicit `local_unsigned` builds validate an ad-hoc code identity plus the same canonical path and kernel identity boundary.
- The privileged service independently revalidates application-authoritative controller, secret, TUN, DNS, listener, and provider-path policy before any Core spawn or recovery. Each Runtime Generation transition uses a controlled Core stop and spawn so the generation root remains the Core home. Its macOS TUN capability preflight only opens and closes a `PF_SYSTEM` control socket.
- On compatible macOS desktop upgrades, the signed successor uses `__supervisor --handoff` under the lifecycle lease. The incumbent freezes configuration transactions while the service pairs two independently authenticated peers with a single-use ticket. The successor checks the committed configuration and live Core before accepting ownership, then acquires the Supervisor lease before serving IPC. Preserve the guardian, controller and both generations. Never use handoff for Disconnect, ordinary owner death, Core replacement or a configuration change.
- Route every Core configuration change through `control.Runtime.Apply`. Keep readiness, proxy queries, node selection, delay checks, bounded active-connection projections, traffic, and logs behind the Mihomo adapter.
- Use separate operating-system locks for Supervisor singleton ownership and cross-process lifecycle operations. Verify the PID, process-start identity, instance token, and Core Instance Generation before controlling a process.
- Serialize every Runtime Generation producer through one Config Transaction Coordinator. Acquire the transaction lock before the state lock and revalidate captured revisions before apply.
- Stage changed inputs, effective YAML and metadata under `state/runtime/pending`. Journal the candidate before changing the Core and commit through one manifest pointer. Finish interrupted promotions on load. Keep one raw `state/subscriptions/<profile-id>.yaml` per Profile and only one previous compiled runtime. Import V1 objects on the first successful transaction.
- Keep Runtime Generation, Core Instance Generation, and Probe Generation as distinct concepts. Carry the appropriate generation or revision through asynchronous work and discard stale results.
- Keep CLI, GUI, persistence, scheduling, HTTP, IPC transport, and Mihomo integration behind explicit application boundaries.

## Current Source Layout

- `cmd/ratash/main.go` wires the public CLI and hidden process modes. `internal/cli/` owns commands, help, the public V1 JSON contract, human output, log following and paginated reads. `skills/ratash/` treats `ratash help agent` as the command authority.
- `internal/doctor/` compares local route evidence and opt-in host probes in the One-shot CLI. Keep plain doctor free of external requests. Use the Supervisor’s generation-scoped projection of the running Core for TUN and listener identity. Never infer ownership from an interface prefix or change network settings for a check.
- `internal/conninfo/` reads local Tailscale device names and macOS socket owners for requested connection lists. Keep lookups outside Supervisor locks. Leave source endpoints and process paths out of IPC. Display hints must never affect DNS, routing or Core name evidence.
- `internal/lifecycle/` owns state discovery, exclusive process leases, startup handshakes, process identities and authenticated shutdown. `internal/ipc/` owns same-user Unix sockets, Windows named pipes, frame limits and client deadlines. The user-local protocol remains V1.
- `internal/control/` implements the Supervisor. `supervisor.go` coordinates startup, apply, recovery and Core observations. `profiles.go` owns download reservations and activation. `operations.go` checks requests and projects lists. `probes.go` owns the bounded Delay Probe scheduler. `status.go`, `logs.go` and `diagnostics.go` keep telemetry, subscriptions, Core Logs and Wrapper diagnostics separate.
- `internal/loghistory/` owns the bounded archive queue, local redaction, daily text and gzip files, retention, queries and message statistics. The Supervisor feeds it alongside the live memory buffer. Offline log operations require the Supervisor singleton lease and must never start the Core.
- `internal/state/` owns private snapshots, Profile downloads, redaction, fixed-file transactions and V1 migration. `internal/config/` compiles Rule Strings and Effective Configuration, checks older saved policies and independently verifies service input. `internal/mihomo/` owns the pinned Core HTTP and WebSocket adapters and source-aware Proxy View. Keep the bundled policy, contract fixtures and asset manifest in `fixtures/mihomo/v1.19.35/`.
- `internal/service/` owns the private V2 service protocol, owner authentication, privileged staging, the Geo data cache, guardian containment, bounded restart and process log forwarding. Keep the CLI and service compatible across macOS app updates. Only the exclusive opening session may stream a bounded Core candidate. Verify its Developer ID, matching service fingerprint and increasing release on a private root-owned copy before atomic replacement. Never execute user-writable code as root. Keep macOS Security.framework code in the platform adapter. On Linux verify the peer UID, PID and installed executable through procfs. On Windows bind the service to the installer-selected SID, its named pipe ACL and verified process image.
- `mygo/` owns the desktop. `shell.go` and `model.go` coordinate navigation, lifetimes and intents. `status.go` owns streams and compatibility with older Supervisors. `catalog.go` and `proxy_updates.go` merge pages and incremental Node readings. `prefs.go` can import the earlier desktop preferences. `tray.go` builds the native menu. On macOS, request a bounded `tray_snapshot` from the Supervisor on open and release it on dismissal. Route mode changes through the generation-checked `routing_mode` transaction.
- `mygo/updates.go` selects a signed desktop feed only when the installed runtime fingerprint matches. `native_updates.go` stages a verified patch or desktop archive and calls MyGo on quit. Never stop the Supervisor for a desktop update. Only a full installer runs the platform helper after consent. Authorize and verify the protected copy before `__pause`, then use `__resume` to honor the latest connection intent even on failure. On macOS the installer assigns the desktop bundle directories to the selected owner so MyGo can move and remove the old bundle. The signed app carries the CLI, Supervisor and a Core candidate in `Contents/Helpers`. Keep the launcher, service and installed Core root-owned. `desktop_install.go` keeps the Linux and Windows desktop writable per user while preserving the protected launcher, CLI and service.
- `mygo/build.py` builds the four foreground targets under `target/mygo/`. Use `scripts/desktop-macos.sh check` for desktop verification and `scripts/desktop-macos.sh test-ui` for race and cross-process checks. Keep development fixtures separate from installed code.
- `scripts/benchmark/` runs the isolated V1 workload. `fixtures/release/` holds the product contract and measurement schema. Follow `packaging/release/benchmark-capture.md` for fixed-runner capture and approval. Do not use live TUN during measurement.
- `install.sh` is the public macOS installer entry. `packaging/` and `scripts/package-*` own installers, services, pinned Core and Geo assets, verification and uninstall. Keep `io.ratash.desktop`, `io.ratash.core-runtime`, installed paths and user state stable. Build the Core from pinned upstream source with `scripts/build-mihomo.py` and the versioned `security.sum` dependency overrides. Verify the binary digest for each target and publish the corresponding modified source. Use `scripts/package-local-macos.sh` for ad hoc packages. Do not install them on a development host.
- `.github/workflows/ci.yml` runs Linux tests on relevant pushes and pull requests. Manual dispatch adds macOS and Windows checks, race detection and the release workload. Keep tests outside the release path.
- `.github/workflows/release-tag.yml` forwards new `vX.Y.Z` tags to `release.yml` on `main`. Verify the tag is on `main` and matches `VERSION`. Pin every job to the resolved revision. Build all four targets in parallel. Keep signing keys and Apple credentials in the main-only `release` environment. Keep notarization receipts across retries and use credential-free timers in `notary-check.yml`. Require Apple acceptance before stapling and verify all four packages before publishing. See `packaging/release/macos.md`.
- Keep the system inputs in `mygo/build.py` current when adding packaged components. `scripts/desktop-feed.sh` uses the pinned MyGo codecs and the verified package payloads. `mygo/cmd/sign-update` signs MyGo assets and the exact bytes of `desktop.json`, including all full installers. Keep `latest.json` version-only for previous installers. Keep the legacy update root key offline and the inactive Cloudflare mirror outside the release workflow.

## Product Constraints

- Profiles originate from remote HTTP(S) Subscription URLs. A Profile Snapshot is read-only and retains the latest validated content.
- The Active Profile is the base for settings and rules. Combine defaults, base options and local overrides in that order. Merge all Profiles’ Nodes, Proxy Groups and proxy providers under stable `<profile-id>::` prefixes. Use `local::` for local definitions. Rewrite typed references only in the compiled copy.
- A Profile Refresh that changes the Effective Configuration commits only after successful Runtime Apply. A refresh with identical runtime bytes only updates storage. Reject dangling references, including removal of a locally referenced subscription.
- Treat every Profile Snapshot as untrusted input. Apply the bundled configuration policy to security-sensitive, authoritative, and Ratash-consumed structural fields; preserve Core-owned fields and require the pinned `mihomo -t` validator to accept the Effective Configuration.
- Ship digest-pinned `Country.mmdb` and `GeoSite.dat`. Fetch `GeoIP.dat` and `ASN.mmdb` only when required. Use only the release manifest’s pinned URLs, lengths and digests for downloads and cached snapshots. Keep Core downloads disabled and ignore Profile Geo-data URLs. Never restart the Core for a database update. Keep the last applied snapshot available for rollback.
- Compose the Local Rule Set from the Active Profile Snapshot's top-level `rules`, prepended local YAML rules and shared, ordered local edits on activation and refresh. Replay exact, unique Rule String targets only. Persist the edits and effective order together. Keep ambiguous legacy lists intact if migration cannot reproduce their order.
- Default to Rule mode, dual-stack Fake-IP and HTTP/TLS/QUIC sniffing. Inherit the merged IPv6 setting for DNS unless explicitly configured. Keep TUN capture, DNS hijacking, controller credentials and Geo download restrictions under Wrapper control. Permit HTTP, SOCKS and mixed listeners only on loopback and unprivileged ports. Remove these listeners before a connectivity trial.
- The desktop Configuration page and `config show` use the same allowlisted projection. Keep credential-bearing YAML private. Edit a copy of `state/local.yaml` and pass it through the generation-checked `config import --stdin` preflight.
- Rule mutations use complete, case-sensitive Rule Strings and the shared configuration transaction path.
- Delay Probes cover the deduplicated Node set across all sources. Manual probes advance existing deadlines and individual requests get priority for up to one worker batch. Keep the last sample until a replacement arrives. Manual and scheduled Profile Refresh share the same bounded reservations through completion.
- CLI Profile additions, base changes, refreshes, removals, local imports, Node selections and Rule Mutations require a Supervisor preflight followed by an explicit `ratash apply <preflight_id>`. Keep one short-lived, single-use candidate in `internal/control/preflight.go`, reject stale state and revalidate before Runtime Apply. Desktop operations retain their direct IPC contract.
- Before issuing or consuming a CLI preflight for a routing change, run bounded HTTPS checks through an unprivileged temporary Core using the candidate routing mode. Use only a private authenticated loopback listener, a separate controller and disabled TUN. Bind the trial to the default uplink outside TUN. Never fall back to unbound traffic or stage the temporary configuration for the Managed Core. Require a complete trial and any explicit `--check-host`. Report built-in checks as advisory on both preview and apply. Keep tests on fixtures and loopback.
- Desktop Node selections and Delay Probes carry the displayed Runtime Generation. Check it under the Supervisor state lock before acting. The status summary subscription omits connection records before they enter subscriber queues.
- V1 `get_connections` and `subscribe_connections` expose the bounded active connections in one Core frame. Keep `get_status` and `subscribe_status` compatible with clients that accept at most 256 records. Older Supervisors can supply that sample when a connection operation is unsupported.
- V1 `subscribe_proxies` starts with a summary snapshot. Subscribe before requesting `proxy_list_page`. Each optional `item.event.proxy_update` carries the opaque 64-bit `snapshot_id`, the `probe_generation` and a `nodes` array keyed by Node record ID. Each entry replaces all four observation fields, including null delays. Never retain the event in the next status patch. Reload the baseline on a different snapshot or Probe Generation, a sequence gap or a new subscription. `internal/ipc/testdata/desktop/` and `mygo/contract_test.go` exercise this boundary across processes.
- A deliberate disconnect may retain the last Proxy Group in the open window for offline selection. A draft can be applied only after an explicit connect and a fresh status confirming the same Active Profile and Runtime Generation. Closing the window drops the catalog and any unsubmitted draft.
- Expose Core proxies through a versioned projection with source-aware Node identities and explicit missing, ambiguous, and provider-unavailable states.
- Keep queues, channels, buffers, histories, stream subscribers, task concurrency, and retry policies bounded.

## Development Host Safety

- Treat the development host's network state as read-only.
- Keep TUN devices, system proxy settings, DNS settings, routes, firewall rules, privileged-service installation, and live Mihomo traffic capture unchanged during development and verification.
- Exercise Core runtime, privileged-service, and Mihomo lifecycle behavior through fakes, fixture subprocesses, temporary directories, and contract tests.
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
- **Active Profile**: the one subscription selected as the base for settings and rules.
- **Effective Configuration**: the validated configuration ready for the Managed Core.
- **Runtime Apply**: the transition that makes an Effective Configuration current.
- **Proxy Group**: a group exposed by the Core. Selector groups allow manual Node changes; automatic groups expose Core-managed selection.
- **Node**: one proxy target selectable through a Proxy Group.
- **Delay Probe**: a Core-executed latency measurement through one Node.
- **Probe Generation**: the probe scheduling scope for a merged Node catalog.
- **Latency Sample**: one Delay Probe result with its time and Probe Generation.
- **Routing Rule**: one ordered Mihomo matching rule.
- **Rule String**: the complete, case-sensitive Mihomo YAML string for a Routing Rule.
- **Local Rule Set**: the ordered result of applying shared local edits to the Active Profile's rules.
- **Rule Mutation**: one atomic add, replace, or remove operation.
- **Policy Target**: the Proxy Group, Node, or built-in action selected by a rule.
- **One-shot CLI**: one `ratash` command that performs an operation and exits.
- **Core Log** and **Traffic Sample**: runtime data emitted by the Core.

Keep Core, Wrapper, Supervisor, Profile selection, Node selection, Profile Refresh, Runtime Apply, and Delay Probe separate in code and documentation.

## Go and GUI Constraints

- Keep domain and application logic independent from CLI argument parsing, GUI rendering, IPC transport, persistence, HTTP, and Mihomo adapters.
- Keep blocking I/O and long-running work outside the GUI event loop.
- Model GUI behavior with typed events, intents, state transitions, and cancellable commands.
- Preserve the last confirmed connection view during transient status delays and subscription retries. Log interruptions silently. Keep the right content pane and telemetry updates immediate. Keep sidebar transitions brief and honor reduced motion.
- Map keyboard and mouse input to the same intent and application operation.
- Keep rendering free of domain side effects. Keep dense Node grids virtualized, including when filtering or sorting large groups.
- Closing a window releases list data and detail subscriptions. Quitting the app leaves the Supervisor running. Only explicit user actions may change connection intent. Persist it under the lifecycle lease. Desktop startup and IPC recovery may resume a saved Connect through `__resume`. The Supervisor retries a lost runtime with capped backoff. Disconnect clears intent even when already offline. Keep Open at login independent.
- Keep unsafe code outside the project unless a documented platform boundary requires it.

## Testing

- Test user-observable behavior at the highest practical seam.
- Use the application service as the primary behavior seam with real domain logic and persistence plus a fake clock, subscription source, Mihomo adapter, and Core runtime adapter.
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
