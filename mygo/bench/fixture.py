"""A private, read-only V1 Supervisor fixture shared by both packaged clients."""
import hashlib
import json
import math
from pathlib import Path
import socketserver
import struct
import threading
import time
import uuid

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / "target/mygo"
PLACES = [
    '🇭🇰  Hong Kong 01',
    '🇭🇰  Hong Kong 02',
    '🇯🇵  Tokyo 01',
    '🇯🇵  Tokyo 02',
    '🇸🇬  Singapore 01',
    '🇸🇬  Singapore 02',
    '🇺🇸  San Francisco',
    '🇺🇸  Los Angeles',
    '🇨🇦  Vancouver',
    '🇬🇧  London',
    '🇨🇭  Zurich',
    '🇳🇱  Amsterdam',
    '🇯🇵  Osaka',
    '🇰🇷  Seoul',
    '🇹🇼  Taipei',
    '🇹🇭  Bangkok',
    '🇲🇾  Kuala Lumpur',
    '🇻🇳  Hanoi',
    '🇮🇩  Jakarta',
    '🇮🇳  Mumbai',
    '🇦🇺  Sydney',
    '🇳🇿  Auckland',
    '🇺🇸  Seattle',
    '🇺🇸  New York',
    '🇨🇦  Toronto',
    '🇩🇪  Frankfurt',
    '🇫🇷  Paris',
    '🇮🇹  Milan',
    '🇸🇪  Stockholm',
    '🇫🇮  Helsinki',
    '🇪🇸  Madrid',
    '🇵🇹  Lisbon',
]
DELAYS = [42, 58, 72, 85, 63, 102, 188, 202, 197, 286, 304, 259, 81, 67, 53, 98, 118, 79, 124, 158, 188, 231, 179, 215, 218, 243, 281, 290, 234, 198, 320, 291]
GROUP = dict(id="group_v1_" + "1" * 64, name="Primary", proxy_type="Selector", selectable=True)
PROFILE = dict(id=str(uuid.UUID(int=123)), name="Work")


def now():
    return time.time_ns() // 1_000_000


def node(i):
    return dict(id="node_v1_" + hashlib.sha256(str(i).encode()).hexdigest(),
                name=PLACES[i % len(PLACES)] + (f" · {i}" if i >= len(PLACES) else ""),
                member_kind="node", source={"kind": "core"}, candidate_ids=[],
                proxy_type=["Trojan", "VLESS", "Shadowsocks", "Trojan", "Hysteria2", "VMess"][i % 6],
                availability="available", selected=i == 2, delay_ms=DELAYS[i % len(DELAYS)],
                sampled_at_unix_ms=now() - 2000, freshness="stale" if i == 11 else "fresh",
                probe_status="succeeded")


def rule(i):
    name = f"site-{i}.example"
    return dict(index=i, rule_string=f"DOMAIN,{name},Primary", rule_type="DOMAIN",
                payload=name, params=[], policy_target="Primary", policy_target_validation="valid")


def profile(i):
    return dict(id=str(uuid.UUID(int=i + 123)), name="Work" if i == 0 else f"Personal {i}",
                subscription_url="https://subscriptions.example/path", active=i == 0,
                refresh_state="fresh", last_success_at_unix_ms=now() - 300000,
                next_refresh_at_unix_ms=now() + 3300000)


def traffic(i):
    return dict(state="fresh", sampled_at_unix_ms=now(),
                upload_bytes_per_second=round(205000 + 145000 * math.sin(i * .9)),
                download_bytes_per_second=round(2750000 + 1450000 * math.sin(i * .42)
                                                + 920000 * math.cos(i * 2.3)))


def snapshot(server, full):
    flows = [dict(id=str(i), network="tcp", host=f"api-{i}.example.com",
                  destination_ip="192.0.2.41", destination_port="443", chains=["Tokyo 01", "Primary"],
                  rule="DomainSuffix", rule_payload="example.com", upload_bytes=73421,
                  download_bytes=3640121) for i in range(256)] if full else []
    return dict(supervisor=dict(lifecycle="ready", started_at_unix_ms=server.started,
                                uptime_seconds=5, health_reasons=[]),
                core=dict(lifecycle="ready", pid=1234, instance_generation=1,
                          restart=dict(pending=False, attempts=0, backoff_ms=0)),
                tun=dict(requested=True, capable=True, effective=True), active_profile=PROFILE,
                primary_proxy_group=GROUP["name"], selected_node=GROUP["selected_node"],
                traffic=traffic(1), connection_count=256, connections=flows,
                runtime_generation=1, apply_state="idle",
                probe_queue=dict(active_node_count=server.count, queue_depth=0, in_flight_count=32 if server.probing else 0,
                                 overloaded=False, estimated_full_pass_duration_ms=0, stale_node_count=1),
                stream_health=dict(traffic="healthy", connections="healthy", logs="healthy"))


def encoded(v):
    return json.dumps(v, separators=(",", ":"), ensure_ascii=False).encode()


class Handler(socketserver.StreamRequestHandler):
    def handle(self):
        try:
            size = struct.unpack(">I", self.rfile.read(4))[0]
            if size > 262144:
                return
            req = json.loads(self.rfile.read(size))
            op, payload = req["operation"], req["payload"]
            head = encoded(dict(protocol_version=1, request_id=req["request_id"]))[:-1]
            server = self.server
            server.events.append((time.perf_counter(), op, payload.get("nodes_offset", payload.get("offset", 0))))

            def send(body):
                frame = head + b"," + body[1:]
                self.wfile.write(struct.pack(">I", len(frame)) + frame)

            if op in ("subscribe_summary", "subscribe_status", "subscribe_proxies"):
                data = snapshot(server, op == "subscribe_status")
                last = None
                for i in range(1, 3601):
                    item = dict(sequence=i, timestamp_unix_ms=now())
                    if i == 1:
                        item.update(kind="snapshot", snapshot=data)
                    else:
                        item.update(kind="event", event={"traffic": traffic(i)})
                        if server.probing:
                            server.advance_probes(i - 2)
                        update = server.proxy_update
                        if op == "subscribe_proxies" and update is not last:
                            item["event"]["proxy_update"] = last = update
                    send(encoded(dict(stream="status", item=item)))
                    if server.done.wait(1):
                        return
            elif op == "log_tail":
                start = payload.get("after_sequence") or 0
                end = 500 if not start else start + 10
                entries = [dict(sequence=i, timestamp_unix_ms=now(), level="info", source="stdout",
                                message=f"[TCP] api-{i}.example.com:443 using Primary")
                           for i in range(start + 1, end + 1)]
                send(encoded(dict(data=dict(records=entries, latest_sequence=end,
                                            sequence_horizon=end, gap=False, dropped_total=0))))
            elif op in server.pages:
                offset = payload.get("nodes_offset", payload.get("offset"))
                send(server.pages[op][offset])
                if offset + 128 >= server.total[op]:
                    server.ends[op] = time.perf_counter()
            else:
                send(encoded(dict(error=dict(code="operation_unavailable",
                                             message="Read-only fixture.", retryable=False))))
        except (BrokenPipeError, ConnectionResetError, struct.error):
            pass


class Fixture(socketserver.ThreadingUnixStreamServer):
    daemon_threads = True

    def __init__(self, root, count=10000):
        super().__init__(str(root / "supervisor.sock"), Handler)
        self.done = threading.Event()
        self.count = count
        self.probing = False
        self.proxy_update = dict(snapshot_id=1, probe_generation=1, nodes=[])
        self.events, self.ends, self.pages, self.total = [], {}, {}, {}
        GROUP["selected_node"] = {k: node(2)[k] for k in ("id", "name")}
        for kind, total, make in (("proxy", count, node), ("rule", 20000, rule),
                                  ("profile", 100, profile)):
            op = kind + "_list_page"
            self.total[op] = total
            table = self.pages[op] = {}
            for offset in range(0, total, 128):
                rows = [make(i) for i in range(offset, min(offset + 128, total))]
                if kind == "proxy":
                    data = dict(snapshot_id=1, group=GROUP, groups_total=1,
                                groups_offset=int(offset > 0), groups=[] if offset else [GROUP],
                                nodes_total=total, nodes_offset=offset, nodes=rows)
                elif kind == "rule":
                    data = dict(total=total, offset=offset, revision=1, initialized=True, rules=rows)
                else:
                    data = dict(snapshot_id=1, total=total, offset=offset, profiles=rows)
                table[offset] = encoded(dict(data=dict(output=kind + "_page", data=data)))
        self.started = now()
        threading.Thread(target=self.serve_forever, args=(.05,), daemon=True).start()

    def advance_probes(self, batch):
        """Update the same 32 readings for paginated and streaming clients."""
        start = batch % (self.count // 32) * 32
        offset = start // 128 * 128
        pages = self.pages["proxy_list_page"]
        page = json.loads(pages[offset])
        rows = page["data"]["data"]["nodes"][start - offset:start - offset + 32]
        readings = []
        for row in rows:
            row.update(delay_ms=row["delay_ms"] % 500 + 1, sampled_at_unix_ms=now(), freshness="fresh")
            readings.append({k: row[k] for k in ("id", "delay_ms", "sampled_at_unix_ms", "freshness", "probe_status")})
        pages[offset] = encoded(page)
        self.proxy_update = dict(snapshot_id=1, probe_generation=1, nodes=readings)

    def server_close(self):
        self.done.set()
        self.shutdown()
        super().server_close()
