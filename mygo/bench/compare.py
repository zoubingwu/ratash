"""Compare packaged macOS apps on identical synthetic Supervisor traffic."""
import argparse
import ctypes as ct
import json
import os
import plistlib
import platform
from pathlib import Path
import statistics
import subprocess
import tempfile
import time

from fixture import Fixture, WORK

NOW = time.perf_counter
APPS = {"mygo": WORK / "Ratash.app"}
EXE = Path("Contents/MacOS/Ratash")


def observer():
    dylib = WORK / "window.dylib"
    subprocess.run(["clang", "-O2", "-fobjc-arc", "-dynamiclib", "-framework", "Cocoa",
                    Path(__file__).with_name("window.m"), "-o", dylib], check=True)
    lib = ct.CDLL(str(dylib))
    lib.press.restype = ct.c_double
    return lib


def measure(lib, pid):
    values = (ct.c_double * 5)()
    if not lib.usage(pid, values):
        raise RuntimeError("The fixture process stopped")
    return list(values)


def wait(ready):
    deadline = NOW() + 10
    while NOW() < deadline:
        value = ready()
        if value:
            if value == -1:
                raise RuntimeError("Window capture unavailable")
            return value
        time.sleep(.004)
    raise RuntimeError("Presentation deadline exceeded")


def observe(lib, server, pid, kind, seconds, screenshots):
    result = {}

    def sample(label):
        cpu, rss, physical, wake, peak = measure(lib, pid)
        result["peak_footprint_mib"] = peak
        result[label + "_rss_mib"] = rss
        result[label + "_footprint_mib"] = physical
        return NOW(), cpu, wake

    def screenshot(label):
        if screenshots:
            subprocess.run(["screencapture", "-o", "-x", "-l", str(wid),
                            WORK / f"{kind}-{label}.png"], check=True)

    def press(label):
        start = lib.press(pid, label.encode())
        if start == 0:
            raise RuntimeError(f"Could not invoke {label} on fixture PID {pid}")
        return start

    started = server.launched
    wid = wait(lambda: lib.findWindow(pid))
    result["window_ms"] = (NOW() - started) * 1000
    wait(lambda: server.ends.get("proxy_list_page"))
    wait(lambda: lib.painted(wid, 0))
    result["cards_ms"] = (NOW() - started) * 1000
    result["first_ipc_ms"] = (server.events[0][0] - started) * 1000
    result["nodes_ipc_ms"] = (server.ends["proxy_list_page"] - started) * 1000
    result["startup_cpu_ms"] = measure(lib, pid)[0] * 1000
    time.sleep(.5)
    screenshot("proxies")
    time0, cpu0, wake0 = sample("grid")
    if seconds:
        time.sleep(seconds)
        t, cpu, wake = sample("steady")
        result["cpu_percent"] = 100 * (cpu - cpu0) / (t - time0)
        result["wakeups_per_s"] = (wake - wake0) / (t - time0)
    start = press("Rules")
    wait(lambda: server.ends.get("rule_list_page"))
    wait(lambda: lib.painted(wid, 1))
    result["rules_ms"] = (NOW() - start) * 1000
    result["rules_ipc_ms"] = (server.ends["rule_list_page"] - start) * 1000
    time.sleep(.25)
    screenshot("rules")
    sample("rules")
    pages = [("Profiles", "profile_list_page"), ("Connections", "subscribe_status"),
             ("Logs", "log_tail"), ("Settings…", None)]
    for index, (page, op) in enumerate(pages, start=2):
        pos = len(server.events)
        start = press(page)
        if op:
            wait(lambda: any(name == op for _, name, _ in server.events[pos:]))
        wait(lambda: lib.painted(wid, index))
        label = page.lower().strip("…")
        result[label + "_ms"] = (NOW() - start) * 1000
        time.sleep(.25)
        screenshot(label)
        sample(label)
    result["cycle_cpu_ms"] = measure(lib, pid)[0] * 1000
    press("Close Window")
    wait(lambda: lib.findWindow(pid) == 0)
    time.sleep(2 if seconds else .25)
    time0, cpu0, wake0 = sample("hidden")
    if seconds:
        time.sleep(seconds)
        t, cpu, wake = sample("tray")
        result["tray_cpu_percent"] = 100 * (cpu - cpu0) / (t - time0)
        result["tray_wakeups_per_s"] = (wake - wake0) / (t - time0)
    start = press("Proxies")
    wid = wait(lambda: lib.findWindow(pid))
    wait(lambda: lib.painted(wid, 0))
    result["reopen_ms"] = (NOW() - start) * 1000
    return {key: round(value, 3) for key, value in result.items()}


def timeline(lib, server, pid, seconds, tray=False):
    """Capture one-second intervals on Proxies or with the window closed."""
    wid = wait(lambda: lib.findWindow(pid))
    wait(lambda: server.ends.get("proxy_list_page") and lib.painted(wid, 0))
    time.sleep(.5)
    if tray:
        if not lib.press(pid, b"Close Window"):
            raise RuntimeError("Could not close the fixture window")
        wait(lambda: lib.findWindow(pid) == 0)
        time.sleep(2)
    samples = []
    start = previous = NOW()
    first_cpu, _, _, first_wake, _ = measure(lib, pid)
    cpu, wake = first_cpu, first_wake
    offset = len(server.events)
    for second in range(1, seconds + 1):
        time.sleep(max(0, start + second - NOW()))
        current, rss, physical, wakes, peak = measure(lib, pid)
        now = NOW()
        end = len(server.events)
        pages = sum(op == "proxy_list_page" for _, op, _ in server.events[offset:end])
        samples.append(dict(second=second, pages=pages, cpu_percent=100 * (current - cpu) / (now - previous),
                            wakeups=wakes - wake, rss_mib=rss, footprint_mib=physical))
        previous, cpu, wake, offset = now, current, wakes, end
    return dict(samples=samples, seconds=previous - start, peak_mib=peak,
                cpu_percent=100 * (cpu - first_cpu) / (previous - start),
                wakeups_per_s=(wake - first_wake) / (previous - start),
                median_footprint_mib=statistics.median(s["footprint_mib"] for s in samples))


def window_cycles(lib, pid, count):
    """Keep the process and tray alive across a burst of closes and reopens."""
    samples = []
    for cycle in range(1, count + 1):
        if cycle > 1 and not lib.press(pid, b"Proxies"):
            raise RuntimeError("Could not reopen Proxies")
        wid = wait(lambda: lib.findWindow(pid))
        wait(lambda: lib.painted(wid, 0))
        time.sleep(.25)
        if not lib.press(pid, b"Close Window"):
            raise RuntimeError("Could not close the fixture window")
        wait(lambda: lib.findWindow(pid) == 0)
        if cycle in (1, count) or cycle % 4 == 0:
            time.sleep(2.1)
            _, rss, physical, _, peak = measure(lib, pid)
            samples.append(dict(cycle=cycle, rss_mib=rss, footprint_mib=physical, peak_mib=peak))
    time.sleep(8)
    _, rss, physical, _, _ = measure(lib, pid)
    return dict(samples=samples, final_rss_mib=rss, final_footprint_mib=physical)


def run(lib, kind, count, seconds, screenshots, cycles=0, duration=0, tray=False, probes=False):
    with tempfile.TemporaryDirectory(dir="/tmp") as home, Fixture(Path(home), count) as server:
        server.probing = probes
        env = dict(os.environ, HOME=home, CFFIXED_USER_HOME=home, RATASH_STATE_DIR=home)
        with (WORK / f"{kind}.log").open("wb") as log:
            server.launched = NOW()
            p = subprocess.Popen([APPS[kind] / EXE], cwd=home, env=env, stdout=log, stderr=log)
            try:
                if duration:
                    return timeline(lib, server, p.pid, duration, tray)
                if cycles:
                    return window_cycles(lib, p.pid, cycles)
                return observe(lib, server, p.pid, kind, seconds, screenshots)
            except Exception:
                print(kind, p.poll(), len(server.events), server.events[-3:], server.ends)
                raise
            finally:
                p.terminate()
                try:
                    p.wait(3)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--nodes", type=int, choices=[32, 10000], default=10000)
    parser.add_argument("--seconds", type=float, default=5)
    parser.add_argument("--screenshots", action="store_true")
    parser.add_argument("--legacy", metavar="APP", help="Compare with a previous Native Shell bundle")
    parser.add_argument("--previous", metavar="APP", help="Compare with an earlier MyGo bundle")
    parser.add_argument("--tray", action="store_true", help="Record the timeline after closing Proxies")
    parser.add_argument("--probes", action="store_true", help="Change 32 Node readings per second on Proxies")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--timeline", type=int, default=0, metavar="SECONDS",
                      help="Observe Proxies or the tray in one-second intervals")
    mode.add_argument("--cycles", type=int, default=0,
                      help="Run a separate window retention test instead of timing page navigation")
    args = parser.parse_args()
    if not 0 <= args.timeline <= 600:
        parser.error("Choose up to 600 seconds for the timeline")
    if args.tray and not args.timeline:
        parser.error("--tray requires --timeline")
    if args.probes and (not args.timeline or args.tray):
        parser.error("--probes requires a visible Proxies timeline")
    for kind, app in (("before", args.previous), ("nsh", args.legacy)):
        if app:
            path = Path(app).resolve()
            if not (path / EXE).is_file() or path == Path("/Applications/Ratash.app"):
                parser.error("Use a built Ratash.app outside the installation path")
            APPS[kind] = path
    if not 0 <= args.cycles <= 1000:
        parser.error("Choose up to 1000 window cycles")
    if args.runs < 1 or not 0 <= args.seconds <= 600:
        parser.error("Choose at least one run and a sampling interval of 0 to 600 seconds")
    versions = {kind: plistlib.loads((app / "Contents/Info.plist").read_bytes())["CFBundleShortVersionString"]
                for kind, app in APPS.items()}
    lib = observer()
    if args.cycles or args.timeline:
        results = {k: run(lib, k, args.nodes, 0, False, args.cycles, args.timeline, args.tray, args.probes) for k in APPS}
        for kind in APPS:
            results[kind]["version"] = versions[kind]
        name = "timeline" if args.timeline else "window-cycles"
        if args.tray:
            name = "tray"
        elif args.probes:
            name = "probes"
        path = WORK / f"{name}-{args.nodes}.json"
        path.write_text(json.dumps(results, indent=2) + "\n")
        print(path)
        return
    # Pay first-launch code verification and font cache costs for both clients.
    for kind in APPS:
        run(lib, kind, args.nodes, 0, False)
    results = {k: [] for k in APPS}
    for i in range(args.runs):
        for kind in list(APPS)[::1 if i % 2 == 0 else -1]:
            result = run(lib, kind, args.nodes, args.seconds, args.screenshots and i == 0)
            print(kind, result, flush=True)
            results[kind].append(result)
    medians = {}
    for kind, runs in results.items():
        app = APPS[kind]
        med = {k: statistics.median(r[k] for r in runs) for k in runs[0]}
        med["binary_bytes"] = (app / EXE).stat().st_size
        med["bundle_bytes"] = sum(p.stat().st_size for p in app.rglob("*") if p.is_file())
        medians[kind] = med
    report = dict(version=versions["mygo"], versions=versions, macos=platform.mac_ver()[0], arch=platform.machine(),
                  options=vars(args), medians=medians, samples=results)
    (WORK / f"comparison-{args.nodes}.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(medians, indent=2))


if __name__ == "__main__":
    main()
