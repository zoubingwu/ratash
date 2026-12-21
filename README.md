# Ratash

Ratash is a native TUN client for macOS, Linux and Windows, powered by Mihomo. Use the menu bar or system tray to check the connection or switch recent nodes. Open the app to manage subscriptions, choose a node, edit routing rules, and inspect connections and logs.

The signed release requires macOS 14 or later on Apple silicon. Linux and Windows are experimental previews. Installation and live TUN capture on those platforms still need verification. Ratash uses TUN capture and rule-based routing. Your system proxy settings stay unchanged.

## Install on macOS

Download the [signed and notarized Apple silicon installer](https://github.com/zoubingwu/ratash/releases/latest) ending in `aarch64-apple-darwin.pkg`. Open the package to install Ratash in Applications, the command-line tools, Mihomo, offline Geo data, and the privileged service needed for TUN. Installation requires administrator access.

You can also install the latest release from Terminal. The script selects the package for your Mac and verifies its checksum and signing identity before requesting administrator access.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh
```

To build a local preview from a checkout, use Go 1.27.3 or later, Python 3, Xcode Command Line Tools and `jq`. Open the resulting `.pkg` in `dist`. Local preview packages are ad-hoc signed and have no Apple notarization.

```sh
./scripts/package-local-macos.sh
```

## Linux preview

Download the unsigned `linux-gnu.tar.gz` for x86-64 or ARM64 from [GitHub Releases](https://github.com/zoubingwu/ratash/releases/latest). You need systemd and GTK 3. The tray uses Ayatana AppIndicator 3 or AppIndicator 3.

To build from source, use Go 1.27.3 or later, Python 3, curl and jq on a matching Linux host.

```sh
./scripts/package-desktop.sh
```

Extract the downloaded archive or the matching `.tar.gz` from `dist`. From the extracted directory, run `./install.sh` as your desktop user. It requests sudo to install the systemd service for that user. Open Ratash from the applications menu and choose **Connect**. Closing the Linux window quits the desktop client and leaves the connection running.

To update manually, close the app and run the new archive's installer. To uninstall, run `./install.sh uninstall`. Both actions stop the connection and preserve your profiles and rules.

## Windows preview

Download the `x86_64-pc-windows-msvc.zip` from [GitHub Releases](https://github.com/zoubingwu/ratash/releases/latest) and extract it into an empty folder.

To build from source on x64 Windows, use Go 1.27.3 or later, Python 3 and PowerShell 7. Run `./scripts/package-windows.ps1` to create the ZIP in `dist`.

This unsigned preview requires an administrator account and the default `C:\Program Files` directory. In an elevated PowerShell window under your desktop account, run `.\install.ps1` from the extracted folder. Open Ratash from the Start menu and choose **Connect**.

Disconnect and quit Ratash before running an updated installer or `.\install.ps1 uninstall`. Your profiles and rules remain in `%LOCALAPPDATA%\ratash`.

## Use

1. Open Ratash from Applications. Choose **Connect** if it is stopped. The switch below the Ratash logo controls the whole connection.
2. For a new setup, choose **Add subscription**, paste an HTTP or HTTPS Clash subscription URL, and confirm **Add and connect**. This routes system traffic and DNS through Mihomo.
3. In **Proxies**, choose a group and click a node. Use the arrow keys to move around the grid, and press **Return** to select. Click the selected node’s name in the banner to find it in the grid. Select a URL Test group like a node to let it choose automatically. Use the group menu to view its members.
4. Use **Profiles** to refresh or switch subscriptions. Your first subscription seeds the local rules. After that, **Rules** controls the ordered rules across profiles. Switching or refreshing a subscription preserves your edits.

Right-click a node to add it to **Favorites** for the current group. Click the speedometer to test all eligible nodes in the active profile. Click **Queued** or a latency reading to prioritize an individual test.

Use **Connections** to see which rule and route a request used. In **Logs**, filter or pause entries and open one to copy its details.

On macOS, turn off **Settings → Show menu bar icon** to hide the icon and speeds. Click Ratash in the Dock to reopen the window. Quitting the app leaves the connection running. Use the connection switch to stop capture. While the window stays open, you can pick a node from the last group for your next connection. Reopening the app leaves a stopped connection off.

### Command line

The app and the CLI share the same profiles, selection, and rules. Each `ratash status` invocation prints one snapshot.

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

Quit Ratash from the menu bar before updating. For a local preview package, stop TUN before opening the new installer. To update a published release, run the following command.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- update
```

## Uninstall on macOS

Quit Ratash from the menu bar, then run the following command. Saved profiles and local rules are preserved.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- uninstall
```
