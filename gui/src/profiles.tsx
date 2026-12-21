import { effect, List, signal, Text, View } from "nsh";
import { Input } from "nsh/base";
import type { Profile } from "ratash-native";
import { Icon } from "./icons";
import { dateTime, errorText, type WithModel } from "./model";
import { Actions, Button, centered, colors, Fade, ellipsis, Empty, Header, Message, row, Sheet, surface } from "./ui";

export function AddProfile(props: WithModel & { close: () => void }) {
  const { model, close } = props;
  const url = signal("");
  const error = signal("");
  const first = () => model.needsSetup();
  const connects = () => first() || model.disconnected();
  async function save() {
    if (!url().trim() || model.busy()) return;
    if (!/^https?:\/\/[^\s]+$/i.test(url().trim())) {
      error.set("Enter a valid HTTP or HTTPS subscription URL.");
      return;
    }
    error.set("");
    const initial = first();
    if (await model.run({ kind: "addProfile", url: url().trim() }, error.set)) {
      url.set("");
      close();
      if (initial) model.navigate("Proxies");
    }
  }
  return (
    <Sheet title="Add subscription" close={close} blocked={model.busy()}>
      <Input
        autoFocus
        masked
        keyboardType="url"
        testID="url"
        accessibilityLabel="Subscription URL"
        placeholder="Subscription URL"
        value={url()}
        onChange={(e) => url.set(e.value)}
        autoCorrect={false}
        onSubmit={() => void save()}
        readonly={model.busy()}
        style={{
          height: 36,
          paddingHorizontal: 10,
          fontSize: 14,
          borderWidth: 1,
          borderRadius: 7,
          color: colors().ink,
          backgroundColor: colors().panel,
          borderColor: colors().border,
        }}
        focusStyle={{ borderColor: colors().blue }}
      />
      {connects() && (
        <Text style={{ color: colors().secondary, fontSize: 13, lineHeight: 19 }}>
          {first()
            ? "Adding this subscription connects Ratash and routes system traffic and DNS through its rules."
            : "Ratash will connect using your saved profile before adding this subscription."}
        </Text>
      )}
      {!!error() && <Message text={error()} />}
      <Actions close={close} blocked={model.busy()}>
        <Button
          primary
          id="confirm-add"
          label={model.busy() ? "Validating…" : connects() ? "Add and connect" : "Add profile"}
          onPress={() => void save()}
          disabled={model.busy() || !url().trim()}
        />
      </Actions>
    </Sheet>
  );
}

type ProfileViewProps = WithModel & { add: () => void };

export function Welcome(props: ProfileViewProps) {
  const model = props.model;
  return (
    <View style={{ flex: 1 }} desktop={{ windowDrag: true }}>
      {model.page() === "Profiles" && <Header title="Profiles" />}
      <Empty
        title={model.needsSetup() ? "Add your first subscription" : "Disconnected"}
        detail={model.needsSetup()
          ? "Import a Clash subscription to connect with Ratash."
          : "Connect to manage your saved profiles."}
      >
        <Button
          primary
          icon="plus"
          label="Add subscription"
          id="add-profile"
          onPress={props.add}
        />
      </Empty>
    </View>
  );
}

export function Profiles(props: ProfileViewProps) {
  const model = props.model;
  const profiles = signal<Profile[]>([]);
  const removing = signal<Profile | null>(null);
  const removeError = signal("");
  const loadError = signal("");
  const now = signal(0);
  effect(() => {
    if (!model.onScreen()) return;
    const timer = setInterval(() => now.update((n) => n + 1), 15000);
    return () => clearInterval(timer);
  });
  effect(() => {
    if (!model.onScreen()) return;
    model.session();
    model.reload();
    model.revision();
    now();
    let active = true;
    void model.port
      .profiles()
      .then((rows) => {
        if (active) {
          profiles.set(rows);
          loadError.set("");
        }
      })
      .catch((error) => {
        if (active) loadError.set(errorText(error));
      });
    return () => {
      active = false;
    };
  });
  function changing(id: string) {
    const action = model.pending();
    return action?.kind === "refreshProfile" && action.id === id;
  }
  async function remove() {
    const profile = removing();
    if (profile && (await model.run({ kind: "removeProfile", id: profile.id }, removeError.set)))
      removing.set(null);
  }
  return (
    <View style={{ flex: 1 }}>
      <Header title="Profiles" badge={String(profiles().length)}>
        <Button
          primary
          icon="plus"
          id="add-profile"
          label="Add profile"
          onPress={props.add}
          disabled={model.busy()}
        />
      </Header>
      {!!loadError() && (
        <View style={{ marginHorizontal: 25, marginBottom: 12 }}>
          <Message text={loadError()} retry={model.refresh} />
        </View>
      )}
      <List
        each={profiles()}
        keyExtractor={(p) => p.id}
        style={{ flex: 1, marginHorizontal: 18 }}
        contentStyle={{ gap: 10, paddingHorizontal: 4, paddingTop: 2, paddingBottom: 20 }}
        estimatedItemSize={95}
      >
        {(item) => (
          <View style={{ ...surface(), gap: 6, paddingVertical: 13, paddingHorizontal: 16 }}>
            <Fade value={item().active} style={{ ...row, gap: 10 }}>
              <View
                style={{ ...centered, width: 33, height: 33, backgroundColor: colors().wash, borderRadius: 10 }}
              >
                <Icon name="profiles" color={colors().blue} size={19} />
              </View>
              <Text style={{ ...ellipsis, fontSize: 16, fontWeight: 610, color: colors().ink, flexShrink: 1 }}>
                {item().name}
              </Text>
              <View style={{ flex: 1 }} />
              {item().active ? (
                <View
                  style={{
                    ...row,
                    gap: 4,
                    borderRadius: 12,
                    paddingHorizontal: 10,
                    height: 24,
                    backgroundColor: colors().fast + "18",
                  }}
                >
                  <Icon name="check" color={colors().green} size={13} weight={2.7} />
                  <Text style={{ color: colors().green, fontSize: 12, fontWeight: 600 }}>Active</Text>
                </View>
              ) : (
                <Button
                  small
                  label="Activate"
                  disabled={model.busy()}
                  onPress={() => void model.run({ kind: "useProfile", id: item().id })}
                />
              )}
              <Button
                small
                quiet
                icon="refresh"
                disabled={model.busy()}
                hint={changing(item().id) ? "Refreshing…" : "Refresh " + item().name}
                onPress={() => void model.run({ kind: "refreshProfile", id: item().id })}
              />
              {!item().active && (
                <Button
                  quiet
                  small
                  icon="trash"
                  hint={"Remove " + item().name}
                  id={"remove-" + item().id}
                  disabled={model.busy()}
                  onPress={() => {
                    removeError.set("");
                    removing.set(item());
                  }}
                />
              )}
            </Fade>
            <Text style={{ ...ellipsis, marginLeft: 43, fontSize: 13, color: colors().secondary }}>
              {item().url}
            </Text>
            <Text style={{ marginLeft: 43, fontSize: 12, color: colors().muted }}>
              {"Updated " + dateTime(item().updated) + "    ·    Next refresh " + dateTime(item().next)}
            </Text>
            {!!item().error && <Message text={item().error ?? ""} />}
          </View>
        )}
      </List>
      {removing() && (
        <Sheet title="Remove profile?" blocked={model.busy()} close={() => removing.set(null)}>
          <Text style={{ color: colors().secondary, fontSize: 14, lineHeight: 20 }}>
            {"Remove “" + removing()?.name + "” and its saved node selections? Your local rules will be kept."}
          </Text>
          {!!removeError() && <Message text={removeError()} />}
          <Actions close={() => removing.set(null)} blocked={model.busy()}>
            <Button
              primary
              danger
              label="Remove"
              id="confirm-remove"
              onPress={() => void remove()}
              disabled={model.busy()}
            />
          </Actions>
        </Sheet>
      )}
    </View>
  );
}
