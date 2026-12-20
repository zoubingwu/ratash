import { cleanup, computed, effect, keymap, List, signal, Text, View } from "nsh";
import { Menu } from "nsh/desktop";
import type { Node, NodePage } from "ratash-native";
import { Icon } from "./icons";
import { dateTime, type WithModel } from "./model";
import { searchField, windowed } from "./list";
import { Button, colors, ellipsis, Empty, figures, Header, Message, row, Search } from "./ui";

function Latency(props: { node: Node; index: number; disabled: boolean; test: () => void }) {
  const node = () => props.node;
  const delay = () => node().delay;
  const tint = () =>
    node().testing || node().queued || node().stale || node().issue
      ? colors().muted
      : node().failed
        ? colors().red
        : delay() == null
          ? colors().secondary
          : delay()! <= 160
            ? colors().green
            : delay()! <= 300
              ? colors().orange
              : colors().red;
  const label = () => {
    if (node().testing) return "Testing…";
    if (node().queued) return "Queued";
    if (node().failed) return "Failed";
    return delay() == null ? "Test" : delay() + " ms";
  };
  return (
    <View
      role="button"
      testID={"test-" + props.index}
      accessibilityLabel={"Test " + node().name}
      disabled={props.disabled || node().testing}
      tooltip={
        <Text>
          {node().queued
            ? "Test this node next"
            : node().tested
              ? "Last test · " + dateTime(node().tested)
              : "Test latency"}
        </Text>
      }
      onPress={props.test}
      style={{ ...row, gap: 3, paddingHorizontal: 6, height: 25, borderRadius: 6 }}
      hoverStyle={{ backgroundColor: colors().hover }}
    >
      <Icon name={node().stale ? "refresh" : "bolt"} size={13} weight={2.2} color={tint()} />
      <Text style={{ ...figures, fontSize: 12, fontWeight: 570, color: tint() }}>{label()}</Text>
    </View>
  );
}

export function Proxies(props: WithModel) {
  const model = props.model;
  const search = searchField(model);
  const group = signal("");
  const byDelay = signal(false);
  const cursor = signal(-1);
  const columns = signal(3);
  const tick = signal(0);
  const selected = computed(() => model.status()?.nodeId ?? "");
  const changes = computed(() =>
    [model.session(), model.revision(), group(), model.reload(), selected(), tick()].join("/"),
  );
  const data = windowed<Node, NodePage>(
    () => JSON.stringify([group(), search.query(), byDelay(), model.session(), model.revision()]),
    changes,
    (offset, reload) => model.port.nodes(model.revision(), group(), search.query(), byDelay(), offset, reload),
  );
  // Display the acknowledged selection while the next complete catalog is loading.
  const confirmed = signal<string | null>(null);
  effect(() => {
    data.head();
    confirmed.set(null);
  });
  const selectedId = computed(() => confirmed() ?? data.head()?.selectedId);
  const isSelected = (node?: Node) => (node?.id && selectedId() ? node.id === selectedId() : !!node?.selected);
  let lastPoll = Date.now();
  let pollUntil = 0;
  const timer = setInterval(() => {
    const testing =
      Date.now() < pollUntil ||
      model.status()?.testing ||
      data.head()?.rows.some((node) => node.testing || node.queued);
    if (!data.refreshing() && !model.busy() && Date.now() - lastPoll >= (testing ? 1600 : 10000)) {
      lastPoll = Date.now();
      tick.update((n) => n + 1);
    }
  }, 1000);
  cleanup(() => clearInterval(timer));
  effect(() => {
    model.profile();
    group.set("");
  });
  effect(() => {
    search.query();
    byDelay();
    group();
    cursor.set(-1);
  });
  const current = computed(() => data.head()?.group);
  const findGroup = (name: string) => data.head()?.groups.find((g) => g.name === name);
  async function choose(node?: Node) {
    const parent = current();
    if (!node || !parent || model.busy() || data.loading() || data.error()) return;
    if (node.group) {
      const next = findGroup(node.name);
      if (next) {
        search.query.set("");
        group.set(next.id);
      }
    } else if (node.id && parent.selectable && !node.issue && !isSelected(node)) {
      const generation = model.revision();
      if (
        (await model.select(parent, node.id, node.name, generation)) &&
        generation === model.revision() &&
        parent.id === current()?.id
      )
        confirmed.set(node.id);
    }
  }
  function pickGroup() {
    const groups = data.head()?.groups;
    if (!groups) return;
    void Menu.popup(
      groups.map((item) => ({
        label: item.name,
        checked: item.id === current()?.id,
        onSelect: () => {
          search.query.set("");
          group.set(item.id);
        },
      })),
    );
  }
  function test(node?: string) {
    // Even a fast probe can finish between two status samples.
    pollUntil = Date.now() + 12000;
    void model.run({ kind: "probe", generation: model.revision(), node });
  }
  function move(delta: number, absolute = false) {
    if (!data.length() || data.loading()) return;
    const next = absolute ? delta : cursor() < 0 ? 0 : cursor() + delta;
    cursor.set(Math.max(0, Math.min(data.length() - 1, next)));
    data.scroll(cursor());
  }
  keymap.bind(
    {
      up: () => move(-columns()),
      down: () => move(columns()),
      end: () => move(data.length() - 1, true),
      home: () => move(0, true),
    },
    { when: "always", repeat: true },
  );
  const navigating = computed(() => cursor() >= 0);
  effect(() => {
    if (!navigating()) return;
    return keymap.bind(
      {
        left: () => move(-1),
        right: () => move(1),
        escape: () => cursor.set(-1),
        enter: () => choose(data.row(cursor())),
      },
      { when: "always" },
    );
  });
  const busy = () => model.busy() || data.loading() || !!data.error();
  const switching = (id?: string | null) => {
    const action = model.pending();
    return action?.kind === "select" && action.node === id;
  };
  return (
    <View
      style={{ flex: 1 }}
      onLayout={({ bounds }) => columns.set(Math.max(2, Math.floor((bounds.size.width - 42) / 185)))}
    >
      <Header title="Proxies">
        <Search {...search} placeholder="Search nodes" submit={() => choose(data.row(Math.max(0, cursor())))} />
        <Button
          icon="speed"
          label="Test all"
          onPress={() => test()}
          disabled={busy() || !model.online() || !model.status()?.hasProbes}
        />
      </Header>
      <View style={{ ...row, gap: 10, marginHorizontal: 25, marginBottom: 12 }}>
        <View
          testID="group"
          role="button"
          focusable
          onPress={pickGroup}
          style={{
            ...row,
            gap: 8,
            borderRadius: 7,
            paddingHorizontal: 10,
            height: 31,
            maxWidth: "46%",
            backgroundColor: colors().wash,
          }}
          hoverStyle={{ opacity: 0.8 }}
        >
          <Icon name="profiles" size={16} color={colors().blue} />
          <Text style={{ ...ellipsis, flexShrink: 1, fontSize: 14, fontWeight: 600, color: colors().blue }}>
            {current()?.name ?? "Proxy groups"}
          </Text>
          <Icon name="down" size={14} weight={2.3} color={colors().blue} />
        </View>
        <Text style={{ fontSize: 13, color: colors().muted }}>
          {data.head() ? data.length() + (data.length() === 1 ? " node" : " nodes") : "Loading…"}
        </Text>
        <View style={{ flex: 1 }} />
        {data.head()?.selectedIndex != null && (
          <Button
            small
            quiet
            icon="locate"
            id="locate"
            hint={"Show selected node · " + data.head()?.selected}
            disabled={busy() || confirmed() != null}
            onPress={() => {
              const index = data.head()?.selectedIndex;
              if (index != null) move(index, true);
            }}
          />
        )}
        <Button
          small
          quiet
          icon="sort"
          label={byDelay() ? "By latency" : "Default order"}
          id="sort"
          onPress={() => byDelay.set(!byDelay())}
        />
      </View>
      {current() && !current()?.selectable && (
        <View style={{ marginHorizontal: 25, marginBottom: 8 }}>
          <Message
            warning
            text={
              (current()?.kind ?? "Automatic") +
              " chooses automatically" +
              (data.head()?.selected ? " · " + data.head()?.selected : ".")
            }
          />
        </View>
      )}
      {!!data.error() && (
        <View style={{ marginHorizontal: 25, marginBottom: 8 }}>
          <Message
            text={data.error()}
            retry={() => {
              group.set("");
              model.refresh();
            }}
          />
        </View>
      )}
      {!data.length() && !data.loading() && !data.error() ? (
        <Empty icon="search" title={search.query() ? "No matching nodes" : "No nodes in this group"} />
      ) : (
        <List<number>
          testID="nodes"
          style={{ flex: 1, marginHorizontal: 25 }}
          ref={data.bind}
          numColumns={columns()}
          contentStyle={{ gap: 8, paddingTop: 3, paddingBottom: 20 }}
          each={data.source()}
          onViewableItemsChange={data.view}
          estimatedItemSize={60}
        >
          {(index) => {
            const node = computed(() => data.row(index()));
            const name = () => node()?.name ?? "";
            const selected = () => isSelected(node());
            const focused = () => cursor() === index();
            const problem = () => node()?.issue;
            const changing = () => switching(node()?.id);
            const detail = () =>
              changing()
                ? "Switching…"
                : (problem() ??
                  [node()?.kind, node()?.provider, node()?.stale && "Stale"].filter(Boolean).join(" · "));
            return (
              <View
                style={{
                  height: 60,
                  minWidth: 0,
                  borderRadius: 10,
                  borderCurve: "continuous",
                  backgroundColor: selected()
                    ? colors().wash
                    : focused()
                      ? colors().hover
                      : colors().background,
                  borderWidth: focused() ? 2 : 1,
                  borderColor: focused() || selected() ? colors().blue : colors().border,
                }}
                hoverStyle={{ borderColor: colors().blue }}
              >
                <View
                  role="button"
                  testID={"node-" + index()}
                  accessibilityLabel={name()}
                  accessibilityState={{ selected: selected(), busy: changing() }}
                  accessibilityDescription={detail()}
                  tooltip={<Text>{[name(), detail()].filter(Boolean).join("\n")}</Text>}
                  disabled={!node() || !!problem() || (!node()?.group && !current()?.selectable) || busy()}
                  onPress={() => choose(node())}
                  style={{
                    flex: 1,
                    minWidth: 0,
                    gap: 5,
                    justifyContent: "center",
                    paddingHorizontal: focused() ? 10 : 11,
                    opacity: problem() ? 0.72 : 1,
                  }}
                >
                  <View style={{ ...row, gap: 5 }}>
                    <Text
                      style={{
                        ...ellipsis,
                        textOverflow: "ellipsis-middle",
                        flex: 1,
                        fontSize: 14,
                        fontWeight: selected() ? 640 : 540,
                        color: selected() ? colors().blue : colors().ink,
                      }}
                    >
                      {name()}
                    </Text>
                    {selected() ? (
                      <View
                        style={{
                          alignItems: "center",
                          justifyContent: "center",
                          width: 16,
                          height: 16,
                          borderRadius: 8,
                          backgroundColor: colors().primary,
                        }}
                      >
                        <Icon name="check" size={12} weight={3} color="#ffffff" />
                      </View>
                    ) : (
                      node()?.group && <Icon name="next" size={14} color={colors().muted} />
                    )}
                  </View>
                  <Text
                    style={{
                      ...ellipsis,
                      marginRight: node()?.canTest ? 69 : 0,
                      fontSize: 12,
                      color: problem() ? colors().orange : changing() ? colors().blue : colors().muted,
                    }}
                  >
                    {detail()}
                  </Text>
                </View>
                {node()?.canTest && (
                  <View style={{ position: "absolute", right: 4, bottom: 4 }}>
                    <Latency
                      node={node()!}
                      index={index()}
                      disabled={busy() || !model.online()}
                      test={() => {
                        const id = node()?.id;
                        if (id) test(id);
                      }}
                    />
                  </View>
                )}
              </View>
            );
          }}
        </List>
      )}
    </View>
  );
}
