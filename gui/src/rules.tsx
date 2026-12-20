import { computed, List, signal, Text, View } from "nsh";
import { Input } from "nsh/base";
import type { Rule, RulePage } from "ratash-native";
import { searchField, windowed } from "./list";
import { errorText, type WithModel } from "./model";
import {
  Actions,
  Band,
  Button,
  colors,
  Column,
  ellipsis,
  Empty,
  Field,
  figures,
  Header,
  Message,
  row,
  Search,
  Sheet,
} from "./ui";

type Edit = { kind: "add" | "edit" | "remove"; item?: Rule; count: number; generation: string };

function RuleEditor(props: WithModel & { edit: Edit; close: () => void }) {
  const { model, edit, close } = props;
  const removing = edit.kind === "remove";
  const adding = edit.kind === "add";
  const draft = signal(adding ? "" : (edit.item?.text ?? ""));
  const position = signal(String((edit.item?.index ?? edit.count) + 1));
  const target = computed(() => (draft() ? model.port.target(draft()) : null));
  const valid = computed(
    () => /^\d+$/.test(position()) && Number(position()) > 0 && Number(position()) <= edit.count + 1,
  );
  const stale = computed(() => edit.generation !== model.revision());
  const error = signal("");
  const resolving = signal(false);
  const blocked = () => model.busy() || resolving();
  const disabled = () =>
    blocked() || stale() || !valid() || (!removing && (!target() || (!adding && draft() === edit.item?.text)));
  async function save() {
    if (disabled()) return;
    const generation = edit.generation;
    const rule = draft();
    error.set("");
    resolving.set(true);
    try {
      let success = false;
      if (adding) {
        const index = Number(position()) - 1;
        let before: string | undefined;
        if (index < edit.count) {
          before = (await model.port.rules(generation, "", index)).rows[0]?.text;
          if (!before) throw new Error("That position has changed. Reopen the list and try again.");
        }
        success = await model.run({ kind: "addRule", generation, rule, before }, error.set);
      } else if (edit.item) {
        success = await model.run(
          removing
            ? { kind: "removeRule", generation, rule: edit.item.text }
            : { kind: "replaceRule", generation, previous: edit.item.text, rule },
          error.set,
        );
      }
      if (success) close();
    } catch (e) {
      error.set(errorText(e));
    } finally {
      resolving.set(false);
    }
  }
  const input = () => ({
    height: 34,
    borderRadius: 7,
    borderWidth: 1,
    borderColor: colors().border,
    paddingHorizontal: 9,
    color: colors().ink,
    backgroundColor: colors().panel,
    fontSize: 13,
  });
  return (
    <Sheet
      title={adding ? "Insert rule" : removing ? "Delete rule?" : "Edit rule"}
      width={504}
      close={close}
      blocked={blocked()}
    >
      {removing ? (
        <Text
          style={{ fontSize: 13, lineHeight: 19, fontFamily: "Menlo", color: colors().ink, numberOfLines: 5 }}
        >
          {draft()}
        </Text>
      ) : (
        <Input
          testID="rule"
          autoFocus
          value={draft()}
          onChange={(e) => draft.set(e.value)}
          accessibilityLabel="Rule string"
          autoCorrect={false}
          placeholder="DOMAIN,example.com,DIRECT"
          maxLength={16384}
          style={{ ...input(), fontFamily: "Menlo" }}
          focusStyle={{ borderColor: colors().blue }}
          readonly={blocked()}
        />
      )}
      {adding ? (
        <View style={{ ...row, gap: 10 }}>
          <Text style={{ color: colors().muted, fontSize: 13, width: 104 }}>Position</Text>
          <Input
            testID="position"
            keyboardType="numeric"
            maxLength={5}
            value={position()}
            onChange={(e) => position.set(e.value)}
            style={{ ...input(), width: 70 }}
            focusStyle={{ borderColor: colors().blue }}
            readonly={blocked()}
          />
          <Text style={{ color: valid() ? colors().muted : colors().red, fontSize: 13 }}>
            {"of " + (edit.count + 1)}
          </Text>
        </View>
      ) : (
        <Field label="Position" value={position()} />
      )}
      <Field
        label="Target"
        value={target() ?? (draft() ? "Invalid rule string" : "—")}
        color={target() ? colors().blue : colors().muted}
      />
      {stale() ? (
        <Message text="The configuration changed. Close this editor and reopen the rule." />
      ) : (
        !!error() && <Message text={error()} />
      )}
      <Actions blocked={blocked()} close={close}>
        <Button
          label={blocked() ? "Applying…" : removing ? "Delete" : "Save and apply"}
          primary
          danger={removing}
          id="save-rule"
          disabled={disabled()}
          onPress={() => void save()}
        />
      </Actions>
    </Sheet>
  );
}

export function Rules(props: WithModel) {
  const model = props.model;
  const search = searchField(model);
  const edit = signal<Edit | null>(null);
  const data = windowed<Rule, RulePage>(
    () => JSON.stringify([search.query(), model.session(), model.revision()]),
    () => model.revision() + "/" + model.reload(),
    (offset) => model.port.rules(model.revision(), search.query(), offset),
  );
  function open(kind: Edit["kind"], item?: Rule) {
    const page = data.head();
    if (!page || data.loading() || data.error() || (!item && kind !== "add")) return;
    edit.set({ kind, item, count: page.count, generation: model.revision() });
  }
  return (
    <View style={{ flex: 1 }}>
      <Header title="Rules" badge={String(data.length())}>
        <Search {...search} placeholder="Search rules" />
        <Button
          icon="plus"
          label="Insert rule"
          id="add-rule"
          primary
          onPress={() => open("add")}
          disabled={!data.head() || model.busy()}
        />
      </Header>
      {!!data.error() && (
        <View style={{ marginHorizontal: 25 }}>
          <Message text={data.error()} retry={model.refresh} />
        </View>
      )}
      <Band>
        <Column label="#" width={50} pad={8} />
        <Column label="Match" grow={2} />
        <Column label="Target" />
        <View style={{ width: 89 }} />
      </Band>
      {!data.length() && !data.loading() && !data.error() ? (
        <Empty icon="rules" title={search.query() ? "No matching rules" : "No local rules"} />
      ) : (
        <List<number>
          each={data.source()}
          style={{ flex: 1, marginHorizontal: 16 }}
          ref={data.bind}
          estimatedItemSize={54}
          testID="rules"
          onViewableItemsChange={data.view}
        >
          {(index) => {
            const rule = computed(() => data.row(index()));
            return (
              <View
                style={{ ...row, height: 54, paddingHorizontal: 9, borderRadius: 7 }}
                hoverStyle={{ backgroundColor: colors().panel }}
              >
                <Text style={{ ...figures, width: 50, paddingLeft: 8, fontSize: 12, color: colors().muted }}>
                  {(rule()?.index ?? index()) + 1}
                </Text>
                <View
                  style={{ flex: 2, minWidth: 0, gap: 3, paddingRight: 12 }}
                  tooltip={<Text>{rule()?.text}</Text>}
                >
                  <Text style={{ ...ellipsis, fontSize: 14, color: colors().ink, fontWeight: 520 }}>
                    {rule()?.value || rule()?.kind}
                  </Text>
                  {!!rule()?.value && (
                    <Text style={{ ...ellipsis, fontSize: 11, color: colors().muted }}>{rule()?.kind}</Text>
                  )}
                </View>
                <Text
                  style={{
                    ...ellipsis,
                    flex: 1,
                    fontSize: 13,
                    color: rule()?.valid ? colors().secondary : colors().orange,
                  }}
                >
                  {rule()?.target}
                </Text>
                <View style={{ ...row, gap: 3, width: 89, justifyContent: "flex-end" }}>
                  <Button
                    small
                    quiet
                    icon="plus"
                    hint="Insert before"
                    id={"before-" + index()}
                    onPress={() => open("add", rule())}
                  />
                  <Button
                    small
                    quiet
                    icon="edit"
                    hint="Edit rule"
                    id={"edit-" + index()}
                    onPress={() => open("edit", rule())}
                  />
                  <Button
                    small
                    quiet
                    icon="trash"
                    hint="Delete rule"
                    id={"delete-" + index()}
                    onPress={() => open("remove", rule())}
                  />
                </View>
              </View>
            );
          }}
        </List>
      )}
      <Text
        style={{
          paddingHorizontal: 26,
          paddingVertical: 12,
          fontSize: 12,
          color: colors().muted,
          borderTopColor: colors().line,
          borderTopWidth: 1,
        }}
      >
        Local rules replace subscription rules. The first match wins.
      </Text>
      {edit() && <RuleEditor model={model} edit={edit()!} close={() => edit.set(null)} />}
    </View>
  );
}
