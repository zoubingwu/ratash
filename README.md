# Ratash

Ratash is an agent-friendly proxy client for macOS, Linux, and Windows, powered by [Mihomo](https://github.com/MetaCubeX/mihomo). AI agents can use the CLI to inspect live logs, diagnose routing issues, and edit the same rules you see in the native desktop app.

Ratash routes traffic and DNS through a TUN interface using Clash rules and leaves your system proxy settings unchanged.

Switch between recent nodes from the menu bar or system tray. Open the app to compare latency, edit routing rules, or see which rule matched a connection. The desktop and CLI share the same profiles, rules, and active connection.

## Install

Choose the installer for your platform from the [latest release](https://github.com/zoubingwu/ratash/releases/latest). The `ratash-desktop-` archives are for automatic updates.

| Platform | Installer filename ending | Status |
| --- | --- | --- |
| [macOS 14+](#macos) | `aarch64-apple-darwin.pkg` | Apple silicon, signed and notarized |
| [Linux](#linux-preview) | `x86_64-unknown-linux-gnu.tar.gz` or `aarch64-unknown-linux-gnu.tar.gz` | Unsigned preview |
| [Windows](#windows-preview) | `x86_64-pc-windows-msvc.zip` | Unsigned preview |

Installation and live TUN capture on Linux and Windows still need verification.

### macOS

Open the package to install Ratash in Applications, the CLI, Mihomo, offline Geo data, and the privileged service needed for TUN. Installation requires administrator access.

You can also install the latest release from Terminal. The script selects the package for your Mac and verifies its checksum and signing identity before requesting administrator access.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh
```

### Linux preview

You need systemd and GTK 3. The tray uses Ayatana AppIndicator 3 or AppIndicator 3.

Extract the archive. From the extracted directory, run `./install.sh` as your desktop user. It requests sudo to install the systemd service for that user. Open Ratash from the applications menu. Closing the Linux window quits the desktop client and leaves the connection running.

To update manually, close the app and run the new archive's installer. To uninstall, run `./install.sh uninstall`. Both actions stop the connection and preserve your profiles and rules.

### Windows preview

Extract the ZIP into an empty folder. Installation requires an administrator account and the default `C:\Program Files` directory. In an elevated PowerShell window under your desktop account, run `.\install.ps1` from the extracted folder. Open Ratash from the Start menu.

Disconnect and quit Ratash before running an updated installer or `.\install.ps1 uninstall`. Your profiles and rules remain in `%LOCALAPPDATA%\ratash`.

### Build a local installer

Use Go 1.27.3 or later and Python 3 on the target platform. Run the matching script from the repository root and find the installer in `dist`.

- **macOS** requires Xcode Command Line Tools and jq. Run `./scripts/package-local-macos.sh`. Local packages are ad hoc signed and lack Apple notarization. Stop TUN before upgrading a local build.
- **Linux** requires curl and jq. Run `./scripts/package-desktop.sh`.
- **Windows** requires PowerShell 7. Run `./scripts/package-windows.ps1`.

## Connect

1. Open Ratash and choose **Add subscription**.
2. Paste an HTTP or HTTPS Clash subscription URL and choose **Add and connect**. Ratash starts routing system traffic and DNS immediately.

Use the connection switch to disconnect or reconnect. Quitting the app leaves an active connection running. If you disconnect, you can still choose a node from the last group for your next connection while the window stays open.

### Nodes and routing rules

In **Proxies**, choose a group and click a node. Use the arrow keys to move around the grid, and press **Return** to select. Click the selected node’s name in the banner to find it in the grid. Select a URL Test group like a node to let it choose automatically. Use the group menu to view its members.

Use **Profiles** to refresh or switch subscriptions. Your first subscription seeds the local rules. After that, **Rules** controls the ordered rules across profiles. Switching or refreshing a subscription preserves your edits.

Right-click a node to add it to **Favorites** for the current group. Click the speedometer to test all eligible nodes in the active profile. Click **Queued** or a latency reading to prioritize an individual test.

Use **Connections** to see which rule and route a request used. In **Logs**, filter or pause entries and open one to copy its details.

On macOS, turn off **Settings → Show menu bar icon** to hide the icon and speeds. Click Ratash in the Dock to reopen the window.

### AI agents and the CLI

You can ask an agent to investigate why a domain uses the wrong proxy and change how it routes. The [Ratash agent skill](skills/ratash/SKILL.md) and `ratash help agent` explain how to do this through the CLI.

1. Follow live Mihomo logs with `ratash logs --follow --json` while you reproduce the issue.
2. Read the rules in matching order with `ratash rule list --json`.
3. Use `ratash rule add`, `ratash rule replace`, or `ratash rule remove` to make the requested change, then repeat the request and check the logs.

### Common commands

```sh
ratash start
ratash profile add 'https://example.com/subscription.yaml'
ratash profile list
ratash profile use '<profile>'
ratash status
ratash status --json
ratash proxy list '<group>' --json
ratash proxy select '<group>' '<node>'
ratash logs --follow
ratash help agent
ratash stop
```

## Updates

Installed copies check GitHub Releases shortly after launch and every six hours while open. Choose **Settings → Check for Updates** to check now.

Desktop-only updates download in the background. Ratash uses a signed patch when available and installs it when you quit. Closing the window to the tray keeps the app open. To use the update immediately, choose **Settings → Restart to Update**. Your connection stays active.

An update to the CLI, service, Mihomo or bundled data requires a full installer. You also need one full update when upgrading from 0.3.0 or earlier, or if the desktop cannot update its own files. Choose **Restart to Update** and approve the administrator prompt. This briefly interrupts an active connection. Ratash attempts to reconnect only if it stopped your connection. Linux requires a graphical polkit agent and `pkexec` for full updates.

If your version has no update button, install a current release once to enable automatic checks.

### Routing data

Ratash includes Country and GeoSite data for offline use. Rules that need ASN or GeoIP in DAT mode require a one-time download from GitHub unless a verified copy is already available. External classical rule providers can require both optional databases.

Ratash checks the databases in use daily. Choose **Settings → Network → Geo data → Update Now** to check sooner. A failed update keeps the previous data. New data takes effect on the next connection or configuration change without interrupting the current connection.

### Manual update on macOS

Quit Ratash from the menu bar before updating. To update a published release, run the following command.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- update
```

## Uninstall on macOS

Quit Ratash from the menu bar, then run the following command. Saved profiles and local rules are preserved.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- uninstall
```
