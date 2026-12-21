import { cleanup, computed, effect, platform, setColorScheme, signal, Storage, untracked } from "nsh";
import { Application, Window, Menu, Tray, type MenuItem } from "nsh/desktop";
import active from "../assets/active.svg";
import inactive from "../assets/inactive.svg";
import { bytes, errorText, pages, type Favorite, type Model, type Page, type Recent } from "./model";

const separator = { type: "separator" } as const;

export function canToggle(model: Model) {
  return (
    !model.busy() &&
    model.link() !== "connecting" &&
    model.link() !== "stale" &&
    (model.live() ? model.configured() : model.saved() === true)
  );
}

export function toggle(model: Model) {
  if (!canToggle(model)) return;
  void model.run({ kind: model.online() ? "stop" : model.live() ? "restart" : "start" });
}

export function stateLabel(model: Model) {
  const action = model.pending()?.kind;
  if (action === "stop") return "Disconnecting…";
  if (action === "start" || action === "restart" || model.link() === "connecting") return "Connecting…";
  if (model.link() === "stale") return "Syncing status…";
  if (model.online()) return "Connected";
  if (model.live() && (model.status()?.applying || model.status()?.core === "Starting")) return "Connecting…";
  return "Disconnected";
}

export function installDesktop(model: Model) {
  // Linux panels may have no tray host, so closing the window exits the foreground client.
  Application.setQuitMode(platform.os === "linux" ? "lastWindowClosed" : "explicit");

  function show(page?: Page) {
    if (page) model.navigate(page);
    model.visible.set(true);
    Window.get("main")?.focus();
  }
  function hide() {
    if (platform.os === "linux") return Application.quit();
    model.visible.set(false);
    model.history.set([]);
  }
  cleanup(Application.on("reopen", () => show()));

  Menu.setApplicationMenu([
    {
      label: "Ratash",
      submenu: [
        { role: "about" },
        separator,
        { label: "Settings…", shortcut: "mod+,", onSelect: () => show("Settings") },
        separator,
        { role: "hide" },
        { role: "hideOthers" },
        { role: "showAll" },
        separator,
        { role: "quit" },
      ],
    },
    {
      label: "Edit",
      submenu: [
        { role: "undo" },
        { role: "redo" },
        separator,
        { role: "cut" },
        { role: "copy" },
        { role: "paste" },
        { role: "selectAll" },
        separator,
        { label: "Find", shortcut: "mod+f", onSelect: () => model.find.update((n) => n + 1) },
      ],
    },
    {
      label: "View",
      submenu: [
        ...pages
          .slice(0, 5)
          .map((page, i) => ({ label: page, shortcut: "mod+" + (i + 1), onSelect: () => show(page) })),
        separator,
        {
          label: "Reload",
          shortcut: "mod+r",
          onSelect: () => (model.live() ? model.refresh() : model.retry()),
        },
      ],
    },
    {
      label: "Window",
      submenu: [
        { role: "minimize" },
        { role: "zoom" },
        { role: "toggleFullScreen" },
        separator,
        { label: "Close Window", shortcut: "mod+w", onSelect: hide },
      ],
    },
  ]);

  const saved = "desktop.v1";
  const ready = signal(false);
  void Storage.getItem(saved)
    .then((value) => {
      if (!value) return;
      const prefs = JSON.parse(value);
      if (!model.lastInterruption() && typeof prefs.lastInterruption === "string") {
        model.lastInterruption.set(prefs.lastInterruption.slice(0, 100));
      }
      if (platform.os === "macos") model.showMenuBarIcon.set(prefs.menuBarIcon !== false);
      model.speed.set(prefs.speed === true);
      model.showTraffic.set(prefs.traffic !== false);
      if (prefs.appearance === "light" || prefs.appearance === "dark") model.appearance.set(prefs.appearance);
      if (Array.isArray(prefs.favorites)) {
        model.favorites.set(
          prefs.favorites
            .filter(
              (item: Favorite) =>
                item && [item.profile, item.groupId, item.id].every((v) => typeof v === "string"),
            )
            .slice(0, 256),
        );
      }
      if (Array.isArray(prefs.recent)) {
        model.recent.set(
          prefs.recent
            .filter(
              (item: Recent) =>
                item &&
                [item.profile, item.id, item.name, item.group, item.groupId].every(
                  (v) => typeof v === "string",
                ),
            )
            .slice(0, 24),
        );
      }
    })
    .catch(() => model.error.set("Could not read Ratash preferences."))
    .finally(() => {
      ready.set(true);
    });
  effect(() => {
    setColorScheme(model.appearance());
  });
  effect(() => {
    const prefs = {
      lastInterruption: model.lastInterruption(),
      menuBarIcon: model.showMenuBarIcon(),
      speed: model.speed(),
      recent: model.recent(),
      traffic: model.showTraffic(),
      appearance: model.appearance(),
      favorites: model.favorites(),
    };
    if (untracked(ready)) {
      void Storage.setItem(saved, JSON.stringify(prefs)).catch((e) => model.error.set(errorText(e)));
    }
  });

  const rates = computed(() => {
    const s = model.status();
    return model.online() && model.speed() && s?.trafficLive
      ? "↓ " + bytes(s.download) + "/s  ↑ " + bytes(s.upload) + "/s"
      : "";
  });

  // Ignore uptime ticks and unrelated telemetry while a menu is open.
  const menuKey = computed(() => {
    const s = model.status();
    return JSON.stringify([
      stateLabel(model),
      model.online(),
      model.busy(),
      model.pending()?.kind,
      model.profile(),
      s?.group,
      s?.node,
      s?.nodeId,
      model.revision(),
      model.recent(),
      rates(),
      model.error(),
      model.update.ready(),
      model.update.canRestart(),
    ]);
  });
  effect(() => {
    if (!ready()) return;
    if (!model.showMenuBarIcon()) {
      Tray.set(null);
      return;
    }
    menuKey();
    untracked(() => {
      const s = model.status();
      const revision = model.revision();
      const running = model.live() || model.link() === "stale";
      const recent = model
        .recent()
        .filter((entry) => entry.profile === model.profile())
        .slice(0, 6);
      const menu: MenuItem[] = [
        { label: stateLabel(model), disabled: true },
        ...(model.online() && s?.group
          ? [{ label: s.group + (s.node ? "  ·  " + s.node : ""), disabled: true }]
          : []),
        {
          label: running ? (model.online() ? "Disconnect" : "Stop Ratash") : "Connect",
          disabled: model.busy() || model.link() === "connecting",
          onSelect: () => void model.run({ kind: running ? "stop" : "start" }),
        },
        ...(model.live() && model.configured() && !model.online()
          ? [
              {
                label: "Connect",
                disabled: model.busy(),
                onSelect: () => toggle(model),
              },
            ]
          : []),
        separator,
      ];
      if (model.update.ready()) {
        menu.push(
          { label: "Restart to Update", disabled: !model.update.canRestart(), onSelect: () => void model.update.restart() },
          separator,
        );
      }
      if (model.error()) menu.push({ label: "View error…", onSelect: () => show() }, separator);
      if (model.online() && recent.length) {
        for (const item of recent) {
          menu.push({
            label: item.name + (item.group !== s?.group ? "  ·  " + item.group : ""),
            checked: item.id === s?.nodeId && item.group === s?.group,
            disabled: model.busy(),
            onSelect: () => {
              void model.select({ id: item.groupId, name: item.group }, item.id, item.name, revision);
            },
          });
        }
        menu.push(separator);
      }
      menu.push(
        { label: "Open Ratash", onSelect: () => show() },
        { label: "Settings…", onSelect: () => show("Settings") },
        separator,
        { label: "Quit Ratash", role: "quit" },
      );
      Tray.set({
        icon: model.online() ? active : inactive,
        tooltip: "Ratash · " + stateLabel(model),
        title: rates() ? [{ text: rates() }] : [],
        menu,
      });
    });
  });
  cleanup(() => Tray.set(null));
  return { hide };
}
