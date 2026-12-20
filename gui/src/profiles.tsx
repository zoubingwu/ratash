import { cleanup, effect, List, signal, Text, View } from "nsh";
import { Input } from "nsh/base";
import type { Profile } from "ratash-native";
import { Icon } from "./icons";
import { dateTime, errorText, type WithModel } from "./model";
import { Actions, Button, colors, ellipsis, Empty, Header, Message, row, Sheet } from "./ui";

function AddProfile(props: WithModel & { close: () => void }) {
  const { model, close } = props;
  const url = signal("");
  const error = signal("");
  const first = !model.configured();
  async function save() {
    if (!url().trim() || model.busy()) return;
    if (!/^https?:\/\/[^\s]+$/i.test(url().trim())) {
      error.set("Enter a valid HTTP or HTTPS subscription URL.");
      return;
    }
    error.set("");
    if (await model.run({ kind: "addProfile", url: url().trim() }, error.set)) {
      url.set("");
      close();
      if (first) model.navigate("Proxies");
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
      {first && (
        <Text style={{ color: colors().secondary, fontSize: 13, lineHeight: 19 }}>
          Ratash will use this profile’s rules to route system traffic and DNS through TUN. You can stop TUN
          from the menu bar.
        </Text>
      )}
      {!!error() && <Message text={error()} />}
      <Actions close={close} blocked={model.busy()}>
        <Button
          primary
          id="confirm-add"
          label={model.busy() ? "Validating…" : first ? "Add and enable TUN" : "Add profile"}
          onPress={() => void save()}
          disabled={model.busy() || !url().trim()}
        />
      </Actions>
    </Sheet>
  );
}

export function Welcome(props: WithModel) {
  const model = props.model;
  const adding = signal(false);
  return (
    <View style={{ flex: 1 }} desktop={{ windowDrag: true }}>
      <Empty
        title="Add your first subscription"
        detail="TUN is off. Import a Clash subscription to start using Ratash."
      >
        <Button
          primary
          icon="plus"
          label="Add subscription"
          id="add-profile"
          onPress={() => adding.set(true)}
        />
      </Empty>
      {adding() && <AddProfile model={model} close={() => adding.set(false)} />}
    </View>
  );
}

export function Profiles(props: WithModel) {
  const model = props.model;
  const profiles = signal<Profile[]>([]);
  const adding = signal(false);
  const removing = signal<Profile | null>(null);
  const removeError = signal("");
  const loadError = signal("");
  const now = signal(0);
  const timer = setInterval(() => now.update((n) => n + 1), 15000);
  cleanup(() => clearInterval(timer));
  effect(() => {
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
          label="Add subscription"
          onPress={() => adding.set(true)}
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
        style={{ flex: 1, marginHorizontal: 25 }}
        estimatedItemSize={110}
      >
        {(item) => (
          <View style={{ gap: 8, paddingVertical: 16, borderTopColor: colors().line, borderTopWidth: 1 }}>
            <View style={{ ...row, gap: 10 }}>
              <Icon name="profiles" color={item().active ? colors().blue : colors().muted} size={20} />
              <Text style={{ ...ellipsis, fontSize: 16, fontWeight: 610, color: colors().ink, flexShrink: 1 }}>
                {item().name}
              </Text>
              {item().active && (
                <Text style={{ color: colors().green, fontSize: 12, fontWeight: 600 }}>Active</Text>
              )}
              <View style={{ flex: 1 }} />
              {!item().active && (
                <Button
                  small
                  label="Activate"
                  disabled={model.busy()}
                  onPress={() => void model.run({ kind: "useProfile", id: item().id })}
                />
              )}
              <Button
                small
                icon="refresh"
                disabled={model.busy()}
                label={changing(item().id) ? "Refreshing…" : "Refresh"}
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
            </View>
            <Text style={{ ...ellipsis, marginLeft: 30, fontSize: 13, color: colors().secondary }}>
              {item().url}
            </Text>
            <Text style={{ marginLeft: 30, fontSize: 12, color: colors().muted }}>
              {"Updated " + dateTime(item().updated) + "    ·    Next refresh " + dateTime(item().next)}
            </Text>
            {!!item().error && <Message text={item().error ?? ""} />}
          </View>
        )}
      </List>
      {adding() && <AddProfile model={model} close={() => adding.set(false)} />}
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
