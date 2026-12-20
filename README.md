# Ratash

Ratash is a TUN client for macOS powered by Mihomo. Use the menu bar to check the connection or switch recent nodes. Open the app to manage subscriptions, choose a node, edit routing rules, and inspect connections and logs.

The desktop app is in preview for macOS 14 or later on Apple Silicon and Intel. It uses TUN capture and rule-based routing. Your system proxy settings stay unchanged.

## Install

For the desktop preview, open the Ratash installer package for your Mac. It installs Ratash in Applications, the command-line tools, Mihomo, offline Geo data, and the privileged service needed for TUN. Installation requires administrator access.

To build the preview from a checkout on your Mac, use a current stable Rust toolchain, Xcode Command Line Tools, and `jq`. Run the following command and open the resulting `.pkg` in `dist`. Local preview packages are ad-hoc signed and have no Apple notarization.

```sh
./scripts/package-local-macos.sh
```

The command below installs the latest published release. Until the first desktop release, it installs the command-line version.

```sh
curl -fsSL https://ratash.zoubingwu.com/install.sh | sh
```

## Use

1. Open Ratash from Applications. Choose **Start Ratash** if it is stopped. With an existing active profile, starting Ratash resumes TUN.
2. For a new setup, choose **Add subscription**, paste an HTTP or HTTPS Clash subscription URL, and confirm **Add and enable TUN**. This routes system traffic and DNS through Mihomo.
3. In **Proxies**, choose a group and click a node. Press **⌘F** to search, use the arrow keys to move around the grid, and press **Return** to select. The crosshair beside the sort button jumps to the selected node. Click **Queued** or a latency reading to prioritize a test for that node. Automatic groups choose their own nodes.
4. Use **Profiles** to refresh or switch subscriptions. Your first subscription seeds the local rules. After that, **Rules** controls the ordered rules across profiles. Switching or refreshing a subscription preserves your edits.

Use **Connections** to see which rule and route a request used. In **Logs**, filter or pause entries and open one to copy its details.

Closing the window leaves Ratash in the menu bar. Quitting the app leaves the connection running. Choose **Stop TUN** in the menu bar to stop capture. Reopening the app leaves a stopped connection off.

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
curl -fsSL https://ratash.zoubingwu.com/install.sh | sh -s -- update
```

## Uninstall

Quit Ratash from the menu bar, then run the following command. Saved profiles and local rules are preserved.

```sh
curl -fsSL https://ratash.zoubingwu.com/install.sh | sh -s -- uninstall
```
