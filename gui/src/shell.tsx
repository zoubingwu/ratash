import {
  Canvas,
  colorScheme,
  computed,
  createAnimatedValue,
  effect,
  mount,
  platform,
  reduceMotion,
  signal,
  Text,
  View,
} from "nsh";
import { Window } from "nsh/desktop";
import type { RatashModule } from "ratash-native";
import { canToggle, installDesktop, stateLabel, toggle } from "./desktop";
import { Icon, type Glyph } from "./icons";
import { bytes, desktop, pages, type Model, type Page, type WithModel } from "./model";
import { Button, colors, Empty, figures, Mark, Message, row, Toggle, transition } from "./ui";
import { Proxies } from "./proxies";
import { AddProfile, Profiles, Welcome } from "./profiles";
import { Rules } from "./rules";
import { Connections, Logs } from "./diagnostics";
import { Settings } from "./settings";

const glyphs: Record<Page, Glyph> = {
  Proxies: "nodes",
  Profiles: "profiles",
  Rules: "rules",
  Connections: "connections",
  Logs: "logs",
  Settings: "settings",
};

function Navigation(props: WithModel & { name: Page }) {
  const { model, name } = props;
  const active = computed(() => model.page() === name);
  return (
    <View
      role="button"
      focusable
      testID={"nav-" + name}
      accessibilityLabel={name}
      accessibilityState={{ selected: active() }}
      onPress={() => model.navigate(name)}
      style={{
        ...row,
        gap: 10,
        height: 37,
        paddingHorizontal: 12,
        borderRadius: 13,
        backgroundColor: active() ? colors().subtle : "transparent",
        boxShadow: active() ? "0 1px 3px " + colors().shadow : "none",
        ...transition("opacity", 100),
      }}
      hoverStyle={{ opacity: active() ? 1 : 0.82 }}
      activeStyle={{ opacity: 0.74 }}
      focusVisibleStyle={{ outlineWidth: 2, outlineColor: colors().blue, outlineOffset: 1 }}
    >
      <Icon
        name={glyphs[name]}
        size={18}
        weight={active() ? 2.1 : 1.8}
        color={active() ? colors().blue : colors().muted}
      />
      <Text
        style={{
          flex: 1,
          fontSize: 14,
          fontWeight: active() ? 595 : 480,
          color: active() ? colors().blue : colors().secondary,
          ...transition("color"),
        }}
      >
        {name}
      </Text>
      {name === "Connections" && model.onScreen() && model.status()?.connectionsLive && (
        <Text style={{ ...figures, fontSize: 12, fontWeight: 530, color: colors().muted }}>
          {model.status()?.count}
        </Text>
      )}
    </View>
  );
}

function Activity(props: WithModel) {
  const { model } = props;
  return (
    <View style={{ paddingHorizontal: 11, paddingBottom: 16, gap: 8 }}>
      <Canvas
        style={{ height: 50, marginBottom: 3 }}
        draw={(cx, size) => {
          const history = model.history();
          const peak = Math.max(1024, ...history.map((sample) => Math.max(sample.down, sample.up)));
          const width = size.width - 6;
          const h = size.height - 4;
          for (const direction of ["down", "up"] as const) {
            const color = direction === "down" ? colors().primary : colors().cyan;
            const y = (i: number) =>
              h - ((history[history.length - 45 + i]?.[direction] ?? 0) / peak) * (h - 4);
            cx.beginPath();
            cx.moveTo(0, y(0));
            // Smooth the join between samples without overshooting the measured range.
            for (let i = 1; i < 45; i++) {
              const x = (i * width) / 44;
              const mid = x - width / 88;
              cx.bezierCurveTo(mid, y(i - 1), mid, y(i), x, y(i));
            }
            cx.strokeStyle = color;
            cx.lineJoin = "round";
            cx.lineWidth = 1.55;
            cx.stroke();
            cx.lineTo(width, h);
            cx.lineTo(0, h);
            cx.closePath();
            const gradient = cx.createLinearGradient(0, 0, 0, h);
            gradient.addColorStop(0, color + "44");
            gradient.addColorStop(1, color + "04");
            cx.fillStyle = gradient;
            cx.fill();
            cx.beginPath();
            cx.arc(width, y(44), 2.8, 0, Math.PI * 2);
            cx.fillStyle = color;
            cx.fill();
          }
        }}
      />
      {(["download", "upload"] as const).map((key) => (
        <View style={{ ...row, gap: 6 }}>
          <Icon
            name={key}
            size={15}
            weight={2.4}
            color={key === "download" ? colors().primary : colors().cyan}
          />
          <Text style={{ flex: 1, fontSize: 12, color: colors().secondary }}>
            {key === "download" ? "Down" : "Up"}
          </Text>
          <Text style={{ ...figures, fontSize: 12, fontWeight: 560, color: colors().ink }}>
            {model.onScreen() && model.status()?.trafficLive ? bytes(model.status()?.[key] ?? 0) + "/s" : "—"}
          </Text>
        </View>
      ))}
    </View>
  );
}

function Identity() {
  return (
    <View style={{ ...row, gap: 9 }}>
      <Mark size={36} />
      <Text style={{ fontSize: 20, letterSpacing: -0.6, fontWeight: 680, color: colors().ink }}>
        Ratash
      </Text>
    </View>
  );
}

function Connection(props: WithModel) {
  const { model } = props;
  const connected = computed(() => model.online() && model.pending()?.kind !== "stop");
  const label = computed(() => stateLabel(model));
  const opacity = createAnimatedValue(1);
  let previous = label();
  effect(() => {
    if (label() === previous) return;
    previous = label();
    if (!reduceMotion()) {
      void opacity.keyframes([0.72, 1], { duration: 160, easing: [0.23, 1, 0.32, 1] });
    }
  });
  return (
    <View style={{ ...row, gap: 10, height: 40 }}>
      <View style={{ flex: 1, height: 40, justifyContent: "center", gap: 2, opacity }}>
        <Text style={{ fontSize: 13.5, fontWeight: 620, color: colors().ink }}>{label()}</Text>
        {connected() && (
          <Text testID="elapsed" style={{ ...figures, fontSize: 12, color: colors().muted }}>
            {model.elapsed()}
          </Text>
        )}
      </View>
      <Toggle
        animated
        label={connected() ? "Disconnect Ratash" : "Connect Ratash"}
        id="connection"
        checked={connected()}
        disabled={!canToggle(model)}
        change={() => toggle(model)}
      />
    </View>
  );
}

function Sidebar(props: WithModel) {
  const { model } = props;
  const dark = computed(() => colorScheme() === "dark");
  return (
    <View
      macos={{ backdrop: { material: "sidebar", blending: "behindWindow", state: "followsWindowActiveState" } }}
      style={{
        width: 188,
        paddingHorizontal: 12,
        paddingBottom: 12,
        backgroundColor: colors().sidebar,
        backgroundImage: colors().chrome,
        borderRightWidth: 0.5,
        borderRightColor: colors().hairline,
      }}
    >
      <View
        desktop={{ windowDrag: true }}
        style={{ marginHorizontal: 9, paddingTop: platform.os === "macos" ? 54 : 18, marginBottom: 14 }}
      >
        <Identity />
      </View>
      <View
        style={{
          marginHorizontal: 9,
          paddingBottom: 13,
          marginBottom: 14,
          borderBottomWidth: 1,
          borderBottomColor: colors().line,
        }}
      >
        <Connection model={model} />
      </View>
      <View style={{ gap: 4 }}>
        {pages.slice(0, 5).map((name) => (
          <Navigation model={model} name={name} />
        ))}
      </View>
      <View desktop={{ windowDrag: true }} style={{ flex: 1 }} />
      {model.update.ready() && (
        <View style={{ marginHorizontal: 6, marginBottom: 12 }}>
          <Button
            animated
            primary
            small
            label="Restart to Update"
            disabled={!model.update.canRestart()}
            onPress={() => void model.update.restart()}
          />
        </View>
      )}
      {model.showTraffic() && <Activity model={model} />}
      <View style={{ height: 1, marginHorizontal: 9, marginBottom: 10, backgroundColor: colors().line }} />
      <View style={{ ...row, gap: 6 }}>
        <View style={{ flex: 1 }}>
          <Navigation name="Settings" model={model} />
        </View>
        <Button
          animated
          id="appearance"
          quiet
          icon={dark() ? "sun" : "moon"}
          hint={dark() ? "Switch to light mode" : "Switch to dark mode"}
          onPress={() => model.appearance.set(dark() ? "light" : "dark")}
        />
      </View>
    </View>
  );
}

function Offline(props: WithModel) {
  const { model } = props;
  return (
    <Empty
      title={canToggle(model) ? "Ready to connect" : stateLabel(model)}
      detail={canToggle(model) ? "Connect to route system traffic and DNS using your active profile." : undefined}
    >
      {canToggle(model) && <Button primary label="Connect" icon="power" onPress={() => toggle(model)} />}
    </Empty>
  );
}

function Content(props: WithModel) {
  const model = props.model;
  // Keep the form mounted while starting the Supervisor changes the active screen.
  const adding = signal(false);
  const add = () => adding.set(true);
  const screen = computed(() => {
    if (model.page() === "Settings") return "Settings";
    if (model.browsing() && model.page() === "Proxies") return "Proxies";
    if (model.needsSetup() || (model.disconnected() && model.page() === "Profiles")) return "Welcome";
    if (!model.hasStatus()) return "Offline";
    return model.page();
  });
  return (
    <View style={{ flex: 1, minWidth: 0, backgroundColor: colors().background }}>
      {!!model.error() && (
        <View style={{ paddingHorizontal: 24, paddingTop: 14 }}>
          <Message text={model.error()} dismiss={() => model.error.set("")} />
        </View>
      )}
      {screen() === "Offline" && <Offline model={model} />}
      {screen() === "Welcome" && <Welcome model={model} add={add} />}
      {screen() === "Proxies" && <Proxies model={model} />}
      {screen() === "Profiles" && <Profiles model={model} add={add} />}
      {screen() === "Rules" && <Rules model={model} />}
      {screen() === "Connections" && <Connections model={model} />}
      {screen() === "Logs" && <Logs model={model} />}
      {screen() === "Settings" && <Settings model={model} />}
      {adding() && <AddProfile model={model} close={() => adding.set(false)} />}
    </View>
  );
}

export function launch(port: RatashModule) {
  mount(() => {
    const model: Model = desktop(port);
    const { hide } = installDesktop(model);
    return (
      <Window
        id="main"
        title="Ratash"
        titleBar={platform.os === "macos"
          ? { style: "hidden", height: 48, controlsOffset: { x: 19, y: 16 } }
          : undefined}
        defaultSize={{ width: 980, height: 748 }}
        minSize={{ width: 796, height: 550 }}
        defaultPosition="center"
        restoreBounds
        open={model.visible()}
        onOpenChange={({ open }) => {
          if (!open) hide();
        }}
      >
        {() => (
          <View style={{ flex: 1, flexDirection: "row", backgroundColor: colors().background }}>
            <Sidebar model={model} />
            <Content model={model} />
          </View>
        )}
      </Window>
    );
  });
}
