# Desktop comparison

## Incremental Node updates

Ratash 0.2.5 on an Apple M1 Pro with 32 GiB of RAM, macOS 15.7.3, a 980 × 748 point window at 2× scale and 10,000 Nodes. Native Shell is `a516f05`. MyGo polling is `d0aad32`. MyGo push is `9ce9f3e` paired with the new V1 operation from `6b5433f`. All clients used ad hoc signed arm64 bundles and a private synthetic Supervisor. Only the desktop process was measured. Each cell comes from one timeline per build and scenario. Treat small differences and launch peaks as single observations. Percentages use unrounded values.

### Steady catalog over 48 seconds

Sampling started half a second after the selected Node appeared. A traffic reading arrived every second. After the initial 79 pages, both polling clients read the same 10,000 Nodes four more times.

| Desktop metric | NSH | MyGo polling | MyGo push | vs. polling | vs. NSH |
| --- | ---: | ---: | ---: | ---: | ---: |
| Node pages after startup | 316 | 316 | 0 | -100.0% | -100.0% |
| Interrupt wakeups/s | 9.25 | 26.58 | 13.12 | -50.6% | +41.9% |
| Mean CPU (% of one core) | 2.775 | 0.644 | 0.593 | -7.8% | -78.6% |
| Median physical footprint (MiB) | 59.42 | 60.34 | 60.38 | +0.1% | +1.6% |
| Median RSS (MiB) | 143.88 | 102.73 | 104.95 | +2.2% | -27.1% |
| Peak footprint since launch (MiB) | 62.38 | 70.96 | 82.74 | +16.6% | +32.6% |

MyGo removed four bursts of catalog IPC. Average interrupt wakeups fell by half relative to polling and remained above Native Shell. Median physical footprint hardly moved. MyGo still stores the complete current group for filtering, selection and sorting. The peak includes launch and graphics buffers, so eliminating subsequent reads cannot guarantee a lower peak.

### Continuous Delay Probes over 48 seconds

The fixture reported 32 probes in flight. On each one-second tick it advanced through the catalog in batches of 32, changed the delays and observation timestamps in the affected page, and delivered those same readings to the opted-in stream. The first batch included the selected Node. Most subsequent updates were outside the visible grid. Every client received the same traffic cadence. This measures foreground handling of synthetic results. It excludes actual network probes and Supervisor CPU.

| Desktop metric | NSH | MyGo polling | MyGo push | vs. polling | vs. NSH |
| --- | ---: | ---: | ---: | ---: | ---: |
| Node pages after startup | 1,896 | 1,896 | 0 | -100.0% | -100.0% |
| Interrupt wakeups/s | 11.79 | 92.05 | 20.89 | -77.3% | +77.2% |
| Mean CPU (% of one core) | 6.254 | 2.088 | 0.657 | -68.5% | -89.5% |
| Median physical footprint (MiB) | 59.26 | 97.60 | 60.67 | -37.8% | +2.4% |
| Median RSS (MiB) | 153.15 | 125.33 | 105.46 | -15.9% | -31.1% |
| Peak footprint since launch (MiB) | 65.11 | 110.58 | 93.75 | -15.2% | +44.0% |

The default sort keeps the same row order. On macOS, offscreen readings can wait for the next foreground operation, coalesced by Node ID. Changing a visible card or the banner requires an immediate update. Latency sorting can move offscreen rows into view and bypasses this optimization. A separate fixture changed the selected delay from 72 to 999 ms. The banner and card both updated with the request count still at 79. A new snapshot ID and then closing and reopening the window each added one 79-page baseline. A legacy V1 rejection restored polling in a separate 32-Node run.

### Tray over 24 seconds

The window closed half a second after the first card appeared. Sampling started two seconds later with menu bar speeds disabled. The peak column still includes the open window.

| Desktop metric | NSH | MyGo polling | MyGo push | vs. polling | vs. NSH |
| --- | ---: | ---: | ---: | ---: | ---: |
| Node pages after startup | 0 | 0 | 0 | — | — |
| Interrupt wakeups/s | 1.29 | 0.75 | 0.67 | -11.1% | -48.4% |
| Mean CPU (% of one core) | 0.140 | 0.031 | 0.027 | -14.2% | -80.9% |
| Median physical footprint (MiB) | 32.78 | 39.46 | 37.88 | -4.0% | +15.5% |
| Median RSS (MiB) | 130.38 | 102.98 | 103.03 | +0.0% | -21.0% |
| Peak footprint since launch (MiB) | 66.27 | 70.28 | 81.78 | +16.4% | +23.4% |

### Launch and navigation

These medians cover four fresh launches per app in alternating order after one discarded warmup each. The run skipped the steady sampling intervals and reopened Proxies 250 ms after closing Settings. It used a stable catalog. Window appearance and the first usable card are separate milestones.

| Milestone (ms) | NSH | MyGo push |
| --- | ---: | ---: |
| Window on screen | 174.6 | 200.9 |
| Last Node page sent | 155.0 | 41.9 |
| Selected card on screen | 259.0 | 213.7 |
| CPU through first card | 331.4 | 195.1 |
| Rules | 129.6 | 87.0 |
| Profiles | 40.6 | 42.1 |
| Connections | 84.7 | 66.2 |
| Logs | 57.6 | 66.1 |
| Settings | 55.5 | 60.2 |
| Reopen Proxies | 118.4 | 145.5 |
| CPU through Settings | 860.5 | 506.6 |

### Build and release costs

The signed macOS desktop executables were 37,540,384 bytes for NSH, 11,146,912 for MyGo polling and 11,163,456 for MyGo push. The push client grew by 16,544 bytes and was 70.3% smaller than NSH. The full installer also includes the shared service, CLI, Core and Geo data.

A local `python3 -B mygo/build.py darwin/arm64` run with Go 1.27.3 and an empty `GOCACHE` took 8.34 seconds. Repeating it with that cache took 1.11 seconds. Both runs included icon generation, bundle assembly, ad hoc signing and verification. Modules were already downloaded. Each measurement used one run.

The [v0.2.5 release](https://github.com/zoubingwu/ratash/actions/runs/50752032062/job/156617106342) took 14 minutes 53 seconds. Its macOS input job took 10 minutes 36 seconds, including 1 minute 54 seconds for the root Rust executable and two NSH build steps of 1 minute 47 seconds and 5 minutes 38 seconds. Those two steps account for 7 minutes 25 seconds on that run's critical path. Other platform jobs ran concurrently, including Windows at 5 minutes 20 seconds. Release signing, notarization, verification and publication remain separate. The local foreground timings cannot predict the complete duration on a hosted runner. Release automation still packages NSH. Routine push and pull request checks still target the Rust package.

### Reproducing the push comparison

Use the macOS preparation steps at the end of this document. Provide an independently built polling app from `d0aad32` to include all three clients.

```sh
previous=/path/to/polling/Ratash.app
python3 -B mygo/bench/compare.py --timeline 48 --nodes 10000 --previous "$previous"
python3 -B mygo/bench/compare.py --timeline 48 --nodes 10000 --previous "$previous" --probes
python3 -B mygo/bench/compare.py --timeline 24 --nodes 10000 --previous "$previous" --tray
python3 -B mygo/bench/compare.py --runs 4 --seconds 0 --nodes 10000
```

The observer writes the three time series to `target/mygo/timeline-10000.json`, `target/mygo/probes-10000.json` and `target/mygo/tray-10000.json`. The polling runs below predate the new operation.

## Earlier polling comparison

Ratash 0.2.5 on an Apple M1 Pro with 32 GiB of RAM, macOS 15.7.3 and a 980 × 748 point window at 2× scale. NSH is revision `a516f05` using Native Shell 0.10.1. The two MyGo builds are `fce6fe8` (before) and `d0aad32` (after), both using Go 1.27.3 and MyGo 0.11.1. All three arm64 bundles were ad hoc signed with the hardened runtime.

## Proxies over 48 seconds

A six-second sample ends before the first scheduled catalog refresh. This separate run kept each client on Proxies for 48 seconds with 10,000 Nodes, starting 0.5 seconds after the selected card appeared. Each app received one traffic event per second. All three read 316 additional pages after the initial load, covering four complete 79-page refreshes. The fixture held the Node data constant. Each client was measured once in this test. The last two columns compare the new MyGo build with its predecessor and with NSH. Smaller values are better for every metric here.

| Metric | NSH | MyGo before | MyGo after | vs. previous | vs. NSH |
| --- | ---: | ---: | ---: | ---: | ---: |
| Median physical footprint (MiB) | 55.78 | 61.72 | 60.57 | -1.9% | +8.6% |
| Peak footprint since launch (MiB) | 63.27 | 87.91 | 70.86 | -19.4% | +12.0% |
| Mean CPU (% of one core) | 2.424 | 0.744 | 0.666 | -10.6% | -72.5% |
| Mean interrupt wakeups/s | 9.48 | 57.38 | 23.58 | -58.9% | +148.8% |
| Median wakeups in seconds without page requests | 9.00 | 9.50 | 8.00 | -15.8% | -11.1% |
| Wakeups in the four refresh seconds | 55 | 2156 | 619 | -71.3% | +1025.5% |

The four one-second intervals containing catalog reads accounted for 2,156 of 2,755 wakeups in the previous build, compared with 619 of 1,132 in the new one. These counts include every interrupt wakeup in those intervals. The quiet median excludes them. The 48-second mean includes them. The scheduler and macOS graphics stack can still wake the process in seconds without page reads, including during initial buffer release. The median of those seconds does not represent the overall rate.

## Tray over 24 seconds

Each process started on Proxies and closed the window 0.5 seconds after the selected card appeared. Sampling began two seconds later, with menu bar speeds disabled. The fixture sent one traffic event per second, and all three clients made zero Node page requests during the sample. This test isolates tray idle after a single visit to Proxies. The navigation test below closes the window after visiting all six pages.

| Metric | NSH | MyGo before | MyGo after | vs. previous | vs. NSH |
| --- | ---: | ---: | ---: | ---: | ---: |
| Median physical footprint (MiB) | 34.80 | 44.64 | 39.92 | -10.6% | +14.7% |
| Mean CPU (% of one core) | 0.155 | 0.042 | 0.027 | -36.4% | -82.7% |
| Mean interrupt wakeups/s | 1.37 | 5.21 | 0.71 | -86.4% | -48.5% |

## What changed

- Each Node refresh covers all pages. The macOS worker now waits on the local socket directly for each short request. This reduces scheduler activity during a burst of reads. It still checks the socket owner, caps frames, enforces a deadline and interrupts pending work on cancellation. Changes to Delay Probe results are detected even when the snapshot ID stays the same.
- Node and rule pages decode into bounded regions of the new catalog after the first page supplies its size. The previous catalog stays read-only during a refresh. Unchanged pages still require the expected request ID and a matching response body. With the same snapshot ID, changing the selected Node latency from 72 to 999 ms in a separate fixture run updated the card and header on the next refresh.
- When the catalog arrives early, the app can decode the selected scene and flags before the window is ready. It uses the result only if the appearance matches. Window creation does not wait for a late response. Reopening starts a new subscription and an independent catalog read while the window opens. The macOS login item query runs off the UI thread.
- On macOS a native reader keeps the latest traffic and connection readings while the window is hidden and the menu bar shows no speeds. It checks request identity, sequence and freshness. Lifecycle events, partial frames and unexpected changes go through the ordinary stream decoder. Enabling speeds keeps per-event delivery. Reopening requests a fresh snapshot.
- Only the macOS foreground package and MyGo API wrappers disable compiler inlining. The renderer, runtime and JSON decoder retain their normal optimizations. The signed executable changed from 11,161,280 to 11,146,912 bytes. NSH was 37,540,384 bytes.

## Launch, navigation and tray

Each timing and memory value is the median of six fresh process launches with warm system caches. A complete warmup for each app was discarded and launch order alternated by round. NSH and MyGo after are paired runs. MyGo before uses the six earlier runs of that revision on the same machine. Both 48-second and 24-second tests above were rerun for all three builds. Both change columns refer to the 10,000-Node workload. The 32-Node run skipped the steady sampling intervals.

| Metric | Unit | NSH 10k | MyGo before 10k | MyGo after 10k | vs. previous | vs. NSH | NSH 32 | MyGo after 32 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Desktop executable | MiB | 35.80 | 10.64 | 10.63 | -0.1% | -70.3% | 35.80 | 10.63 |
| Application bundle | MiB | 37.06 | 11.76 | 11.75 | -0.1% | -68.3% | 37.06 | 11.75 |
| First IPC request | ms | 85.2 | 9.3 | 9.4 | +1.4% | -89.0% | 92.1 | 9.3 |
| Last Node page sent | ms | 153.2 | 43.6 | 42.4 | -2.8% | -72.3% | 99.2 | 10.2 |
| Window on screen | ms | 162.6 | 192.3 | 203.7 | +5.9% | +25.2% | 170.8 | 181.6 |
| Selected card on screen | ms | 245.8 | 204.2 | 216.3 | +5.9% | -12.0% | 232.1 | 194.4 |
| CPU through first card | ms | 327.4 | 197.4 | 195.7 | -0.8% | -40.2% | 233.3 | 165.3 |
| Last rule page sent | ms | 89.0 | 51.0 | 50.9 | -0.3% | -42.9% | 84.2 | 41.1 |
| Rules | ms | 126.4 | 90.9 | 86.6 | -4.8% | -31.5% | 134.5 | 88.5 |
| Profiles | ms | 39.0 | 53.5 | 64.8 | +21.2% | +66.2% | 45.7 | 73.6 |
| Connections | ms | 87.5 | 56.3 | 65.4 | +16.2% | -25.2% | 79.4 | 49.8 |
| Logs | ms | 61.6 | 53.6 | 66.4 | +23.8% | +7.8% | 50.5 | 46.3 |
| Settings | ms | 49.5 | 98.7 | 61.6 | -37.7% | +24.4% | 60.6 | 61.9 |
| Reopen Proxies | ms | 139.0 | 135.0 | 133.4 | -1.2% | -4.0% | 47.7 | 128.4 |
| CPU through Settings | ms | 987.1 | 566.8 | 526.2 | -7.2% | -46.7% | 719.6 | 444.2 |
| Proxies CPU | % | 1.938 | 0.781 | 0.550 | -29.5% | -71.6% | — | — |
| Proxies interrupt wakeups | /s | 9.16 | 39.04 | 21.06 | -46.1% | +130.0% | — | — |
| Tray CPU | % | 0.183 | 0.051 | 0.050 | -1.0% | -72.7% | — | — |
| Tray interrupt wakeups | /s | 1.83 | 5.75 | 1.75 | -69.6% | -4.5% | — | — |
| Proxies RSS after 0.5 s | MiB | 132.09 | 115.96 | 109.55 | -5.5% | -17.1% | 110.81 | 102.05 |
| Proxies footprint after 0.5 s | MiB | 60.09 | 86.52 | 70.94 | -18.0% | +18.1% | 40.83 | 63.75 |
| Steady Proxies RSS | MiB | 131.02 | 109.57 | 104.41 | -4.7% | -20.3% | — | — |
| Steady Proxies footprint | MiB | 54.58 | 59.54 | 60.06 | +0.9% | +10.0% | — | — |
| Rules footprint | MiB | 71.13 | 102.03 | 96.86 | -5.1% | +36.2% | 60.38 | 105.60 |
| Profiles footprint | MiB | 71.10 | 102.71 | 98.84 | -3.8% | +39.0% | 59.21 | 109.00 |
| Connections footprint | MiB | 75.21 | 104.11 | 100.05 | -3.9% | +33.0% | 62.42 | 110.00 |
| Logs footprint | MiB | 78.39 | 104.73 | 100.37 | -4.2% | +28.0% | 64.55 | 110.16 |
| Settings footprint | MiB | 80.79 | 105.91 | 101.46 | -4.2% | +25.6% | 66.85 | 110.71 |
| Peak footprint before reopen | MiB | 81.26 | 105.96 | 101.57 | -4.1% | +25.0% | 67.19 | 110.96 |
| Tray RSS | MiB | 164.68 | 121.44 | 115.52 | -4.9% | -29.9% | — | — |
| Tray footprint | MiB | 46.28 | 49.01 | 47.58 | -2.9% | +2.8% | — | — |

Window appearance and the first usable card are separate milestones. The six-second interval includes release of idle renderer resources and ends before the first periodic catalog read. See the full timeline above for steady operation across multiple reads.

At 10,000 Nodes, MyGo showed its first card before NSH even though the window appeared later. It used less CPU and RSS while carrying a higher physical footprint through the page sequence. The launch, Profiles, Connections and Logs medians increased relative to the earlier MyGo measurements. Settings took less time after moving the login check to a worker. With 32 Nodes, a quick reopen took 128.4 ms in MyGo and 47.7 ms in NSH.

## Back-to-back MyGo check

To check how much of the difference depends on the run, both MyGo builds also ran back to back with 10,000 Nodes, one discarded warmup each and six rounds in alternating order. This test used the same observer with zero steady sampling time. It reopened the window after 250 ms. These medians describe rapid navigation. They are independent of the six-second results above.

| Metric (ms) | MyGo before | MyGo after | Change |
| --- | ---: | ---: | ---: |
| Window on screen | 218.8 | 202.1 | -7.6% |
| Selected card on screen | 229.8 | 214.0 | -6.9% |
| Rules | 86.3 | 91.3 | +5.8% |
| Profiles | 76.2 | 46.9 | -38.4% |
| Connections | 55.4 | 55.1 | -0.5% |
| Logs | 69.1 | 65.7 | -4.8% |
| Settings | 110.6 | 51.6 | -53.4% |
| Reopen Proxies | 108.4 | 121.0 | +11.6% |
| CPU through Settings | 493.3 | 486.6 | -1.4% |

Settings improved in both comparisons. The direction changed for the first card, Profiles, Rules and reopening. These timings are sensitive to the workload and launch conditions. During rapid navigation the median footprint 0.5 seconds after the first card fell from 86.70 to 70.66 MiB, but the peak through Settings rose from 113.73 to 117.85 MiB.

## Variability

These ranges cover all six samples including outliers. Page timings include window capture polling and compositor scheduling. Small differences can change direction with system load.

| 10,000 Nodes | NSH range | MyGo before range | MyGo after range |
| --- | ---: | ---: | ---: |
| Window on screen (ms) | 140.3–172.3 | 180.0–220.5 | 186.5–223.8 |
| Selected card on screen (ms) | 235.1–257.9 | 190.5–235.4 | 199.4–242.2 |
| Rules (ms) | 121.5–142.6 | 84.0–108.7 | 77.0–106.5 |
| Profiles (ms) | 34.9–46.2 | 18.4–80.7 | 41.9–77.6 |
| Connections (ms) | 76.2–102.4 | 40.1–67.4 | 50.9–92.5 |
| Logs (ms) | 45.2–76.4 | 36.0–91.7 | 58.9–90.5 |
| Settings (ms) | 39.5–62.9 | 63.8–143.4 | 37.0–72.1 |
| Reopen Proxies (ms) | 132.4–155.2 | 117.4–171.8 | 117.4–154.9 |
| Proxies CPU (%) | 1.584–2.148 | 0.596–0.829 | 0.511–0.654 |
| Proxies interrupt wakeups (/s) | 8.98–9.65 | 26.23–49.10 | 13.82–30.97 |
| Tray CPU (%) | 0.158–0.226 | 0.042–0.073 | 0.042–0.084 |
| Tray interrupt wakeups (/s) | 1.66–2.33 | 4.83–7.33 | 1.16–2.00 |
| Steady Proxies footprint (MiB) | 53.66–55.21 | 58.99–60.53 | 59.47–60.82 |
| Peak footprint before reopen (MiB) | 80.42–82.38 | 105.30–107.57 | 101.05–104.41 |
| Tray footprint (MiB) | 45.77–47.96 | 45.22–55.71 | 44.32–49.35 |

## Repeated window use

A separate run kept each process alive for 24 visits to Proxies with 10,000 Nodes. The observer closed the window 250 ms after the selected card appeared and reopened it immediately except at the checkpoints below. Each checkpoint allowed 2.1 seconds for cleanup. The last row adds eight more seconds with the window closed. These are individual observations, independent of the six-run medians above.

| Close count | NSH RSS (MiB) | MyGo RSS (MiB) | NSH footprint (MiB) | MyGo footprint (MiB) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 129.27 | 102.86 | 32.21 | 39.19 |
| 4 | 177.91 | 114.72 | 40.44 | 47.14 |
| 8 | 220.88 | 120.28 | 45.10 | 48.50 |
| 12 | 244.50 | 129.22 | 44.33 | 49.43 |
| 16 | 265.77 | 129.66 | 45.02 | 51.22 |
| 20 | 274.95 | 130.19 | 44.89 | 63.93 |
| 24 | 284.33 | 130.50 | 45.32 | 64.14 |
| 24 + 8 s | 283.92 | 130.17 | 44.97 | 52.68 |

In the new MyGo run the footprint dropped from 64.14 MiB at the last checkpoint to 52.68 MiB after eight more seconds. The previous run ended at 64.38 MiB. NSH ended at 44.97 MiB. The two memory measures account for shared pages and graphics differently. A short sequence of window cycles cannot establish long-term stability or a leak.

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
python3 -B mygo/bench/compare.py --timeline 24 --nodes 10000 --tray
```

The observer writes timing samples and medians to `target/mygo/comparison-10000.json` and `target/mygo/comparison-32.json`. It writes window cycles, Proxies and tray timelines to `window-cycles-10000.json`, `timeline-10000.json` and `tray-10000.json` in the same directory. To include the previous revision, build `fce6fe8` separately and append `--previous /path/to/previous/Ratash.app` to each timeline command. The screenshot run saves one PNG per page and client. The fixture requires no installed CLI, network capture, login item changes or installer run.
