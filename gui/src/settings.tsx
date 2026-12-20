import { appInfo, Scroll, signal, Text, View } from "nsh";
import { Application } from "nsh/desktop";
import { stateLabel } from "./desktop";
import { errorText, type WithModel } from "./model";
import { colors, Field, Header, Mark, Message, row, Toggle } from "./ui";

function Preference(props: {
  label: string;
  checked: boolean;
  disabled?: boolean;
  change: (next: boolean) => void;
}) {
  return (
    <View style={{ ...row, height: 48 }}>
      <Text style={{ flex: 1, fontSize: 14, color: colors().ink }}>{props.label}</Text>
      <Toggle label={props.label} checked={props.checked} disabled={props.disabled} change={props.change} />
    </View>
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
      <Scroll style={{ flex: 1 }} contentStyle={{ paddingHorizontal: 27, paddingBottom: 30 }}>
        <Preference
          label="Open Ratash at login"
          checked={login()}
          disabled={saving()}
          change={(value) => void checkLogin(value)}
        />
        {!!issue() && <Message text={issue()} />}
        <Preference
          label="Show transfer speeds in the menu bar"
          checked={model.speed()}
          change={model.speed.set}
        />
        <View
          style={{
            marginTop: 14,
            borderTopColor: colors().line,
            borderTopWidth: 1,
            paddingVertical: 24,
            gap: 15,
          }}
        >
          <Text style={{ color: colors().ink, fontSize: 16, fontWeight: 600 }}>Network status</Text>
          <Field label="Supervisor" value={model.live() ? model.status()!.supervisor : stateLabel(model)} />
          <Field label="Mihomo" value={model.live() ? model.status()!.core : "Unavailable"} />
          <Field
            label="TUN"
            value={model.online() ? "Active" : model.live() ? "Inactive" : "Unknown"}
            color={model.online() ? colors().green : undefined}
          />
          <Field label="Routing" value="Rule" />
          {model.live() && model.status()?.reason && <Message warning text={model.status()!.reason!} />}
          {model.live() && !!model.status()?.health.length && (
            <Message
              warning
              text={model
                .status()!
                .health.map((reason) => reason.replace(/([a-z])([A-Z])/g, "$1 $2"))
                .join(", ")}
            />
          )}
          {model.live() && model.status()?.recovery !== "NotRequired" && (
            <Field label="Recovery" value={model.status()!.recovery} />
          )}
          {!model.live() && model.link() !== "stopped" && !!model.connectError() && (
            <Message text={model.connectError()} retry={model.retry} />
          )}
        </View>
        <View style={{ ...row, paddingTop: 16, borderTopColor: colors().line, borderTopWidth: 1, gap: 9 }}>
          <Mark size={38} />
          <View style={{ gap: 3 }}>
            <Text style={{ color: colors().ink, fontSize: 14, fontWeight: 600 }}>
              {"Ratash " + (appInfo().version ?? "")}
            </Text>
            <Text style={{ color: colors().muted, fontSize: 12 }}>
              Closing or quitting the app leaves TUN running.
            </Text>
          </View>
        </View>
      </Scroll>
    </View>
  );
}
