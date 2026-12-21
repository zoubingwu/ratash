# Ratash for MyGo

This is an independent native desktop client for the Ratash Supervisor. It uses Go and MyGo for the foreground process. The released desktop, installer, CLI, privileged service and Mihomo remain unchanged.

## Build and run

Use Go 1.27.3 or later and Python 3. On macOS the bundle also requires the Apple command line tools. Run from the repository root.

```sh
python3 mygo/build.py
```

The default target matches the host. On Apple Silicon the result is an ad hoc signed `target/mygo/Ratash.app`. Launch it directly from the build directory. The following command builds all four foreground executables on an Apple Silicon Mac.

```sh
python3 mygo/build.py darwin/arm64 linux/amd64 linux/arm64 windows/amd64
```

The Linux outputs under `target/mygo/linux-{amd64,arm64}/` require a graphical desktop and GTK. The Windows output is `target/mygo/windows-amd64/Ratash.exe`. These builds leave the installed application and services alone. They embed the original artwork and platform update helper from a temporary build directory. Production flags omit debug symbols, the inspector, the developer library downloader and the Windows WebView backend.

The macOS build uses cgo for a small AppKit view that draws the sidebar readings and traffic chart. MyGo controls layout and input. This lets Metal release idle window buffers while the readings stay live. When the window is closed or minimized and the menu bar shows no speeds, a native reader combines traffic updates until the next status change. Restoring the window requests a fresh snapshot. Other platforms draw the same readings in MyGo and use the Go stream reader throughout.

## Using the desktop

A running Supervisor supplies data over the same V1 IPC interface as the released desktop. Lifecycle operations and Geo data refresh use the installed Ratash CLI. Connecting, disconnecting or adding the first subscription can affect system traffic. Use the isolated fixtures below for development.

With a Supervisor built from this revision, Proxies subscribes before loading the first page. Delay Probe results, progress and freshness changes arrive on the existing status connection. A new catalog, a change of Probe Generation, a stream gap or an explicit reload requires another baseline. Leaving Proxies, minimizing or closing the window releases the subscription. Older V1 Supervisors that reject the new operation retain periodic page reads until upgraded.

The app opens on Proxies. Use the arrow keys and Enter to choose a Node, Home and End to jump, or select the current Node in the header to locate it. The group menu includes favorites. Use Command or Control with 1 through 5 for the main pages, F to search a searchable list, R to reload, comma for Settings and W to close the window.

The macOS bundle has a separate identifier, `io.ratash.desktop.mygo`. When its own settings file is absent the client reads the original `desktop.v1` preferences if available. Subsequent preference changes go to `desktop.mygo.json` in the Ratash state directory. Profiles, selections and rules still belong to the shared Supervisor. The client never writes the Native Shell preference store.

NSH UI packages contain runtime-specific bytecode. MyGo cannot apply them. The full-installer flow is restricted to the canonical installation path and requires an explicit restart. The existing release channel ships the Native Shell desktop. This build has no separate release channel. System HTTPS downloads use the platform curl executable on macOS and Windows and Go HTTP on Linux.

## Verification

The MyGo interaction tests run without a desktop session. The optional Unix contract test uses a separate Rust process built from the root library. It exercises the actual server codecs with an unconfigured application service that rejects mutations. It publishes a synthetic Delay Probe result and checks all three status feeds for isolation and ordering. It opens a private temporary socket and starts no Core.

```sh
mkdir -p target/mygo
cargo build --locked --lib
rustc --edition=2024 --extern ratash=target/debug/libratash.rlib \
  -L dependency=target/debug/deps mygo/bench/contract.rs -o target/mygo/contract
cd mygo
tags=ratash_contract,mygo_nowebview,mygo_noinspector,mygo_nodownload,netgo
go test -race -tags="$tags" ./...
go vet -tags="$tags" ./...
```

For the headless suite alone run `go test ./...` from `mygo/`. The benchmark and screenshots use two separately packaged apps connected to the same synthetic workload. See [the comparison procedure](BENCHMARK.md).
