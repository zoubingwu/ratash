# Desktop comparison

Ratash 0.2.5 on an Apple M1 Pro with 32 GiB of RAM, macOS 15.7.3 and a 980 × 748 point window. The reference was built from revision `a516f05` with Native Shell 0.10.1. The independent desktop was built from `fdc4961` using Go 1.27.3 and MyGo 0.11.1. Both arm64 bundles were ad hoc signed with the hardened runtime.

Each timing and memory value in the first table is the median of six fresh process launches with warm system caches. A complete warmup for each app was discarded and launch order alternated by round. Negative changes mean a smaller number for MyGo. Every change is relative to NSH at 10,000 Nodes. The 32-Node run skipped the steady sampling intervals.

| Metric | Unit | NSH 10k | MyGo 10k | Change | NSH 32 | MyGo 32 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Desktop executable | MiB | 35.80 | 10.90 | -69.5% | 35.80 | 10.90 |
| Application bundle | MiB | 37.06 | 12.02 | -67.6% | 37.06 | 12.02 |
| First IPC request | ms | 91.1 | 9.8 | -89.3% | 93.0 | 9.2 |
| Last Node page sent | ms | 165.1 | 48.0 | -70.9% | 100.5 | 10.0 |
| Window on screen | ms | 155.6 | 210.9 | +35.6% | 159.1 | 202.7 |
| Selected card on screen | ms | 251.6 | 224.8 | -10.6% | 235.3 | 216.7 |
| CPU through first card | ms | 332.3 | 196.0 | -41.0% | 239.9 | 164.3 |
| Last rule page sent | ms | 97.7 | 50.9 | -47.9% | 92.6 | 43.8 |
| Rules | ms | 137.5 | 83.4 | -39.4% | 144.2 | 81.5 |
| Profiles | ms | 48.7 | 41.4 | -15.0% | 54.2 | 37.8 |
| Connections | ms | 82.1 | 69.4 | -15.5% | 75.8 | 31.3 |
| Logs | ms | 67.3 | 60.0 | -10.8% | 41.5 | 60.5 |
| Settings | ms | 62.6 | 106.9 | +70.8% | 54.3 | 80.3 |
| Reopen Proxies | ms | 146.9 | 109.4 | -25.6% | 55.4 | 97.7 |
| CPU through Settings | ms | 1050.5 | 598.4 | -43.0% | 760.9 | 474.8 |
| Proxies CPU | % | 2.777 | 1.195 | -57.0% | — | — |
| Proxies interrupt wakeups | /s | 10.5 | 84.9 | +709.4% | — | — |
| Tray CPU | % | 0.172 | 0.052 | -69.5% | — | — |
| Tray interrupt wakeups | /s | 2.1 | 5.5 | +164.0% | — | — |
| Proxies RSS after 0.5 s | MiB | 133.53 | 119.54 | -10.5% | 110.84 | 111.25 |
| Proxies footprint after 0.5 s | MiB | 61.43 | 90.54 | +47.4% | 41.17 | 82.26 |
| Steady Proxies RSS | MiB | 133.19 | 120.45 | -9.6% | — | — |
| Steady Proxies footprint | MiB | 54.64 | 97.43 | +78.3% | — | — |
| Rules footprint | MiB | 71.07 | 107.88 | +51.8% | 61.30 | 103.05 |
| Profiles footprint | MiB | 71.54 | 108.78 | +52.1% | 61.23 | 105.00 |
| Connections footprint | MiB | 75.76 | 109.99 | +45.2% | 63.81 | 106.39 |
| Logs footprint | MiB | 78.54 | 111.14 | +41.5% | 66.51 | 107.57 |
| Settings footprint | MiB | 80.93 | 112.03 | +38.4% | 68.82 | 108.56 |
| Peak footprint before reopen | MiB | 81.22 | 112.11 | +38.0% | 69.19 | 108.60 |
| Tray RSS | MiB | 167.46 | 121.72 | -27.3% | — | — |
| Tray footprint | MiB | 46.32 | 53.17 | +14.8% | — | — |

## Variability

The ranges below cover all six samples, including outliers. Page timings use a window capture poll and include compositor scheduling. Small differences within these ranges can change direction with system load.

| 10,000 Nodes | NSH range | MyGo range |
| --- | ---: | ---: |
| Window on screen (ms) | 144.4–320.2 | 201.7–237.9 |
| Selected card on screen (ms) | 230.1–400.8 | 215.6–251.3 |
| Rules (ms) | 118.3–154.9 | 75.4–113.9 |
| Reopen Proxies (ms) | 113.0–160.1 | 82.1–150.6 |
| Proxies CPU (%) | 2.326–3.595 | 1.026–1.508 |
| Tray CPU (%) | 0.135–0.178 | 0.031–0.437 |
| Steady Proxies footprint (MiB) | 54.19–57.47 | 96.58–100.74 |
| Tray footprint (MiB) | 46.16–48.02 | 47.22–54.30 |

## Repeated window use

A separate run kept each process alive for 24 visits to Proxies with 10,000 Nodes. The observer closed the window 250 ms after the selected card appeared and reopened it immediately except at the checkpoints below. Each checkpoint allowed 2.1 seconds for cleanup. The last row adds eight more seconds with the window closed. These are individual observations, independent of the six-run medians above.

| Close count | NSH RSS (MiB) | MyGo RSS (MiB) | NSH footprint (MiB) | MyGo footprint (MiB) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 128.11 | 111.44 | 33.58 | 43.05 |
| 4 | 179.78 | 129.30 | 40.71 | 66.55 |
| 8 | 216.98 | 130.11 | 45.05 | 53.16 |
| 12 | 238.67 | 130.77 | 45.38 | 70.50 |
| 16 | 259.80 | 131.70 | 46.57 | 60.78 |
| 20 | 271.19 | 132.12 | 47.33 | 74.49 |
| 24 | 280.84 | 132.47 | 47.25 | 65.28 |
| 24 + 8 s | 280.45 | 132.69 | 46.91 | 65.57 |

RSS increased less in MyGo. Its physical footprint varied across checkpoints and ended higher than NSH. This short run cannot establish long-term memory stability or a leak.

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
```

The observer writes each sample, medians and run options to `target/mygo/comparison-10000.json` and `target/mygo/comparison-32.json`. The window test writes `target/mygo/window-cycles-10000.json`. The screenshot run also saves one PNG for each page and client in that directory. No installed CLI, network capture, login item modification or installer run is required.
