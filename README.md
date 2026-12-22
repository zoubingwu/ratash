<p align="center">
  <img src="packaging/linux/io.ratash.desktop.png" width="96" alt="">
</p>
<h1 align="center">Ratash</h1>

Ratash is a native proxy client for macOS, Linux, and Windows powered by [Mihomo](https://github.com/MetaCubeX/mihomo). It routes traffic and DNS through TUN using Clash rules and leaves system proxy settings unchanged.

Compare node latency in the app or switch nodes from the menu bar or system tray. The CLI shares the app’s profiles and rules, so you or an AI agent can trace a request and fix its route.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/proxies-dark.png">
  <img src="docs/images/proxies-light.png" alt="Ratash on macOS showing latency for 32 sample nodes with Tokyo 01 selected">
</picture>

## Install

Download the installer for your platform from the [latest release](https://github.com/zoubingwu/ratash/releases/latest). Files starting with `ratash-desktop-` are for automatic updates.

### Install on macOS

On Apple silicon with macOS 14 or later, open the signed and notarized `.pkg` and approve the administrator prompt. You can also install from Terminal.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh
```

<details>
<summary>Linux and Windows previews</summary>

Both previews are unsigned. Installation and live TUN capture still need verification.

**Linux (x64 or ARM64)** requires systemd and GTK 3. For the tray, install Ayatana AppIndicator 3 or AppIndicator 3. Extract the matching `.tar.gz` and run `./install.sh` as your desktop user. It requests sudo to install the service. To uninstall, run `./install.sh uninstall`.

**Windows (x64)** requires an administrator account and the default `C:\Program Files` directory. Extract the ZIP into an empty folder and run `.\install.ps1` in elevated PowerShell under your desktop account. Disconnect and quit before upgrading or running `.\install.ps1 uninstall`.

</details>

## Connect

Choose **Add subscription**, paste an HTTP or HTTPS Clash subscription URL, then choose **Add and connect**. Routing starts immediately. **Quitting the app leaves the connection running.** Ratash remembers Connect and retries if the Core becomes unavailable. After a reboot, open Ratash to reconnect or enable **Settings → Open at login**. Disconnect stops retries and keeps Ratash disconnected across launches. The CLI shares this preference through `ratash start`, `ratash restart` and `ratash stop`.

- **Proxies** lets you select a node, test latency, or right-click a node to add it to Favorites.
- **Profiles** lets you refresh or switch subscriptions. Ratash reapplies your **Rules** edits to each subscription’s latest rules. Edits that depend on a specific rule wait until that exact rule appears once. Ratash skips additions and replacements that would duplicate an existing rule.
- **Connections** shows which rule and route matched each request. Open **Logs** for details.

## CLI and AI agents

While a request is active, check the matched rule and proxy chain. Replace `github.com` with the host you want to inspect.

```sh
ratash doctor
ratash route explain github.com
ratash logs --filter github.com --tail 10
ratash proxy groups --json
```

**CLI edits now return a preview.** This covers rule edits, node selection and adding, refreshing or switching profiles. Review the change and any warning about starting or restarting the Core. Only `ratash apply <preflight_id>` commits it. The latest ID works once within five minutes. Use `--dry-run` to check without generating an ID.

Before switching routes, both preview and apply require HTTPS checks to `api.openai.com`, `github.com` and `www.gstatic.com` through a temporary Core with TUN disabled. Add `--check-host example.com` to test one more host. A failed check leaves the current configuration in place. A successful check cannot guarantee uninterrupted traffic during a restart.

See the [Ratash agent skill](skills/ratash/SKILL.md). Run `ratash help agent --json` for the installed command contract or `ratash help agent troubleshooting` for read-only commands.

Choose **Settings → Agent skill → Install** to add the skill to `~/.agents/skills/ratash`. A checkmark confirms that the files match the bundled skill. On macOS and Linux, the skill links to the bundled files. On Windows, Ratash refreshes its copy at startup unless you edited or removed it. Manually copied skills stay untouched.

If your agent uses another directory, link or copy the bundled `ratash` folder there. Find it at `/usr/local/share/ratash/skills/ratash` on macOS and Linux or `C:\Program Files\Ratash\skills\ratash` on Windows. The installer leaves your agent settings alone.

## Updates and removal

Choose **Settings → Check for Updates**. Desktop updates install on quit without interrupting your connection. Full updates require administrator approval and briefly interrupt traffic. On Linux, full updates require `pkexec` and a graphical polkit agent.

To uninstall on macOS, quit Ratash from the menu bar and run the command below. Your profiles and local rules are preserved.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- uninstall
```
