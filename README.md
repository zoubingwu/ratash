# Ratash

Ratash is a TUN client for macOS powered by Mihomo. Use the menu bar to check the connection or switch recent nodes. Open the app to manage subscriptions, choose a node, edit routing rules, and inspect connections and logs.

Ratash supports macOS 14 or later on Apple Silicon and Intel. It uses TUN capture and rule-based routing. Your system proxy settings stay unchanged.

## Install

Download the [latest signed and notarized installer](https://github.com/zoubingwu/ratash/releases/latest) for your Mac. Choose `aarch64` for Apple Silicon or `x86_64` for Intel. Open the package to install Ratash in Applications, the command-line tools, Mihomo, offline Geo data, and the privileged service needed for TUN. Installation requires administrator access.

You can also install the latest release from Terminal. The script selects the package for your Mac and verifies its checksum and signing identity before requesting administrator access.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh
```

To build a local preview from a checkout, use a current stable Rust toolchain, Xcode Command Line Tools, and `jq`. Open the resulting `.pkg` in `dist`. Local preview packages are ad-hoc signed and have no Apple notarization.

```sh
./scripts/package-local-macos.sh
```

## Use

1. Open Ratash from Applications. Choose **Connect** if it is stopped. The switch below the Ratash logo controls the whole connection. When the sidebar is hidden, the switch moves to the top bar.
2. For a new setup, choose **Add subscription**, paste an HTTP or HTTPS Clash subscription URL, and confirm **Add and connect**. This routes system traffic and DNS through Mihomo.
3. In **Proxies**, choose a group and click a node. Press **⌘F** to search, use the arrow keys to move around the grid, and press **Return** to select. Click the selected node’s name in the banner to find it in the grid. Automatic groups choose their own nodes.
4. Use **Profiles** to refresh or switch subscriptions. Your first subscription seeds the local rules. After that, **Rules** controls the ordered rules across profiles. Switching or refreshing a subscription preserves your edits.

Right-click a node to add it to **Favorites** for the current group. Click the speedometer to test all eligible nodes in the active profile. Click **Queued** or a latency reading to prioritize an individual test.

Use **Connections** to see which rule and route a request used. In **Logs**, filter or pause entries and open one to copy its details.

Closing the window leaves Ratash in the menu bar. Quitting the app leaves the connection running. Choose **Disconnect** in the menu bar to stop capture. While the window stays open, you can pick a node from the last group for your next connection. Reopening the app leaves a stopped connection off.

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

## Update

Quit Ratash from the menu bar before updating. For a local preview package, stop TUN before opening the new installer. To update a published release, run the following command.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- update
```

## Uninstall

Quit Ratash from the menu bar, then run the following command. Saved profiles and local rules are preserved.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- uninstall
```
