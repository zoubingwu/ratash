import { batch, cleanup, computed, effect, lifecycle, signal, untracked } from "nsh";
import type { Action, Group, Node, Overview, RatashModule } from "ratash-native";
import { updates } from "./updates";

export const pages = ["Proxies", "Profiles", "Rules", "Connections", "Logs", "Settings"] as const;
export type Page = (typeof pages)[number];
export type Favorite = { profile: string; groupId: string; id: string };
export type Recent = Favorite & { group: string; name: string };
export type Appearance = "system" | "light" | "dark";
type Catalog = { session: string; profile: string; generation: string; group: Group };
type Choice = Catalog & { node: Node };
export type Link = "connecting" | "live" | "offline" | "stale" | "stopped";

export function errorText(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

export function bytes(value: number) {
  if (value < 1024) return Math.floor(value) + " B";
  for (const unit of ["KB", "MB", "GB", "TB"]) {
    value /= 1024;
    if (value < 1024 || unit === "TB") return value.toFixed(value < 10 ? 1 : 0) + " " + unit;
  }
  return "—";
}

export function clock(ms?: number | null) {
  if (!ms) return "—";
  const date = new Date(ms);
  return [date.getHours(), date.getMinutes(), date.getSeconds()]
    .map((part) => String(part).padStart(2, "0"))
    .join(":");
}

function duration(ms: number) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map((part) => String(part).padStart(2, "0"))
    .join(":");
}

export function dateTime(ms?: number | null) {
  if (!ms) return "—";
  const date = new Date(ms);
  const month = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec".split(" ")[date.getMonth()];
  return month + " " + date.getDate() + ", " + clock(ms);
}

export function desktop(port: RatashModule) {
  const page = signal<Page>("Proxies");
  const visible = signal(true);
  // A covered or minimized window keeps its UI state and the menu bar summary.
  const onScreen = computed(() => visible() && lifecycle() !== "background");
  const appearance = signal<Appearance>("system");
  const showTraffic = signal(true);
  const favorites = signal<Favorite[]>([]);
  const catalog = signal<Catalog | null>(null);
  const choice = signal<Choice | null>(null);
  let onConnect: Choice | null = null;
  const status = signal<Overview | null>(null);
  const link = signal<Link>("connecting");
  const pending = signal<Action | null>(null);
  const error = signal("");
  const connectError = signal("");
  const reload = signal(0);
  const reconnect = signal(0);
  const find = signal(0);
  const showMenuBarIcon = signal(true);
  const speed = signal(false);
  const recent = signal<Recent[]>([]);
  // The last confirmed snapshot owns the view while the subscription recovers.
  const hasStatus = computed(() => status() !== null);
  const online = computed(() => !!status()?.tun);
  const connectedAt = signal(0);
  const delayedTick = signal(0);
  const elapsed = computed<string>((previous) => {
    if (!onScreen() || !online()) return previous ?? "";
    status()?.sampledAt;
    delayedTick();
    return duration(Date.now() - connectedAt());
  });
  effect(() => {
    if (!onScreen() || !online()) return;
    // Paint elapsed time with each live sample. Only tick separately during delays.
    status()?.sampledAt;
    const timer = setInterval(() => delayedTick.update((tick) => tick + 1), 1050);
    return () => clearInterval(timer);
  });
  const browsing = computed(() => link() === "stopped" && !!catalog());
  const profile = computed(() => status()?.profileId ?? "");
  const revision = computed(() => status()?.generation ?? "");
  const session = computed(() => status()?.session ?? "");
  const configured = computed(() => !!profile() && !!revision());
  const saved = signal<boolean | null>(null);
  const disconnected = computed(() => link() === "offline" || link() === "stopped");
  const needsSetup = computed(() => hasStatus() ? !configured() : disconnected() && saved() === false);
  const changing = computed(() => !!pending() || !!status()?.applying);
  const update = updates(
    port, online, changing,
    () => link() === "stale" || link() === "connecting",
  );
  const busy = computed(() => changing() || update.installing());
  const details = computed(() => onScreen() && page() === "Connections");
  const history = signal<{ up: number; down: number }[]>([]);
  effect(() => {
    if (!onScreen() || !showTraffic()) history.set([]);
  });

  // Preserve Connect if the hint is unavailable. A live snapshot always wins.
  void port.hasConfiguration().catch(() => true).then((exists) => {
    if (saved() === null) saved.set(exists);
  });

  // Switching between the summary and connection detail streams is atomic in Rust.
  effect(() => {
    const full = details();
    reconnect();
    let valid = true;
    let delay = 500;
    let retry = 0;
    let deadline = 0;
    let subscription = 0;
    function interrupted(cause: string) {
      if (link() !== "live") return;
      link.set("stale");
      if (pending()?.kind !== "stop" && pending()?.kind !== "restart") {
        console.warn("Supervisor status", dateTime(Date.now()), cause, full ? "connections" : "summary");
      }
    }
    function disconnect(reason: string | null, cause = "Status stream interrupted") {
      if (!valid) return;
      clearTimeout(deadline);
      subscription = port.watch(full);
      if (onConnect) {
        onConnect = null;
        error.set("Could not confirm the connection. Check the selected node before continuing.");
      }
      if (reason !== null && hasStatus()) {
        interrupted(cause);
      } else if (link() !== "stopped" && pending()?.kind !== "stop" && pending()?.kind !== "restart") {
        batch(() => {
          status.set(null);
          link.set("offline");
          connectError.set(reason ?? "");
          history.set([]);
        });
      }
      retry = setTimeout(open, delay);
      delay = Math.min(delay * 2, 8000);
    }
    async function open() {
      if (!valid) return;
      const id = (subscription = port.watch(full));
      try {
        while (valid && subscription === id) {
          deadline = setTimeout(
            () => disconnect("The Supervisor stopped responding.", "No status for 5s"),
            5000,
          );
          const next = await port.nextStatus(id);
          if (!valid || subscription !== id) return;
          clearTimeout(deadline);
          if (!next) {
            disconnect(null);
            return;
          }
          delay = 500;
          const age = Date.now() - next.sampledAt;
          if (age > 5000) {
            // Reopening would replay the same cached snapshot and delay recovery.
            interrupted("Status delayed by " + Math.ceil(age / 1000) + "s");
            continue;
          }
          batch(() => {
            if (next.tun && (!status()?.tun || status()?.session !== next.session)) {
              connectedAt.set(next.sampledAt);
            }
            if (status()?.session !== next.session) history.set([]);
            if (onScreen() && showTraffic() && next.trafficLive && status()?.sampledAt !== next.sampledAt) {
              history.update((values) => [...values.slice(-44), { up: next.upload, down: next.download }]);
            }
            saved.set(!!next.profileId);
            status.set(next);
            link.set("live");
            choice.set(null);
            connectError.set("");
          });
          // A selection made while disconnected belongs only to an explicit
          // Connect action and the exact configuration the user was viewing.
          if (onConnect) {
            const draft = onConnect;
            onConnect = null;
            if (
              next.tun &&
              draft.profile === next.profileId &&
              draft.generation === next.generation &&
              draft.node.id &&
              !busy()
            ) {
              void select(draft.group, draft.node.id, draft.node.name, draft.generation);
            } else {
              error.set("The connection changed. Select the node again.");
            }
          }
        }
      } catch (e) {
        if (valid && subscription === id) disconnect(errorText(e));
      }
    }
    untracked(() => void open());
    return () => {
      valid = false;
      clearTimeout(deadline);
      clearTimeout(retry);
      port.watch(false);
    };
  });

  effect(() => {
    page();
    const owner = session();
    const generation = revision();
    const open = visible();
    untracked(() => {
      const last = catalog();
      const keep =
        open &&
        !!last &&
        (link() === "stopped" ||
          (owner === last.session && generation === last.generation && profile() === last.profile));
      port.clear(keep);
      if (!keep) {
        catalog.set(null);
        choice.set(null);
      }
    });
  });

  cleanup(() => port.clear(false));

  effect(() => {
    // Wait for transitions and idle collection. Rapid navigation only trims once.
    const open = visible();
    if (open) page();
    const timer = setTimeout(() => void port.releaseWindowCaches(), open ? 2500 : 1200);
    return () => clearTimeout(timer);
  });

  function navigate(next: Page) {
    if (page() !== next) {
      error.set("");
      page.set(next);
    }
  }

  function retry() {
    reconnect.update((n) => n + 1);
  }

  function refresh() {
    reload.update((n) => n + 1);
  }

  async function run(action: Action, onError: (message: string) => void = error.set) {
    if (update.installing() || pending() || (action.kind !== "stop" && busy())) return false;
    const startForAdd = action.kind === "addProfile" && disconnected();
    if (action.kind !== "start" && action.kind !== "stop" && !hasStatus() && !startForAdd) {
      onError("Wait for the Supervisor to reconnect.");
      return false;
    }
    const draft = action.kind === "start" && browsing() ? choice() : null;
    pending.set(action);
    error.set("");
    try {
      if (startForAdd) {
        await port.run({ kind: "start" });
        retry();
      }
      await port.run(action);
      if (action.kind === "stop" || action.kind === "start" || action.kind === "restart") {
        onConnect = draft;
        batch(() => {
          status.set(null);
          history.set([]);
          link.set(action.kind === "stop" ? "stopped" : "connecting");
          connectError.set("");
          retry();
        });
      } else if (action.kind !== "addRule" && action.kind !== "replaceRule" && action.kind !== "removeRule") {
        // Successful rule changes advance the generation. Let that status
        // reload the list so new rows never appear under the old generation.
        refresh();
      }
      return true;
    } catch (e) {
      onError(errorText(e));
      if (hasStatus()) refresh();
      return false;
    } finally {
      pending.set(null);
    }
  }

  async function select(group: Pick<Group, "id" | "name">, id: string, name: string, generation: string) {
    const entry = { profile: profile(), group: group.name, groupId: group.id, id, name };
    if (!(await run({ kind: "select", generation, group: group.id, node: id }))) return false;
    recent.update((rows) =>
      [
        entry,
        ...rows.filter((item) => item.profile !== entry.profile || item.groupId !== group.id || item.id !== id),
      ].slice(0, 24),
    );
    return true;
  }

  return {
    port,
    update,
    page,
    visible,
    onScreen,
    appearance,
    showTraffic,
    favorites,
    catalog,
    choice,
    browsing,
    elapsed,
    status,
    link,
    pending,
    error,
    connectError,
    reload,
    find,
    showMenuBarIcon,
    speed,
    recent,
    hasStatus,
    online,
    profile,
    revision,
    session,
    configured,
    disconnected,
    needsSetup,
    saved,
    busy,
    history,
    navigate,
    retry,
    refresh,
    run,
    select,
  };
}

export type Model = ReturnType<typeof desktop>;
export type WithModel = { model: Model };
