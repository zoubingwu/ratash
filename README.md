<p align="center">
  <img src="packaging/linux/io.ratash.desktop.png" width="96" alt="">
</p>
<h1 align="center">Ratash</h1>

Ratash is a fast, lightweight native [Mihomo](https://github.com/MetaCubeX/mihomo) client for macOS, Linux, and Windows. It routes traffic and DNS through TUN using Clash rules and leaves system proxy settings unchanged.

Compare node latency in the app or switch nodes from the menu bar or system tray. The CLI shares the app’s profiles and rules, so you or an AI agent can inspect logs, trace a request, and preview a routing change before applying it.

## Download Ratash

| macOS 14+ | Linux · Preview | Windows · Preview |
| --- | --- | --- |
| [Apple silicon (.pkg)](https://github.com/zoubingwu/ratash/releases/latest/download/ratash-aarch64-apple-darwin.pkg) | [x64 (.tar.gz)](https://github.com/zoubingwu/ratash/releases/latest/download/ratash-x86_64-unknown-linux-gnu.tar.gz) · [ARM64 (.tar.gz)](https://github.com/zoubingwu/ratash/releases/latest/download/ratash-aarch64-unknown-linux-gnu.tar.gz) | [x64 (.zip)](https://github.com/zoubingwu/ratash/releases/latest/download/ratash-x86_64-pc-windows-msvc.zip) |

[Installation instructions](#install) · [Latest release](https://github.com/zoubingwu/ratash/releases/latest)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/proxies-dark.png">
  <img src="docs/images/proxies-light.png" alt="Ratash on macOS showing latency for 32 sample nodes with Tokyo 01 selected">
</picture>

## Install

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

- **Proxies** groups selectors by subscription and shows the current node for each group. Choose nodes or test latency across subscriptions without switching profiles.
- **Profiles** manages subscriptions. Choose **Use as base** to select one subscription for settings and rules. All subscriptions still supply nodes and groups. Refreshing a subscription replaces its saved copy after validation.
- **Configuration** shows the applied settings, including ports, DNS, TUN and sniffing. Local settings take priority over the base, which takes priority over defaults.
- **Rules** shows the base subscription and the final rule order. Local YAML rules come first. Ordered CLI edits can insert, replace or remove rules. Exact edits wait for a unique matching rule.
- **Connections** shows which rule and route matched each request. Open **Logs** for details.

<details>
<summary>View Configuration and Connections on macOS with sample data</summary>

**Configuration** shows the ports and DNS settings in effect for the Work profile.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/configuration-dark.png">
  <img src="docs/images/configuration-light.png" alt="Ratash Configuration with mixed port 7890, LAN access off, and DNS in fake-ip mode">
</picture>

**Connections** shows why `docs.example.com` goes through Tokyo 01 while `mail.example.org` connects directly.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/connections-dark.png">
  <img src="docs/images/connections-light.png" alt="Ratash Connections showing the matching domain rules, proxy chains, and transfer totals for sample requests">
</picture>

</details>

## CLI and AI agents

While a request is active, check the matched rule and proxy chain. Replace `github.com` with the host you want to inspect.

```sh
ratash doctor
ratash doctor --host github.com --json
ratash connections list --host github.com --json
ratash route explain github.com
ratash logs --filter github.com --tail 10
ratash proxy groups --json
```

Plain `doctor` checks local health without contacting external sites. On macOS it compares the running Core’s TUN interface with routes to sample addresses, Fake-IP ranges and candidate DNS servers. A split route can be intentional. Check `network.routing`, `network.warnings` and `network.findings` even when `healthy` is true.

Connections and `connections list` show the active connections reported by the running Core. Traffic that bypasses the Core, including direct VPN routes, stays outside this list. Older Supervisors can return only the first 256. Check `truncated` in the CLI to see whether the list is complete.

Ratash uses the local Tailscale client to label known devices and connections to the Tailscale DNS resolver automatically. This works with MagicDNS on or off and leaves DNS and routing settings unchanged. Search by device name or IP, then open a row for the full address, port, matched rule and proxy chain. On macOS, an IPv6 connection without a name can also show the app when its socket matches.

If connections show only IP addresses, check `connection_names` in `doctor`. Open a connection or look at `host_source` in `connections list` to see how Ratash identified its destination. When the sniffed name differs, you can search for either name.

On macOS, `network.dns` reports the Tailscale VPN state and whether its resolver is a default or split DNS candidate. With `--host`, `network.dns.fake_ip` shows whether the sampled answers fall in the Core’s Fake-IP ranges. A real IP can come from a local router, DNS filter or cache. Ratash can still recognize a name through sniffing when the application sends one.

If `tailscale_fake_ip` appears for a device on your tailnet, check that the Tailscale resolver is reachable outside Ratash. For queries handled by the Core, scope both `dns.nameserver-policy` and the Fake-IP exclusion to your exact tailnet suffix. An exclusion alone can send private names to your default DNS server.

Use `--host` with a bare domain to test system DNS and HTTPS. Ratash sends a credential-free HEAD request to `/` for up to two addresses per family and compares an existing local mixed, HTTP or SOCKS listener when available. These requests can expose your IP to the site. A response such as 401 or 403 confirms transport connectivity. It does not confirm application access. If system requests fail outside Ratash and the proxy works, check competing VPN routes and DNS for that host.

An omitted `dns.ipv6` follows the merged `ipv6` setting. Explicit DNS settings take precedence. When either setting disables IPv6, doctor shows any system IPv6 answers without probing those addresses.

**CLI edits now return a preview.** This covers local configuration, rules, node selection and subscription changes. Review the change and any warning about starting or restarting the Core. Only `ratash apply <preflight_id>` commits it. The latest ID works once within five minutes. Use `--dry-run` to check without generating an ID.

For routing changes, preview and apply each run the candidate through a temporary Core with TUN off and outbound traffic bound to the default network interface outside TUN. It checks `api.openai.com`, `github.com`, `www.gstatic.com`, `generativelanguage.googleapis.com`, `api.anthropic.com` and `www.youtube.com` over HTTPS. The sites can see the exit IP. Requests omit credentials, cookies and User-Agent headers at the destination.

**Built-in checks are advisory.** Review failures before applying. You can still repair a configuration if all six fail. To require a particular check on both preview and apply, add `--check-host example.com` to the preview. A new host must return 2xx at its HTTPS root without a redirect. A built-in host keeps its service-specific check. If the required check fails or the isolated trial cannot run, Ratash leaves the configuration unchanged. Successful checks cover only the tested URLs. Applying can still interrupt connections during a Core restart.

To add your own nodes or groups, run `ratash config show --json`. Edit a private copy of the returned `local_path`. Preview the complete file with `ratash config import --stdin --expected-generation "$generation" < draft.yaml`. Use the generation returned by the same read. The local layer survives subscription refreshes and base changes.

See the [Ratash agent skill](skills/ratash/SKILL.md). Run `ratash help agent --json` for the installed command contract or `ratash help agent troubleshooting` for read-only commands.

Choose **Settings → Agent skill → Install** to add the skill to `~/.agents/skills/ratash`. A checkmark confirms that the files match the bundled skill. On macOS and Linux, the skill links to the bundled files. On Windows, Ratash refreshes its copy at startup unless you edited or removed it. Manually copied skills stay untouched.

If your agent uses another directory, link or copy the bundled `ratash` folder there. Find it at `/usr/local/share/ratash/skills/ratash` on macOS and Linux or `C:\Program Files\Ratash\skills\ratash` on Windows. The installer leaves your agent settings alone.

### Investigate an earlier incident

Check the available dates and look for a spike before reading individual messages. These commands also work while disconnected.

```sh
ratash logs status
ratash logs stats --since 24h
ratash logs --since "2026-12-22 14:00" --until "2026-12-22 15:00" --filter github.com
ratash logs --since 7d --level error --limit 100 --json
```

Times use the computer’s local zone unless you supply RFC3339 with an offset. The start is inclusive and the end exclusive. A day in a relative query means 24 hours. History pages run oldest first. Repeat the same fixed interval and filters with `--offset` set to `next_offset` to continue. The default page has up to 256 records. Use `--limit` for up to 2,000, subject to the response byte budget.

Without a time or paging option, `ratash logs` reads recent messages from memory, including Debug. Use `ratash logs --follow` for live output. Add `--json` to any log command. Statistics count messages. One incident may produce several messages or match several categories. Check the reported coverage and gaps before drawing conclusions.

Ratash keeps local logs at Info and above for seven calendar days including today, up to 500 MiB. Run `ratash logs status` to find the directory. Today’s file is plain text. Older days are compressed automatically. Space limits can shorten retention. Files use the time the Supervisor received each event. URLs and common credential fields are redacted before storage. Logs can still contain destinations, Node names and other private information.

```sh
ratash logs config --days 3 --max-mb 100 --minimum warn
ratash logs config --minimum debug
ratash logs config --enabled false
ratash logs config --enabled true --days 7 --max-mb 500 --minimum info
```

Settings apply immediately. Lowering limits can delete older records. Disabling persistence leaves existing files available. `ratash logs clear` permanently deletes the archive and resets loss counters. The live memory buffer remains available.

## Updates and removal

Choose **Settings → Check for Updates**. Desktop updates install on quit without interrupting your connection. On macOS, compatible updates include the CLI and Mihomo. A running connection keeps its current Supervisor and Mihomo until you reconnect. Full updates require administrator approval and briefly interrupt traffic. On Linux, full updates require `pkexec` and a graphical polkit agent.

To uninstall on macOS, quit Ratash from the menu bar and run the command below. Your profiles and local rules are preserved.

```sh
curl -fsSL https://github.com/zoubingwu/ratash/releases/latest/download/install.sh | sh -s -- uninstall
```
