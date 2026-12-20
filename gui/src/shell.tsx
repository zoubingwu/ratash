import { Canvas, computed, mount, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import type { RatashModule } from "ratash-native";
import { installDesktop, stateLabel, toggle } from "./desktop";
import { Icon, type Glyph } from "./icons";
import { bytes, desktop, pages, type Model, type Page, type WithModel } from "./model";
import { Button, colors, ellipsis, Empty, figures, Mark, Message, row, Toggle } from "./ui";
import { Proxies } from "./proxies";
import { Profiles, Welcome } from "./profiles";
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
        gap: 11,
        height: 36,
        paddingHorizontal: 11,
        borderRadius: 8,
        backgroundColor: active() ? colors().primary : "transparent",
      }}
      hoverStyle={{ backgroundColor: active() ? colors().primary : colors().subtle }}
      focusVisibleStyle={{ outlineWidth: 2, outlineColor: colors().blue, outlineOffset: 1 }}
    >
      <Icon name={glyphs[name]} size={18} color={active() ? "#ffffff" : colors().secondary} />
      <Text
        style={{
          flex: 1,
          fontSize: 14,
          fontWeight: active() ? 600 : 470,
          color: active() ? "#ffffff" : colors().ink,
        }}
      >
        {name}
      </Text>
      {name === "Connections" && model.live() && model.status()?.connectionsLive && (
        <Text
          style={{
            ...figures,
            fontWeight: 500,
            fontSize: 12,
            color: active() ? "#e7f0ff" : colors().secondary,
          }}
        >
          {model.status()?.count}
        </Text>
      )}
    </View>
  );
}

function Activity(props: WithModel) {
  const model = props.model;
  return (
    <View style={{ paddingHorizontal: 9, paddingBottom: 18, gap: 9 }}>
      <Canvas
        style={{ height: 51 }}
        draw={(cx, size) => {
          const history = model.history();
          const max = Math.max(1024, ...history.map((sample) => Math.max(sample.down, sample.up)));
          for (const direction of ["down", "up"] as const) {
            const color = direction === "down" ? colors().blue : colors().green;
            const h = size.height - 2;
            cx.beginPath();
            for (let i = 0; i < 45; i++) {
              const sample = history[i - 45 + history.length];
              const x = (i * size.width) / 44;
              const y = h - ((sample?.[direction] ?? 0) / max) * (h - 3);
              if (i === 0) cx.moveTo(x, y);
              else cx.lineTo(x, y);
            }
            cx.strokeStyle = color;
            cx.lineJoin = "round";
            cx.lineWidth = 1.5;
            cx.stroke();
            cx.lineTo(size.width, h);
            cx.lineTo(0, h);
            cx.closePath();
            const gradient = cx.createLinearGradient(0, 0, 0, h);
            gradient.addColorStop(0, color + "3b");
            gradient.addColorStop(1, color + "04");
            cx.fillStyle = gradient;
            cx.fill();
          }
        }}
      />
      {(["download", "upload"] as const).map((key) => (
        <View style={{ ...row, gap: 6 }}>
          <Icon name={key} size={14} weight={2.4} color={key === "download" ? colors().blue : colors().green} />
          <Text style={{ flex: 1, fontSize: 12, color: colors().secondary }}>
            {key === "download" ? "Down" : "Up"}
          </Text>
          <Text style={{ ...figures, fontSize: 12, fontWeight: 540, color: colors().ink }}>
            {model.status()?.trafficLive ? bytes(model.status()?.[key] ?? 0) + "/s" : "—"}
          </Text>
        </View>
      ))}
    </View>
  );
}

function Sidebar(props: WithModel) {
  const model = props.model;
  return (
    <View
      style={{
        width: 198,
        paddingHorizontal: 12,
        paddingBottom: 12,
        backgroundColor: colors().sidebar,
        borderRightWidth: 1,
        borderRightColor: colors().line,
      }}
    >
      <View
        desktop={{ windowDrag: true }}
        style={{ ...row, paddingTop: 37, paddingLeft: 4, paddingBottom: 19, gap: 7 }}
      >
        <Mark size={36} />
        <Text style={{ fontSize: 20, fontWeight: 700, letterSpacing: -0.6, color: colors().ink }}>Ratash</Text>
      </View>
      <View style={{ gap: 4 }}>
        {pages.slice(0, 5).map((name) => (
          <Navigation model={model} name={name} />
        ))}
      </View>
      <View desktop={{ windowDrag: true }} style={{ flex: 1 }} />
      {model.online() && <Activity model={model} />}
      <View
        style={{
          borderTopWidth: 1,
          borderTopColor: colors().border,
          marginHorizontal: 6,
          paddingVertical: 15,
          gap: 6,
        }}
      >
        <View style={{ ...row, paddingHorizontal: 4, gap: 7 }}>
          <View
            style={{
              width: 8,
              height: 8,
              borderRadius: 4,
              backgroundColor: model.online()
                ? colors().green
                : model.link() === "stale"
                  ? colors().orange
                  : colors().muted,
            }}
          />
          <Text style={{ flex: 1, fontSize: 13, fontWeight: 600, color: colors().ink }}>
            {stateLabel(model)}
          </Text>
          <Toggle
            label="Enable TUN"
            id="tun-switch"
            checked={model.online()}
            disabled={
              model.busy() ||
              model.link() === "connecting" ||
              model.link() === "stale" ||
              (model.live() && !model.configured())
            }
            change={() => toggle(model)}
          />
        </View>
        {model.live() && model.configured() && (
          <Text style={{ ...ellipsis, fontSize: 12, marginHorizontal: 4, color: colors().muted }}>
            {model.status()?.profile}
          </Text>
        )}
      </View>
      <Navigation name="Settings" model={model} />
    </View>
  );
}

function Offline(props: WithModel) {
  const model = props.model;
  const connecting = computed(() => model.link() === "connecting" || model.pending()?.kind === "start");
  return (
    <Empty
      title={
        connecting()
          ? "Connecting to Ratash…"
          : model.link() === "stale"
            ? "Connection lost"
            : model.link() === "stopped"
              ? "Ratash is stopped"
              : "Start Ratash to connect"
      }
      detail={
        connecting()
          ? undefined
          : model.link() === "stale"
            ? "The Supervisor is not responding. TUN status is unknown."
            : "Start the Supervisor to manage subscriptions. If a profile is active, Ratash will route system traffic through TUN."
      }
    >
      {!connecting() && (
        <View style={{ ...row, gap: 8 }}>
          <Button label="Retry" onPress={model.retry} />
          <Button
            primary
            label="Start Ratash"
            icon="power"
            disabled={model.busy()}
            onPress={() => void model.run({ kind: "start" })}
          />
        </View>
      )}
    </Empty>
  );
}

function Content(props: WithModel) {
  const model = props.model;
  const screen = computed(() => {
    if (model.page() === "Settings") return "Settings";
    if (!model.live()) return "Offline";
    if (!model.configured()) return "Welcome";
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
      {screen() === "Welcome" && <Welcome model={model} />}
      {screen() === "Proxies" && <Proxies model={model} />}
      {screen() === "Profiles" && <Profiles model={model} />}
      {screen() === "Rules" && <Rules model={model} />}
      {screen() === "Connections" && <Connections model={model} />}
      {screen() === "Logs" && <Logs model={model} />}
      {screen() === "Settings" && <Settings model={model} />}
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
        titleBar={{ style: "hidden", height: 36 }}
        defaultSize={{ width: 980, height: 672 }}
        minSize={{ width: 796, height: 550 }}
        defaultPosition="center"
        restoreBounds
        open={model.visible()}
        onOpenChange={({ open }) => {
          if (!open) hide();
        }}
      >
        {() => (
          <View style={{ flex: 1, flexDirection: "row" }}>
            <Sidebar model={model} />
            <Content model={model} />
          </View>
        )}
      </Window>
    );
  });
}
