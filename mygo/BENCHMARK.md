# Desktop comparison

Ratash 0.2.5 on an Apple M1 Pro with 32 GiB of RAM, macOS 15.7.3 and a 980 × 748 point window at 2× scale. NSH is revision `a516f05` using Native Shell 0.10.1. The two MyGo builds are `fdc4961` (before) and `fce6fe8` (after), both using Go 1.27.3 and MyGo 0.11.1. All three arm64 bundles were ad hoc signed with the hardened runtime.

## Proxies over 48 seconds

A six-second sample ends before the first scheduled catalog refresh. This separate run kept each client on Proxies for 48 seconds with 10,000 Nodes, starting 0.5 seconds after the selected card appeared. Every client received one traffic event per second and fetched all 79 Node pages in seconds 10, 20, 30 and 40. The fixture held the Node data constant. Each column represents one run. Changes compare the two MyGo builds.

| Metric | NSH | MyGo before | MyGo after | Change |
| --- | ---: | ---: | ---: | ---: |
| Median physical footprint (MiB) | 58.69 | 105.75 | 61.28 | -42.1% |
| Peak footprint since launch (MiB) | 62.61 | 108.27 | 87.19 | -19.5% |
| Mean CPU (% of one core) | 2.798 | 1.406 | 0.695 | -50.6% |
| Mean interrupt wakeups/s | 9.23 | 168.23 | 45.64 | -72.9% |
| Median wakeups in seconds without page requests | 8.50 | 71.00 | 10.00 | -85.9% |
| Wakeups in the four refresh seconds | 60 | 4379 | 1572 | -64.1% |

In the optimized client, 1,572 of 2,191 wakeups (71.7%) occurred in the four seconds that included catalog requests. The full-run average remained 4.95 times NSH. The median of the other 44 seconds describes quiet periods only. The counts include all process activity in those intervals.

## Where the overhead went

- The original MyGo client requested a window frame on each status tick. Frame logs showed about one presentation per second. That kept resetting the two-second idle timer in the MyGo Metal renderer. At 1960 × 1496 pixels, a single four-byte surface takes 11.2 MiB. In separate macOS `footprint` samples, IOSurface went from about 34 to 11 MiB and IOAccelerator graphics from 14 to 3.4 MiB. The Go heap still held about 14 MiB after collection.
- Suppressing the frame alone in a diagnostic build brought footprint down to about 59 MiB but still produced about 70 interrupt wakeups/s. Instrumenting the Go scheduler in a temporary build showed bursts of short `sysmon` sleeps around native main-thread callbacks. These diagnostic builds were excluded from the tables.
- The macOS client now sends a bounded snapshot to AppKit for the clock, transfer rates, connection count and chart. Stable ticks skip the Go main-thread callback and window presentation. Layout changes, navigation, stream interruptions and actions still go through the foreground model. While the window is open, two decoded source images stay available for the next frame after Metal releases its textures.
- Each refresh still reads every page. A matching request header and an identical response body allow reuse of the validated page. Snapshot IDs alone cannot detect new Delay Probe results. In a separate window test, changing the selected Node from 72 to 999 ms with the same snapshot ID updated both its card and the header on the next refresh. Workloads that change many pages will get less reuse.

## Launch, navigation and tray

Each timing and memory value is the median of six fresh process launches with warm system caches. A complete warmup for each app was discarded and launch order alternated by round. NSH and MyGo after are paired runs. MyGo before uses the original six runs on the same machine. Changes compare MyGo after with MyGo before at 10,000 Nodes. The 32-Node run skipped the steady sampling intervals.

| Metric | Unit | NSH 10k | MyGo before 10k | MyGo after 10k | Change | NSH 32 | MyGo after 32 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Desktop executable | MiB | 35.80 | 10.90 | 10.64 | -2.4% | 35.80 | 10.64 |
| Application bundle | MiB | 37.06 | 12.02 | 11.76 | -2.2% | 37.06 | 11.76 |
| First IPC request | ms | 85.8 | 9.8 | 9.3 | -5.1% | 84.1 | 9.1 |
| Last Node page sent | ms | 154.9 | 48.0 | 43.6 | -9.1% | 90.9 | 9.9 |
| Window on screen | ms | 159.1 | 210.9 | 192.3 | -8.8% | 164.8 | 183.7 |
| Selected card on screen | ms | 240.4 | 224.8 | 204.2 | -9.2% | 226.9 | 194.2 |
| CPU through first card | ms | 323.9 | 196.0 | 197.4 | +0.7% | 225.7 | 162.7 |
| Last rule page sent | ms | 87.7 | 50.9 | 51.0 | +0.3% | 87.0 | 51.5 |
| Rules | ms | 124.3 | 83.4 | 90.9 | +9.1% | 139.9 | 96.8 |
| Profiles | ms | 44.8 | 41.4 | 53.5 | +29.3% | 40.6 | 52.6 |
| Connections | ms | 85.5 | 69.4 | 56.3 | -18.9% | 84.7 | 44.0 |
| Logs | ms | 62.6 | 60.0 | 53.6 | -10.6% | 55.6 | 52.7 |
| Settings | ms | 63.4 | 106.9 | 98.7 | -7.7% | 53.0 | 98.5 |
| Reopen Proxies | ms | 146.5 | 109.4 | 135.0 | +23.5% | 60.2 | 113.1 |
| CPU through Settings | ms | 974.1 | 598.4 | 566.8 | -5.3% | 720.9 | 448.1 |
| Proxies CPU | % | 2.119 | 1.195 | 0.781 | -34.6% | — | — |
| Proxies interrupt wakeups | /s | 9.24 | 84.93 | 39.04 | -54.0% | — | — |
| Tray CPU | % | 0.180 | 0.052 | 0.051 | -3.8% | — | — |
| Tray interrupt wakeups | /s | 2.00 | 5.50 | 5.75 | +4.5% | — | — |
| Proxies RSS after 0.5 s | MiB | 131.87 | 119.54 | 115.96 | -3.0% | 110.43 | 107.91 |
| Proxies footprint after 0.5 s | MiB | 59.71 | 90.54 | 86.52 | -4.4% | 40.38 | 78.60 |
| Steady Proxies RSS | MiB | 130.93 | 120.45 | 109.57 | -9.0% | — | — |
| Steady Proxies footprint | MiB | 53.63 | 97.43 | 59.54 | -38.9% | — | — |
| Rules footprint | MiB | 69.28 | 107.88 | 102.03 | -5.4% | 60.45 | 101.93 |
| Profiles footprint | MiB | 69.52 | 108.78 | 102.71 | -5.6% | 59.31 | 102.55 |
| Connections footprint | MiB | 74.29 | 109.99 | 104.11 | -5.3% | 62.04 | 103.17 |
| Logs footprint | MiB | 77.39 | 111.14 | 104.73 | -5.8% | 64.32 | 104.21 |
| Settings footprint | MiB | 79.39 | 112.03 | 105.91 | -5.5% | 65.66 | 104.92 |
| Peak footprint before reopen | MiB | 80.09 | 112.11 | 105.96 | -5.5% | 66.85 | 105.12 |
| Tray RSS | MiB | 164.38 | 121.72 | 121.44 | -0.2% | — | — |
| Tray footprint | MiB | 45.52 | 53.17 | 49.01 | -7.8% | — | — |

The short Proxies sample includes the one-time release of idle graphics buffers and Go heap cleanup. Rapid navigation keeps the renderer active, so the full navigation peak remains higher than NSH. Tray wakeups did not improve. Window appearance and the first usable selected card are separate milestones. The medians for Rules, Profiles and reopening Proxies increased compared with the previous MyGo run.

## Variability

These ranges cover all six samples including outliers. Page timings include window capture polling and compositor scheduling. Small differences can change direction with system load.

| 10,000 Nodes | NSH range | MyGo before range | MyGo after range |
| --- | ---: | ---: | ---: |
| Window on screen (ms) | 142.5–178.5 | 201.7–237.9 | 180.0–220.5 |
| Selected card on screen (ms) | 235.4–262.1 | 215.6–251.3 | 190.5–235.4 |
| Rules (ms) | 109.6–134.9 | 75.4–113.9 | 84.0–108.7 |
| Reopen Proxies (ms) | 142.6–159.3 | 82.1–150.6 | 117.4–171.8 |
| Proxies CPU (%) | 1.886–2.256 | 1.026–1.508 | 0.596–0.829 |
| Proxies interrupt wakeups (/s) | 8.82–9.48 | 82.29–103.56 | 26.23–49.10 |
| Tray CPU (%) | 0.167–0.195 | 0.031–0.437 | 0.042–0.073 |
| Tray interrupt wakeups (/s) | 1.67–2.16 | 5.00–8.33 | 4.83–7.33 |
| Steady Proxies footprint (MiB) | 52.00–53.78 | 96.58–100.74 | 58.99–60.53 |
| Peak footprint before reopen (MiB) | 78.56–80.56 | 111.10–119.55 | 105.30–107.57 |
| Tray footprint (MiB) | 44.58–47.77 | 47.22–54.30 | 45.22–55.71 |

## Repeated window use

A separate run kept each process alive for 24 visits to Proxies with 10,000 Nodes. The observer closed the window 250 ms after the selected card appeared and reopened it immediately except at the checkpoints below. Each checkpoint allowed 2.1 seconds for cleanup. The last row adds eight more seconds with the window closed. These are individual observations, independent of the six-run medians above.

| Close count | NSH RSS (MiB) | MyGo RSS (MiB) | NSH footprint (MiB) | MyGo footprint (MiB) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 127.69 | 108.47 | 32.86 | 44.27 |
| 4 | 177.39 | 118.38 | 39.97 | 52.02 |
| 8 | 218.25 | 120.30 | 47.21 | 55.63 |
| 12 | 243.73 | 121.31 | 46.86 | 57.39 |
| 16 | 262.16 | 124.02 | 46.58 | 57.24 |
| 20 | 271.45 | 124.47 | 46.27 | 61.03 |
| 24 | 283.91 | 131.91 | 46.38 | 64.55 |
| 24 + 8 s | 283.50 | 131.58 | 45.92 | 64.38 |

Repeated window use still left a higher physical footprint in MyGo, even though its RSS ended lower. In a separate instrumented run, Go heap allocation after a forced collection was 2.50 MiB after the first close and 2.57 MiB after the 24th. Both samples had seven goroutines. Live Go objects alone do not account for the extra footprint. The cause of the remaining difference is unresolved. This short run cannot establish long-term stability or a leak.

## What was measured

- Each launch uses a fresh temporary home and a private Unix socket. The same deterministic fixture serves 32 or 10,000 Nodes, 100 Profiles, 20,000 rules, 256 connections, a 500-line starting log tail and one traffic update per second. The fixture precomputes list pages before launch.
- The clock starts immediately before process creation. A window counts when its frame is listed by the window server. The first card counts when the selected tile is visible after the last page was sent. List delivery includes request and inter-page processing. A complete list can be virtualized without painting every item.
- Navigation starts with the accessibility menu action. Window-only captures poll for the first rule, active Profile badge, first connection, first log message or Settings heading. Reopen starts with the Proxies menu action while the last window is closed. The observer waits about 4 ms between polls plus capture time.
- The large run samples Proxies for six seconds after a 0.5 second settling period. It waits two seconds after closing the window and samples the tray for six more seconds. Speeds in the menu bar are off. The short run reopens after 0.25 seconds. These are different workloads.
- CPU is process user and system time from macOS process resource usage, converted with the Mach timebase. One busy core is 100%. CPU through Settings includes the Proxies dwell. Interrupt wakeups count kernel events, including bursts within one status refresh.
- RSS includes resident shared pages. Physical footprint is the macOS accounting charge to the process. It can include graphics allocations absent from RSS. Peak footprint is the process lifetime high-water mark sampled before reopening. Neither metric measures all WindowServer costs.
- Bundle sizes sum regular file lengths. They exclude the shared CLI, Supervisor, privileged service, Mihomo, Geo data, release signing and installer compression. Only desktop processes were timed. Results give no estimate of packet throughput, sustained frame rate, battery life or Linux and Windows runtime performance.

## Reproduce on macOS

Use a light appearance with an unobstructed desktop. The observer requires existing Accessibility and screen capture access and a macOS release that exports the window capture API. It targets only the launched fixture PID. Keep both apps outside installation paths.

Run from the repository root with the normal NSH build prerequisites, Python 3, Xcode command line tools and Go.

```sh
python3 mygo/build.py
scripts/desktop-macos.sh build
mkdir -p target/mygo/nsh
ditto target/desktop/Ratash.app target/mygo/nsh/Ratash.app
python3 -B mygo/bench/compare.py --runs 6 --seconds 6 --nodes 10000
python3 -B mygo/bench/compare.py --runs 6 --seconds 0 --nodes 32 --screenshots
python3 -B mygo/bench/compare.py --cycles 24 --nodes 10000
python3 -B mygo/bench/compare.py --timeline 48 --nodes 10000
```

The observer writes each sample, medians and run options to `target/mygo/comparison-10000.json` and `target/mygo/comparison-32.json`. The window test writes `target/mygo/window-cycles-10000.json`. The timeline writes `target/mygo/timeline-10000.json` with one sample per second for the two current bundles. To collect the earlier MyGo series, build `fdc4961` in a separate directory and use its bundle as the MyGo input to the current observer. Save each result before the next run. The screenshot run also saves one PNG for each page and client in that directory. No installed CLI, network capture, login item modification or installer run is required.
