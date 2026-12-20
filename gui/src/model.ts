import { batch, cleanup, computed, effect, signal, untracked } from "nsh";
import type { Action, Group, Overview, RatashModule } from "ratash-native";

export const pages = ["Proxies", "Profiles", "Rules", "Connections", "Logs", "Settings"] as const;
export type Page = (typeof pages)[number];
export type Recent = { profile: string; group: string; groupId: string; id: string; name: string };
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

export function dateTime(ms?: number | null) {
  if (!ms) return "—";
  const date = new Date(ms);
  const month = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec".split(" ")[date.getMonth()];
  return month + " " + date.getDate() + ", " + clock(ms);
}

export function desktop(port: RatashModule) {
  const page = signal<Page>("Proxies");
  const visible = signal(true);
  const status = signal<Overview | null>(null);
  const link = signal<Link>("connecting");
  const pending = signal<Action | null>(null);
  const error = signal("");
  const connectError = signal("");
  const reload = signal(0);
  const reconnect = signal(0);
  const find = signal(0);
  const speed = signal(false);
  const recent = signal<Recent[]>([]);
  const live = computed(() => link() === "live");
  const online = computed(() => live() && !!status()?.tun);
  const profile = computed(() => status()?.profileId ?? "");
  const revision = computed(() => status()?.generation ?? "");
  const session = computed(() => status()?.session ?? "");
  const configured = computed(() => !!profile() && !!revision());
  const busy = computed(() => !!pending() || (live() && !!status()?.applying));
  const details = computed(() => visible() && page() === "Connections");
  const history = signal<{ up: number; down: number }[]>([]);

  // Switching between the summary and connection detail streams is atomic in Rust.
  effect(() => {
    const full = details();
    reconnect();
    let valid = true;
    let delay = 500;
    let retry = 0;
    let deadline = 0;
    let subscription = 0;
    const disconnect = (reason: string) => {
      if (!valid) return;
      clearTimeout(deadline);
      subscription = port.watch(full);
      batch(() => {
        if (link() !== "stopped") link.set(status() ? "stale" : "offline");
        connectError.set(reason);
        history.set([]);
      });
      retry = setTimeout(open, delay);
      delay = Math.min(delay * 2, 8000);
    };
    async function open() {
      if (!valid) return;
      const id = (subscription = port.watch(full));
      try {
        while (valid && subscription === id) {
          deadline = setTimeout(() => disconnect("The Supervisor stopped responding."), 5000);
          const next = await port.nextStatus(id);
          if (!valid || subscription !== id) return;
          clearTimeout(deadline);
          if (Date.now() - next.sampledAt > 5000) {
            disconnect("Waiting for a fresh status snapshot.");
            return;
          }
          delay = 500;
          batch(() => {
            if (status()?.session !== next.session) history.set([]);
            if (visible() && next.trafficLive && status()?.sampledAt !== next.sampledAt) {
              history.update((values) => [...values.slice(-44), { up: next.upload, down: next.download }]);
            }
            status.set(next);
            link.set("live");
            connectError.set("");
          });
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
    session();
    revision();
    visible();
    port.clear();
  });

  cleanup(() => port.clear());

  effect(() => {
    if (visible()) return;
    const timer = setTimeout(() => void port.releaseWindowCaches(), 600);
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
    if (pending() || (action.kind !== "stop" && busy())) return false;
    if (action.kind !== "start" && action.kind !== "stop" && !live()) {
      onError("Wait for the Supervisor to reconnect.");
      return false;
    }
    pending.set(action);
    error.set("");
    try {
      await port.run(action);
      if (action.kind === "stop" || action.kind === "start" || action.kind === "restart") {
        batch(() => {
          status.set(null);
          history.set([]);
          link.set(action.kind === "stop" ? "stopped" : "connecting");
          connectError.set("");
          retry();
        });
      } else {
        refresh();
      }
      return true;
    } catch (e) {
      onError(errorText(e));
      if (live()) refresh();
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
    page,
    visible,
    status,
    link,
    pending,
    error,
    connectError,
    reload,
    find,
    speed,
    recent,
    live,
    online,
    profile,
    revision,
    session,
    configured,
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
