// This entry is imported by tests only. It never starts a real Supervisor.
import {
  Ratash,
  type Connection,
  type Group,
  type Node,
  type Overview,
  type Profile,
  type RatashModule,
  type Rule,
} from "ratash-native";

const places = [
  "🇭🇰  Hong Kong 01",
  "🇭🇰  Hong Kong 02",
  "🇯🇵  Tokyo 01",
  "🇯🇵  Tokyo 02",
  "🇸🇬  Singapore 01",
  "🇸🇬  Singapore 02",
  "🇺🇸  San Francisco",
  "🇺🇸  Los Angeles",
  "🇨🇦  Vancouver",
  "🇬🇧  London",
  "🇨🇭  Zurich",
  "🇳🇱  Amsterdam",
  "🇯🇵  Osaka",
  "🇰🇷  Seoul",
  "🇹🇼  Taipei",
  "🇹🇭  Bangkok",
  "🇲🇾  Kuala Lumpur",
  "🇻🇳  Hanoi",
  "🇮🇩  Jakarta",
  "🇮🇳  Mumbai",
  "🇦🇺  Sydney",
  "🇳🇿  Auckland",
  "🇺🇸  Seattle",
  "🇺🇸  New York",
  "🇨🇦  Toronto",
  "🇩🇪  Frankfurt",
  "🇫🇷  Paris",
  "🇮🇹  Milan",
  "🇸🇪  Stockholm",
  "🇫🇮  Helsinki",
  "🇪🇸  Madrid",
  "🇵🇹  Lisbon",
];
const delays = [
  42, 58, 72, 85, 63, 102, 188, 202, 197, 286, 304, 259, 81, 67, 53, 98, 118, 79, 124, 158, 188, 231, 179, 215,
  218, 243, 281, 290, 234, 198, 320, 291,
];
const groups: Group[] = [
  { id: "main", name: "Primary", kind: "Selector", selectable: true },
  { id: "auto", name: "Automatic", kind: "URLTest", selectable: false },
];
const now = Date.now();
const profile = (id: string, name: string, active: boolean): Profile => ({
  id,
  name,
  active,
  url: "https://" + id + ".example/subscriptions/[redacted]",
  updated: now - 300000,
  next: now + 3300000,
});
const node = (i: number): Node => ({
  id: "n" + i,
  name: places[i % places.length] + (i >= places.length ? " · " + i : ""),
  kind: ["Trojan", "VLESS", "Shadowsocks", "Trojan", "Hysteria2", "VMess"][i % 6],
  group: false,
  selected: i === 2,
  delay: delays[i % delays.length],
  tested: now - 2000 - i * 6000,
  canTest: true,
  testing: false,
  stale: i === 11,
  queued: i === 9999,
  failed: false,
});
const flows: Connection[] = [
  {
    id: "one",
    network: "tcp",
    destination: "api.example.com",
    address: "192.0.2.41:443",
    chain: "Primary → Tokyo 01",
    rule: "DomainSuffix · example.com",
    download: 3640121,
    upload: 73421,
  },
  {
    id: "two",
    network: "udp",
    destination: "media.example.net",
    address: "192.0.2.97:443",
    chain: "DIRECT",
    rule: "GeoIP · LAN",
    download: 8731,
    upload: 431,
  },
];
const strings = [
  "DOMAIN-SUFFIX,example.com,Primary",
  "DOMAIN,cdn.example.net,DIRECT",
  "IP-CIDR,192.0.2.0/24,DIRECT",
  "GEOIP,LAN,DIRECT",
  "MATCH,Primary",
];
const rule = (text: string, index: number): Rule => ({
  index,
  text,
  kind: text.split(",")[0],
  value: text.split(",").length === 2 ? "" : text.split(",")[1],
  target: Ratash.target(text) ?? "",
  valid: true,
});

export function fixture(
  options: { empty?: boolean; stopped?: boolean; scale?: boolean; rejected?: boolean } = {},
): RatashModule {
  let profiles = options.empty ? [] : [profile("work", "Work", true), profile("home", "Personal", false)];
  const nodes = Array.from({ length: options.scale ? 10000 : places.length }, (_, i) => node(i));
  // Exercise a third visible page even on a small virtual Mac display.
  const nodePageSize = options.scale ? 16 : 96;
  if (!options.scale) {
    nodes[8] = { ...nodes[8], name: "Automatic", kind: "URLTest", group: true, delay: null, canTest: false };
    nodes[9] = { ...nodes[9], name: "DIRECT", kind: "Direct", delay: null, tested: null, canTest: false };
    nodes[10] = { ...nodes[10], issue: "Unavailable", failed: true, delay: null };
  }
  const rules = options.scale
    ? Array.from({ length: 20000 }, (_, i) => "DOMAIN,site-" + i + ".example,Primary")
    : [...strings];
  let revision = 1;
  let epoch = 0;
  let first = true;
  let step = 0;
  let running = !options.stopped;
  function status(): Overview {
    const active = profiles.find((p) => p.active);
    const selected = nodes.find((n) => n.selected)!;
    step++;
    return {
      sampledAt: Date.now(),
      session: "example",
      supervisor: "Ready",
      core: active ? "Ready" : "Unconfigured",
      tun: !!active,
      generation: active ? String(revision) : "",
      profileId: active?.id ?? "",
      profile: active?.name ?? "",
      group: active ? "Primary" : "",
      nodeId: selected.id!,
      node: selected.name,
      latency: selected.delay,
      upload: Math.round(205000 + 145000 * Math.sin(step * 0.9)),
      download: Math.round(2750000 + 1450000 * Math.sin(step * 0.42) + 920000 * Math.cos(step * 2.3)),
      trafficLive: !!active,
      connectionsLive: !!active,
      logsLive: !!active,
      count: flows.length,
      hasProbes: !!active,
      testing: 0,
      overdue: 0,
      applying: false,
      recovery: "NotRequired",
      health: [],
    };
  }
  return {
    checkUpdate: async () => null,
    downloadUpdate: async () => {},
    installUpdate: async () => {},
    refreshGeoData: async () => false,
    updateProgress: () => 0,
    clear: () => {},
    releaseWindowCaches: async () => {},
    hasConfiguration: async () => profiles.length > 0,
    watch: () => {
      first = true;
      return ++epoch;
    },
    nextStatus: async (id) => {
      if (!first) await new Promise<void>((resolve) => setTimeout(resolve, 350));
      first = false;
      if (id !== epoch) throw new Error("The view has changed.");
      if (!running) return null;
      return status();
    },
    run: async (action) => {
      if ("generation" in action && action.generation !== String(revision))
        throw new Error("The configuration changed.");
      switch (action.kind) {
        case "restart":
        case "start":
          running = true;
          break;
        case "stop":
          running = false;
          break;
        case "addProfile":
          if (!running) throw new Error("Supervisor unavailable");
          if (options.rejected || action.url === "https://subscriptions.example/invalid")
            throw new Error("Subscription validation failed.");
          profiles = [...profiles, profile("mobile", "Travel", !profiles.length)];
          break;
        case "removeProfile":
          profiles = profiles.filter((p) => p.id !== action.id);
          break;
        case "refreshProfile":
          profiles = profiles.map((p) => (p.id === action.id ? { ...p, updated: Date.now() } : p));
          break;
        case "useProfile":
          profiles = profiles.map((p) => ({ ...p, active: p.id === action.id }));
          revision++;
          break;
        case "select":
          for (const n of nodes) n.selected = action.node === n.id;
          break;
        case "probe":
          for (const n of nodes)
            if (n.canTest && (!action.node || action.node === n.id)) {
              n.delay = 27;
              n.failed = false;
              n.queued = false;
              n.tested = Date.now();
            }
          break;
        case "addRule":
          rules.splice(action.before ? rules.indexOf(action.before) : rules.length, 0, action.rule);
          revision++;
          break;
        case "replaceRule":
          rules[rules.indexOf(action.previous)] = action.rule;
          revision++;
          break;
        case "removeRule":
          rules.splice(rules.indexOf(action.rule), 1);
          revision++;
          break;
      }
    },
    nodes: async (_, id, { order, favorites, cached }, offset) => {
      if (!running && !cached) throw new Error("Supervisor unavailable");
      const group = groups.find((g) => g.id === id) ?? groups[0];
      const rows = nodes.filter((n) => !favorites || favorites.includes(n.id!));
      if (order === "Latency") rows.sort((a, b) => a.delay! - b.delay!);
      if (order === "Name") {
        const title = (n: Node) => n.name.replace(/^\s*[\u{1f1e6}-\u{1f1ff}]{2}\s*/u, "").toLowerCase();
        rows.sort((a, b) => title(a).localeCompare(title(b)));
      }
      const selected = nodes.find((n) => n.selected);
      return {
        group,
        groups,
        total: rows.length,
        rows: rows.slice(offset, offset + nodePageSize).map((r) => ({ ...r })),
        selected: selected ? { ...selected } : null,
        selectedIndex: selected && rows.includes(selected) ? rows.indexOf(selected) : undefined,
      };
    },
    rules: async (_, query, offset) => {
      const rows = rules
        .map((text, index) => ({ text, index }))
        .filter((r) => r.text.toLowerCase().includes(query.toLowerCase()));
      return {
        rows: rows.slice(offset, offset + 96).map((r) => rule(r.text, r.index)),
        total: rows.length,
        count: rules.length,
      };
    },
    profiles: async () => profiles,
    connections: async (query) =>
      flows.filter((r) => JSON.stringify(r).toLowerCase().includes(query.toLowerCase())),
    logs: async (after) => ({
      cursor: "2",
      dropped: 0,
      gap: false,
      rows: after
        ? []
        : [
            {
              id: "1",
              source: "core_api",
              time: now - 10000,
              level: "info",
              message: "Matched example.com using Primary",
            },
            {
              id: "2",
              source: "core_api",
              time: now - 5000,
              level: "warn",
              message: "DNS query timed out for api.example.net",
            },
          ],
    }),
    target: (value) => Ratash.target(value),
  };
}
