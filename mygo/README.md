# Ratash for MyGo

The Ratash desktop is a native MyGo application. It communicates with the Go Supervisor over user-local V1 IPC.

## Build and run

Use Go 1.27.5 or later and Python 3. On macOS the bundle also requires the Apple command line tools. Run from the repository root.

```sh
python3 mygo/build.py
```

The default target matches the host. On Apple Silicon the result is an ad hoc signed `target/mygo/Ratash.app`. Launch it directly from the build directory. The following command builds all four foreground executables on an Apple Silicon Mac.

```sh
python3 mygo/build.py darwin/arm64 linux/amd64 linux/arm64 windows/amd64
```

The Linux outputs under `target/mygo/linux-{amd64,arm64}/` require a graphical desktop and GTK 3. The tray also uses Ayatana AppIndicator 3 or AppIndicator 3. The Windows output is `target/mygo/windows-amd64/Ratash.exe`. These builds leave the installed application and services alone. They embed the artwork and platform update helpers directly. Windows uses the pinned MyGo builder to include the icon, version and DPI manifest. Production flags omit debug symbols, the inspector, the developer library downloader and the Windows WebView backend.

The macOS build uses cgo for a small AppKit view that draws the sidebar readings and traffic chart. MyGo controls layout and input. This lets Metal release idle window buffers while the readings stay live. When the window is closed or minimized and the menu bar shows no speeds, a native reader combines traffic updates until the next status change. Restoring the window requests a fresh snapshot. Other platforms draw the same readings in MyGo and use the Go stream reader throughout.

## Using the desktop

A running Supervisor supplies data over the same V1 IPC interface as the released desktop. Lifecycle operations and Geo data refresh use the installed Ratash CLI. Connecting, disconnecting or adding the first subscription can affect system traffic. Use the isolated fixtures below for development.

With a Supervisor built from this revision, Proxies subscribes before loading the first page. Delay Probe results, progress and freshness changes arrive on the existing status connection. A new catalog, a change of Probe Generation, a stream gap or an explicit reload requires another baseline. Leaving Proxies, minimizing or closing the window releases the subscription. Older V1 Supervisors that reject the new operation retain periodic page reads until upgraded.

The app opens on Proxies. Use the arrow keys and Enter to choose a Node, Home and End to jump, or select the current Node in the header to locate it. The group menu lists each subscription and the current node for each group. Configuration and Rules show the applied settings and rule order. Use Command or Control with 1 through 6 for the main pages, F to search a searchable list, R to reload, comma for Settings and W to close the window.

The macOS bundle retains the identifier `io.ratash.desktop`. When its own settings file is absent the client reads the original `desktop.v1` preferences if available. Subsequent preference changes go to `desktop.mygo.json` in the Ratash state directory. Profiles, selections and rules still belong to the shared Supervisor. The client never writes the Native Shell preference store.

The installed desktop checks GitHub Releases on startup and every six hours. The signed manifest identifies which system installation a desktop supports. A match allows MyGo to install a cached signed delta or desktop archive on quit, without contacting the Supervisor. Settings also offers an immediate restart. On Linux and Windows the system launcher starts a writable per-user desktop and refreshes it when the installed package changes. Elevated launches never run the per-user copy.

Full updates require an explicit restart. The app verifies the installer size and SHA-256 digest, plus the Developer ID and Gatekeeper assessments on macOS. System HTTPS downloads use the platform curl executable on macOS and Windows and Go HTTP on Linux.

## Verification

The headless interaction tests run with `go test ./...` in this directory. The contract test runs the production IPC server in a separate process with a read-only handler. It publishes a synthetic Delay Probe result and checks all three status feeds for isolation and ordering. It uses a temporary state directory and starts no Core.

Run these commands on macOS from the repository root.

```sh
scripts/desktop-macos.sh check
scripts/desktop-macos.sh test-ui
```

The [comparison procedure](BENCHMARK.md) drives the packaged desktop with a synthetic Supervisor workload.
