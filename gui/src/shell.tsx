import { Canvas, colorScheme, computed, mount, platform, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import type { RatashModule } from "ratash-native";
import { canToggle, installDesktop, stateLabel, toggle } from "./desktop";
import { Icon, type Glyph } from "./icons";
import { bytes, desktop, pages, type Model, type Page, type WithModel } from "./model";
import { Button, centered, colors, Empty, figures, Hint, Mark, Message, row, Toggle } from "./ui";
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
        transitionProperty: "background-color",
        transitionDuration: 115,
      }}
      hoverStyle={{ backgroundColor: active() ? colors().subtle : colors().hover }}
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
        }}
      >
        {name}
      </Text>
      {name === "Connections" && model.live() && model.status()?.connectionsLive && (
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
            {model.online() && model.status()?.trafficLive ? bytes(model.status()?.[key] ?? 0) + "/s" : "—"}
          </Text>
        </View>
      ))}
    </View>
  );
}

function SidebarToggle(props: WithModel) {
  const { model } = props;
  return (
    <View
      testID="sidebar"
      role="button"
      focusable
      accessibilityLabel={model.sidebar() ? "Hide sidebar" : "Show sidebar"}
      tooltip={<Hint text={model.sidebar() ? "Hide sidebar" : "Show sidebar"} />}
      style={{ width: 32, height: 32, ...centered, borderRadius: 16 }}
      hoverStyle={{ backgroundColor: colors().hover }}
      focusVisibleStyle={{ outlineWidth: 2, outlineColor: colors().blue }}
      onPress={() => model.sidebar.update((show) => !show)}
    >
      <Icon name="sidebar" size={19} color={colors().secondary} />
    </View>
  );
}

function Identity(props: { compact?: boolean }) {
  return (
    <View style={{ ...row, gap: 9 }}>
      <Mark size={props.compact ? 28 : 36} />
      <Text
        style={{ fontSize: props.compact ? 16 : 20, letterSpacing: -0.6, fontWeight: 680, color: colors().ink }}
      >
        Ratash
      </Text>
    </View>
  );
}

function Connection(props: WithModel & { compact?: boolean }) {
  const { model } = props;
  const connected = computed(() => model.online() && model.pending()?.kind !== "stop");
  return (
    <View style={{ ...row, gap: 10, height: 40 }}>
      <View style={props.compact ? { ...row, flexDirection: "row-reverse", gap: 12 } : { flex: 1, gap: 2 }}>
        <Text style={{ fontSize: 13.5, fontWeight: 620, color: colors().ink }}>{stateLabel(model)}</Text>
        {connected() && (
          <Text testID="elapsed" style={{ ...figures, fontSize: 12, color: colors().muted }}>
            {model.elapsed()}
          </Text>
        )}
      </View>
      <Toggle
        label={connected() ? "Disconnect Ratash" : "Connect Ratash"}
        id="connection"
        checked={connected()}
        disabled={!canToggle(model)}
        change={() => toggle(model)}
      />
    </View>
  );
}

function Topbar(props: WithModel) {
  return (
    <View
      desktop={{ windowDrag: true }}
      style={{
        ...row,
        gap: 14,
        height: 48,
        paddingLeft: platform.os === "macos" ? 88 : 18,
        paddingRight: 22,
        backgroundColor: colors().sidebar,
        backgroundImage: colors().chrome,
        borderBottomColor: colors().hairline,
        borderBottomWidth: 1,
      }}
    >
      <SidebarToggle model={props.model} />
      <Identity compact />
      <View style={{ flex: 1 }} />
      <Connection compact model={props.model} />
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
      <View desktop={{ windowDrag: true }} style={{ ...row, height: 48, justifyContent: "flex-end" }}>
        <SidebarToggle model={model} />
      </View>
      <View desktop={{ windowDrag: true }} style={{ marginHorizontal: 9, marginTop: 6, marginBottom: 14 }}>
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
  const lost = computed(() => model.link() === "stale");
  return (
    <Empty
      title={lost() ? "Connection lost" : canToggle(model) ? "Ready to connect" : stateLabel(model)}
      detail={
        lost()
          ? "Ratash can’t confirm the current network status."
          : canToggle(model)
            ? "Connect to route system traffic and DNS using your active profile."
            : undefined
      }
    >
      {lost() ? (
        <Button label="Retry" onPress={model.retry} />
      ) : (
        canToggle(model) && <Button primary label="Connect" icon="power" onPress={() => toggle(model)} />
      )}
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
    if (!model.live()) return "Offline";
    return model.page();
  });
  return (
    <View style={{ flex: 1, minWidth: 0, backgroundColor: colors().background }}>
      {!model.sidebar() && <Topbar model={model} />}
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
            {model.sidebar() && <Sidebar model={model} />}
            <Content model={model} />
          </View>
        )}
      </Window>
    );
  });
}
