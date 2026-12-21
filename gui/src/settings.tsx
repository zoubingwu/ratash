import { platform, Scroll, signal, Text, View } from "nsh";
import { Application } from "nsh/desktop";
import { stateLabel } from "./desktop";
import { errorText, type WithModel } from "./model";
import { Button, centered, colors, Crossfade, ellipsis, Header, Mark, Message, row, surface, Toggle, transition } from "./ui";

function Information(props: { label: string; value: string; color?: string }) {
  return (
    <Crossfade value={props.value} style={{ ...row, height: 37, gap: 16 }}>
      <Text style={{ fontSize: 14, color: colors().ink }}>{props.label}</Text>
      <Text
        style={{ ...ellipsis, flex: 1, textAlign: "right", fontSize: 13, color: props.color ?? colors().muted }}
      >
        {props.value}
      </Text>
    </Crossfade>
  );
}

function Appearance(props: WithModel) {
  const { model } = props;
  const schemes = ["system", "light", "dark"] as const;
  const width = 65;
  return (
    <View style={{ ...row, height: 47 }}>
      <Text style={{ flex: 1, fontSize: 14, color: colors().ink }}>Appearance</Text>
      <View style={{ ...row, borderRadius: 11, padding: 3, backgroundColor: colors().panel }}>
        <View
          style={{
            position: "absolute",
            pointerEvents: "none",
            top: 3,
            left: 3,
            width,
            height: 25,
            borderRadius: 8,
            backgroundColor: colors().surface,
            boxShadow: "0 1px 4px " + colors().shadow,
            translate: [width * schemes.indexOf(model.appearance()), 0],
            ...transition("translate", 180),
          }}
        />
        {schemes.map((scheme) => (
          <View
            role="button"
            focusable
            accessibilityState={{ selected: model.appearance() === scheme }}
            onPress={() => model.appearance.set(scheme)}
            focusVisibleStyle={{ outlineWidth: 2, outlineColor: colors().blue }}
            style={{ ...centered, width, height: 25, borderRadius: 8 }}
          >
            <Text
              style={{
                fontSize: 12.5,
                fontWeight: 530,
                color: model.appearance() === scheme ? colors().ink : colors().secondary,
              }}
            >
              {scheme.charAt(0).toUpperCase() + scheme.slice(1)}
            </Text>
          </View>
        ))}
      </View>
    </View>
  );
}

function Preference(props: {
  label: string;
  checked: boolean;
  disabled?: boolean;
  change: (next: boolean) => void;
}) {
  return (
    <View style={{ ...row, height: 45, borderTopWidth: 0.5, borderTopColor: colors().line }}>
      <Text style={{ flex: 1, fontSize: 14, color: colors().ink }}>{props.label}</Text>
      <Toggle label={props.label} checked={props.checked} disabled={props.disabled} change={props.change} />
    </View>
  );
}

function GeoData(props: WithModel) {
  const checking = signal(false);
  const detail = signal("");
  async function refresh() {
    if (checking()) return;
    checking.set(true);
    detail.set("");
    try {
      detail.set((await props.model.port.refreshGeoData()) ? "Updated · Applies on reconnect" : "No changes");
    } catch (error) {
      detail.set(errorText(error));
    } finally {
      checking.set(false);
    }
  }
  return (
    <Crossfade value={checking()} style={{ ...row, minHeight: 37, gap: 12 }}>
      <Text style={{ fontSize: 14, color: colors().ink }}>Geo data</Text>
      <Text style={{ flex: 1, textAlign: "right", fontSize: 12, color: colors().muted }}>{detail()}</Text>
      <Button small label={checking() ? "Checking…" : "Update Now"} disabled={checking()} onPress={() => void refresh()} />
    </Crossfade>
  );
}

export function Settings(props: WithModel) {
  const model = props.model;
  const login = signal(false);
  const saving = signal(true);
  const issue = signal("");
  async function checkLogin(next?: boolean) {
    saving.set(true);
    issue.set("");
    try {
      if (next !== undefined) await Application.setLaunchAtLogin(next);
      login.set(await Application.launchAtLogin());
      if (next && !login()) issue.set("Allow Ratash in System Settings under Login Items.");
    } catch (e) {
      issue.set(errorText(e));
    } finally {
      saving.set(false);
    }
  }
  void checkLogin();
  return (
    <View style={{ flex: 1 }}>
      <Header title="Settings" />
      <Scroll style={{ flex: 1 }} contentStyle={{ paddingHorizontal: 22, paddingBottom: 24 }}>
        <View style={{ ...surface(), paddingHorizontal: 16, paddingVertical: 4 }}>
          <Appearance model={model} />
          <Preference
            label="Open at login"
            checked={login()}
            disabled={saving()}
            change={(value) => void checkLogin(value)}
          />
          {!!issue() && <Message text={issue()} />}
          {platform.os === "macos" && (
            <Preference
              label="Show menu bar icon"
              checked={model.showMenuBarIcon()}
              change={model.showMenuBarIcon.set}
            />
          )}
          <Preference
            label="Menu bar speeds"
            checked={model.speed()}
            disabled={!model.showMenuBarIcon()}
            change={model.speed.set}
          />
          <Preference
            label="Sidebar traffic"
            checked={model.showTraffic()}
            change={(value) => {
              model.showTraffic.set(value);
              if (!value) model.history.set([]);
            }}
          />
        </View>
        <Text
          style={{
            marginTop: 20,
            marginLeft: 4,
            marginBottom: 9,
            color: colors().ink,
            fontSize: 16,
            fontWeight: 620,
          }}
        >
          Network
        </Text>
        <View style={{ ...surface(), paddingHorizontal: 16, paddingVertical: 6 }}>
          <Information label="Profile" value={model.hasStatus() ? model.status()?.profile || "None" : "—"} />
          <Information
            label="Supervisor"
            value={
              model.status()?.supervisor ?? (model.link() === "stopped" ? "Stopped" : "Unavailable")
            }
          />
          <Information label="Mihomo" value={model.status()?.core ?? "Unavailable"} />
          <Information label="Routing" value="Rule" />
          <GeoData model={model} />
          <Information
            label="Connection"
            value={stateLabel(model)}
            color={model.online() ? colors().green : undefined}
          />
          {model.status()?.reason && <Message warning text={model.status()!.reason!} />}
          {!!model.status()?.health.length && (
            <Message
              warning
              text={model
                .status()!
                .health.map((reason) => reason.replace(/([a-z])([A-Z])/g, "$1 $2"))
                .join(", ")}
            />
          )}
          {model.hasStatus() && model.status()?.recovery !== "NotRequired" && (
            <Information label="Recovery" value={model.status()!.recovery} />
          )}
          {!model.hasStatus() && model.link() !== "stopped" && !!model.connectError() && (
            <Message text={model.connectError()} retry={model.retry} />
          )}
        </View>
        <Crossfade value={model.update.phase()} style={{ ...row, paddingTop: 20, paddingLeft: 4, gap: 10 }}>
          <Mark size={38} />
          <View style={{ flex: 1, gap: 3 }}>
            <Text style={{ color: colors().ink, fontSize: 14, fontWeight: 600 }}>
              {"Ratash " + model.update.current}
            </Text>
            <Text style={{ color: colors().muted, fontSize: 12 }}>{model.update.detail()}</Text>
          </View>
          <Button
            id="check-update"
            small
            primary={model.update.ready()}
            label={model.update.ready() ? "Restart to Update" : "Check for Updates"}
            disabled={model.update.ready() ? !model.update.canRestart() : model.update.phase() !== "idle"}
            onPress={() => void (model.update.ready() ? model.update.restart() : model.update.check())}
          />
        </Crossfade>
      </Scroll>
    </View>
  );
}
