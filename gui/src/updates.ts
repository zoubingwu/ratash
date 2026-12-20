import { appInfo, cleanup, computed, signal } from "nsh";
import { Application } from "nsh/desktop";
import { checkForPackage, downloadPackage, restartToPackage, runningPackage } from "nsh/updater";
import type { RatashModule } from "ratash-native";

const interval = 6 * 60 * 60 * 1000;
type Phase = "idle" | "checking" | "downloading" | "ready" | "installing";

export function updates(port: RatashModule, online: () => boolean, busy: () => boolean, unstable: () => boolean) {
  const current = runningPackage()?.version ?? appInfo().version ?? "";
  const phase = signal<Phase>("idle");
  const version = signal("");
  const percent = signal(0);
  const message = signal("");
  const ready = computed(() => phase() === "ready");
  const installing = computed(() => phase() === "installing");
  const uiOnly = signal(false);
  const canRestart = computed(() => ready() && !busy() && (uiOnly() || !unstable()));

  async function check(manual = true) {
    if (phase() !== "idle") return;
    phase.set("checking");
    message.set("");
    let progress = 0;
    try {
      const release = await port.checkUpdate(current);
      if (!release) {
        if (manual) message.set("Ratash is up to date.");
        phase.set("idle");
        return;
      }
      version.set(release.version);
      const pkg = release.packageUrl ? await checkForPackage({ url: release.packageUrl }) : null;
      uiOnly.set(pkg?.version === release.version);
      percent.set(0);
      phase.set("downloading");
      if (uiOnly()) {
        await downloadPackage(({ received, total }) => {
          if (total) percent.set(Math.min(100, Math.floor((100 * received) / total)));
        });
      } else {
        progress = setInterval(() => percent.set(port.updateProgress()), 300);
        await port.downloadUpdate();
      }
      phase.set("ready");
    } catch (error) {
      if (manual) message.set(error instanceof Error ? error.message : "Could not check for updates.");
      phase.set("idle");
    } finally {
      clearInterval(progress);
    }
  }

  async function restart() {
    if (!canRestart()) return;
    phase.set("installing");
    try {
      if (uiOnly()) await restartToPackage();
      else {
        await port.installUpdate(online());
        Application.quit();
      }
    } catch (error) {
      message.set(error instanceof Error ? error.message : "Could not start the update.");
      phase.set("idle");
    }
  }

  if (!appInfo().development) {
    const first = setTimeout(() => void check(false), 5000);
    const next = setInterval(() => void check(false), interval);
    cleanup(() => {
      clearTimeout(first);
      clearInterval(next);
    });
  }

  const detail = computed(() => {
    switch (phase()) {
      case "checking": return "Checking for updates…";
      case "downloading": return "Downloading " + version() + " · " + percent() + "%";
      case "ready":
        if (uiOnly()) return version() + " is ready. Your connection will stay active.";
        if (unstable()) return "Waiting for connection status…";
        return version() + " is ready. Administrator access required.";
      case "installing": return "Restarting Ratash…";
      default: return message() || "Updates are downloaded automatically.";
    }
  });
  return { current, canRestart, ready, installing, phase, detail, check, restart };
}
