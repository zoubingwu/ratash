import { batch, Canvas, computed, effect, keymap, List, reduceMotion, signal, Text, untracked, View } from "nsh";
import { Menu } from "nsh/desktop";
import type { Node, NodePage } from "ratash-native";
import { Icon } from "./icons";
import { dateTime, type WithModel } from "./model";
import { windowed } from "./list";
import { Panorama, place, Region } from "./places";
import { Button, centered, colors, Fade, ellipsis, Empty, figures, Hint, Message, row, surface, transition } from "./ui";

const orders = ["Default", "Latency", "Name"] as const;

// URLTest groups carry a selection ID in their parent selector.
const opensGroup = (node?: Node) => !!node?.group && !node.id;

function Summary(props: { node?: Node | null; online: boolean; height: number; locate?: () => void }) {
  const name = computed(() => props.node?.name ?? "");
  const title = computed(() => place(name()).title);
  const measured = () =>
    props.online &&
    props.node?.delay != null &&
    !props.node?.stale &&
    !props.node?.failed &&
    !props.node?.issue;
  return (
    <Fade
      value={name()}
      duration={190}
      desktop={{ windowDrag: true }}
      style={{
        ...surface(),
        marginHorizontal: 18,
        marginTop: props.height < 140 ? 14 : 18,
        height: props.height,
        overflow: "hidden",
        borderRadius: 20,
        justifyContent: "center",
        backgroundColor: colors().wash,
      }}
    >
      <Panorama name={title()} online={props.online} />
      <View
        role={props.locate ? "button" : undefined}
        testID="locate"
        disabled={!props.locate}
        accessibilityLabel={props.locate ? "Show selected node · " + name() : name()}
        tooltip={
          name() ? <Hint text={[name(), props.node?.provider].filter(Boolean).join(" · ")} /> : undefined
        }
        onPress={() => props.locate?.()}
        style={{ alignSelf: "flex-start", maxWidth: "54%", paddingLeft: 25, gap: 8 }}
      >
        <Text
          style={{
            ...ellipsis,
            textOverflow: "ellipsis-middle",
            fontSize: title().length > 18 ? 25 : props.height < 140 ? 32 : 37,
            letterSpacing: -1.05,
            fontWeight: 695,
            color: colors().title,
          }}
        >
          {title() || "Proxies"}
        </Text>
        {props.node && (
          <View style={{ ...row, gap: 7 }}>
            {measured() && <Icon name="pulse" size={17} weight={2} color={colors().caption} />}
            <Text
              style={{
                ...ellipsis,
                ...figures,
                flexShrink: 1,
                fontSize: 13,
                fontWeight: 510,
                color: colors().caption,
              }}
            >
              {[measured() && props.node?.delay + " ms", props.node?.issue ?? props.node?.kind]
                .filter(Boolean)
                .join("  ·  ")}
            </Text>
          </View>
        )}
      </View>
    </Fade>
  );
}

// A catalog refresh returns new objects even for unchanged visible cells.
function sameNode(a?: Node, b?: Node) {
  if (!a || !b) return a === b;
  const keys = Object.keys(a) as (keyof Node)[];
  return keys.length === Object.keys(b).length && keys.every((key) => a[key] === b[key]);
}

function Latency(props: {
  node: Node;
  selected: boolean;
  narrow: boolean;
  index: number;
  disabled: boolean;
  test: () => void;
}) {
  const label = () => {
    const node = props.node;
    if (node.testing) return "Testing…";
    if (node.queued) return "Queued";
    if (node.failed) return "Failed";
    return node.delay == null ? "Test" : node.delay + " ms";
  };
  const measured = () => {
    const n = props.node;
    return !n.testing && !n.queued && !n.stale && !n.issue && !n.failed && n.delay != null;
  };
  const ink = () => (props.selected ? "#ffffff" : props.node.failed ? colors().red : colors().muted);
  return (
    <View
      role="button"
      testID={"test-" + props.index}
      accessibilityLabel={"Test " + props.node.name}
      disabled={props.disabled || props.node.testing}
      tooltip={
        <Hint
          text={
            props.node.queued
              ? "Test this node next"
              : props.node.tested
                ? (props.node.stale ? "Stale · " : "Last test · ") + dateTime(props.node.tested)
                : "Test latency"
          }
        />
      }
      onPress={props.test}
      style={{
        ...row,
        position: "absolute",
        left: props.narrow ? 36 : 45,
        bottom: 6,
        gap: 5,
        height: 19,
        paddingHorizontal: 4,
        borderRadius: 6,
        ...transition("background-color", 110),
      }}
      hoverStyle={{ backgroundColor: props.selected ? "#ffffff33" : colors().hover }}
    >
      {measured() ? (
        <Canvas
          style={{ width: 12, height: 11 }}
          draw={(cx) => {
            const delay = props.node.delay!;
            const strength = delay < 145 ? 3 : delay <= 208 ? 2 : 1;
            const color = strength === 3 ? colors().fast : strength === 2 ? colors().orange : colors().red;
            for (let i = 0; i < 3; i++) {
              const height = 4 + 3 * i;
              cx.fillStyle = props.selected
                ? i < strength
                  ? "#ffffff"
                  : "#ffffff56"
                : i < strength
                  ? color
                  : colors().bars;
              cx.beginPath();
              cx.roundRect(4 * i, 11 - height, 2.5, height, 1);
              cx.fill();
            }
          }}
        />
      ) : (
        <Icon
          name={props.node.stale || props.node.failed ? "refresh" : "bolt"}
          size={12}
          weight={2}
          color={ink()}
        />
      )}
      <Text style={{ ...figures, fontSize: 11.5, fontWeight: 490, color: ink() }}>{label()}</Text>
    </View>
  );
}

export function Proxies(props: WithModel) {
  const model = props.model;
  const group = signal(model.catalog()?.group.id ?? "");
  const order = signal<(typeof orders)[number]>("Default");
  const favoritesOnly = signal(false);
  const cursor = signal(-1);
  const columns = signal(4);
  const compact = signal(false);
  const narrow = signal(false);
  const bannerHeight = signal(142);
  const tick = signal(0);
  const offline = model.browsing;
  const revision = computed(() => (offline() ? model.catalog()!.generation : model.revision()));
  const profile = computed(() => (offline() ? model.catalog()!.profile : model.profile()));
  const favorites = (id: string) =>
    model.favorites().filter((item) => item.profile === profile() && item.groupId === id);
  const filter = computed(() => ({
    order: order(),
    cached: offline(),
    favorites: favoritesOnly() ? favorites(group()).map((item) => item.id) : undefined,
  }));
  const selected = computed(() => model.status()?.nodeId ?? "");
  const changes = computed(() =>
    [model.session(), revision(), group(), model.reload(), selected(), tick()].join("/"),
  );
  const data = windowed<Node, NodePage>(
    () => JSON.stringify([group(), filter(), model.session(), revision()]),
    changes,
    (offset, reload) => model.port.nodes(revision(), group(), filter(), offset, reload),
  );
  const current = computed(() => data.head()?.group);
  const confirmed = signal<Node | null>(null);
  effect(() => {
    const page = data.head();
    confirmed.set(null);
    if (page)
      untracked(() => {
        if (model.hasStatus())
          model.catalog.set({
            group: page.group,
            profile: profile(),
            generation: revision(),
            session: model.session(),
          });
      });
  });
  const picked = computed(() => (offline() ? model.choice()?.node : confirmed()) ?? data.head()?.selected);
  const isSelected = (node?: Node) => (node?.id && picked()?.id ? node.id === picked()?.id : !!node?.selected);
  let lastPoll = Date.now();
  let pollUntil = 0;
  effect(() => {
    if (!model.onScreen() || model.link() !== "live") return;
    const status = model.status();
    untracked(() => {
      const now = Date.now();
      const testing = now < pollUntil || status?.testing || data.head()?.rows.some((n) => n.testing || n.queued);
      if (!data.refreshing() && !model.busy() && now - lastPoll >= (testing ? 1600 : 10000)) {
        lastPoll = now;
        tick.update((n) => n + 1);
      }
    });
  });
  let owner = profile();
  effect(() => {
    if (profile() !== owner) {
      owner = profile();
      group.set("");
      favoritesOnly.set(false);
    }
  });
  effect(() => {
    filter();
    group();
    cursor.set(-1);
  });
  const busy = () => model.busy() || data.loading() || !!data.error();
  function showGroup(id: string, saved = false) {
    batch(() => {
      group.set(id);
      favoritesOnly.set(saved);
    });
  }
  async function choose(node?: Node) {
    const parent = current();
    if (!node || !parent || busy()) return;
    if (opensGroup(node)) {
      const next = data.head()?.groups.find((g) => g.name === node.name);
      if (!offline() && next) showGroup(next.id);
    } else if (node.id && parent.selectable && !node.issue && !isSelected(node)) {
      if (offline()) {
        model.choice.set(node.id === data.head()?.selected?.id ? null : { ...model.catalog()!, node });
        return;
      }
      const generation = revision();
      if (
        (await model.select(parent, node.id, node.name, generation)) &&
        generation === revision() &&
        parent.id === current()?.id
      )
        confirmed.set(node);
    }
  }
  function pickGroup() {
    const page = data.head();
    if (!page) return;
    const parent = page.group.id;
    void Menu.popup([
      { label: "Favorites", checked: favoritesOnly(), onSelect: () => showGroup(parent, true) },
      { type: "separator" },
      ...(offline() ? [page.group] : page.groups).map((item) => ({
        label: item.name,
        checked: !favoritesOnly() && item.id === parent,
        onSelect: () => showGroup(item.id),
      })),
    ]);
  }
  function sort() {
    void Menu.popup(
      orders.map((value) => ({ label: value, checked: value === order(), onSelect: () => order.set(value) })),
    );
  }
  function test(node?: string) {
    if (!model.online() || busy()) return;
    // Even a fast probe can finish between two status samples.
    pollUntil = Date.now() + 12000;
    void model.run({ kind: "probe", generation: revision(), node });
  }
  function options(node?: Node, point?: { x: number; y: number }) {
    const parent = current();
    if (!node?.id || !parent || busy()) return;
    const id = node.id;
    const saved = favorites(parent.id).find((item) => item.id === id);
    const generation = revision();
    const active = () => generation === revision() && parent.id === current()?.id && !busy();
    void Menu.popup(
      [
        { label: node.name + " · " + node.kind, disabled: true },
        model.online() &&
          node.canTest && {
            label: "Test latency",
            disabled: node.testing,
            onSelect: () => {
              if (active()) test(id);
            },
          },
        {
          label: saved ? "Remove favorite" : "Add favorite",
          onSelect: () => {
            if (!active()) return;
            model.favorites.update((items) =>
              saved
                ? items.filter((item) => item !== saved)
                : [{ profile: profile(), groupId: parent.id, id }, ...items].slice(0, 256),
            );
          },
        },
      ],
      point,
    );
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
  function locate() {
    const index = data.head()?.selectedIndex;
    if (index != null) move(index, true);
  }
  const probing = computed(() => model.pending()?.kind === "probe" || !!model.status()?.testing);
  const cardHeight = () => (compact() ? 52 : 56);
  return (
    <View
      style={{ flex: 1, minWidth: 0 }}
      onLayout={({ bounds }) => {
        const { width, height } = bounds.size;
        columns.set(Math.max(4, Math.floor((width - 26) / 167)));
        compact.set(height < 740);
        narrow.set(width < 705);
        bannerHeight.set(columns() > 4 ? Math.round(Math.min(188, height * 0.24)) : compact() ? 122 : 142);
      }}
    >
      <Summary
        node={picked()}
        online={model.online()}
        height={bannerHeight()}
        locate={
          data.head()?.selectedIndex != null && !busy() && !confirmed() && !model.choice() ? locate : undefined
        }
      />
      <View style={{ ...row, gap: 8, marginHorizontal: 18, height: compact() ? 50 : 54 }}>
        <View
          testID="group"
          role="button"
          focusable
          onPress={pickGroup}
          style={{
            ...row,
            ...transition("opacity", 110),
            gap: 5,
            borderRadius: 7,
            height: 30,
            minWidth: 0,
            maxWidth: "42%",
            flexShrink: 1,
          }}
          hoverStyle={{ opacity: 0.72 }}
          focusVisibleStyle={{ outlineWidth: 2, outlineColor: colors().blue, outlineOffset: 2 }}
        >
          <Text
            style={{
              ...ellipsis,
              flexShrink: 1,
              fontSize: 16,
              letterSpacing: -0.3,
              fontWeight: 650,
              color: colors().ink,
            }}
          >
            {favoritesOnly() ? "Favorites" : (current()?.name ?? "Proxy groups")}
          </Text>
          <Icon name="down" size={14} weight={2.5} color={colors().secondary} />
        </View>
        <Text style={{ ...figures, fontSize: 12.5, color: colors().muted }}>
          {data.head() ? data.length() + (data.length() === 1 ? " node" : " nodes") : "Loading…"}
        </Text>
        <View style={{ flex: 1 }} />
        <Button
          icon="sort"
          hint={"Sort nodes · " + order()}
          id="sort"
          active={order() !== "Default"}
          onPress={sort}
        />
        <Button
          icon="speed"
          hint={probing() ? "Testing latency…" : "Test all nodes"}
          id="test-all"
          active={probing()}
          onPress={() => test()}
          disabled={busy() || !model.online() || !model.status()?.hasProbes}
        />
      </View>
      {current() && !current()?.selectable && (
        <View style={{ marginHorizontal: 18, marginBottom: 8 }}>
          <Message warning text={(current()?.kind ?? "Automatic") + " chooses automatically."} />
        </View>
      )}
      {!!data.error() && (
        <View style={{ marginHorizontal: 18, marginBottom: 8 }}>
          <Message
            text={data.error()}
            retry={() => {
              showGroup(offline() ? model.catalog()!.group.id : "");
              model.refresh();
            }}
          />
        </View>
      )}
      {!data.length() && !data.loading() && !data.error() ? (
        <Empty icon="nodes" title={favoritesOnly() ? "No favorites yet" : "No nodes in this group"}>
          {favoritesOnly() && <Button label="All nodes" onPress={() => showGroup(group())} />}
        </Empty>
      ) : (
        <List<number>
          testID="nodes"
          style={{ flex: 1, marginHorizontal: 13 }}
          ref={data.bind}
          numColumns={columns()}
          contentStyle={{
            gap: compact() ? 7 : 9,
            paddingHorizontal: 5,
            paddingTop: 2,
            paddingBottom: compact() ? 12 : 18,
          }}
          each={data.source()}
          onViewableItemsChange={data.view}
          estimatedItemSize={cardHeight()}
        >
          {(index) => {
            const node = computed<Node | undefined>(() => data.row(index()), { equals: sameNode });
            const name = computed(() => node()?.name ?? "");
            const location = computed(() => place(name()));
            const selected = computed(() => isSelected(node()));
            const hover = signal(false);
            const changing = () => {
              const action = model.pending();
              return action?.kind === "select" && action.node === node()?.id;
            };
            const problem = () => node()?.issue;
            const detail = () =>
              [node()?.kind, node()?.provider, problem(), node()?.stale && "Stale"].filter(Boolean).join(" · ");
            const latency = () => model.online() && node()?.canTest && !changing();
            const showOptions = () => hover() && !!node()?.id && !busy();
            return (
              <View
                onMouseEnter={() => hover.set(true)}
                onMouseLeave={() => hover.set(false)}
                onContextMenu={(e) => options(node(), e.pagePosition)}
                style={{
                  ...surface(),
                  height: cardHeight(),
                  minWidth: 0,
                  borderRadius: 14,
                  backgroundColor: selected() ? colors().primary : colors().surface,
                  backgroundImage: selected() ? colors().selection : "none",
                  borderColor: selected() ? "#ffffff26" : colors().hairline,
                  outlineWidth: cursor() === index() ? 2 : 0,
                  outlineColor: colors().blue,
                  outlineOffset: 1,
                  boxShadow: selected() ? "0 2px 5px #0874ea28" : "0 1px 3px " + colors().shadow,
                  ...transition("border-color, box-shadow"),
                }}
                hoverStyle={{
                  borderColor: selected() ? colors().primary : colors().border,
                  boxShadow: "0 2px 6px " + colors().shadow,
                }}
              >
                <View
                  role="button"
                  testID={"node-" + index()}
                  accessibilityLabel={name()}
                  accessibilityState={{ selected: selected(), busy: changing() }}
                  accessibilityDescription={detail()}
                  tooltip={
                    <Hint
                      end={index() % columns() === columns() - 1}
                      text={[name(), detail()].filter(Boolean).join("\n")}
                    />
                  }
                  disabled={
                    !node() || !!problem() || (opensGroup(node()) ? offline() : !current()?.selectable) || busy()
                  }
                  onPress={() => choose(node())}
                  activeStyle={{ scale: reduceMotion() ? 1 : 0.98, opacity: 0.8 }}
                  style={{
                    ...row,
                    flex: 1,
                    minWidth: 0,
                    gap: narrow() ? 7 : 9,
                    paddingHorizontal: narrow() ? 8 : 11,
                    opacity: problem() ? 0.7 : 1,
                    ...transition("scale, opacity", 110),
                  }}
                >
                  <Region location={location()} size={narrow() ? 25 : 28} group={!!node()?.group} />
                  <View style={{ flex: 1, minWidth: 0, gap: 3, marginRight: showOptions() ? 17 : 0 }}>
                    <Text
                      style={{
                        ...ellipsis,
                        textOverflow: "ellipsis-middle",
                        fontSize: narrow() ? 12.5 : 13.5,
                        letterSpacing: -0.15,
                        fontWeight: 590,
                        color: selected() ? "#ffffff" : colors().ink,
                      }}
                    >
                      {location().title}
                    </Text>
                    <Text
                      style={{
                        ...ellipsis,
                        fontSize: 11.5,
                        height: 14,
                        color: selected()
                          ? "#ffffff"
                          : problem()
                            ? colors().orange
                            : changing()
                              ? colors().blue
                              : colors().muted,
                      }}
                    >
                      {changing() ? "Switching…" : latency() ? "" : (problem() ?? node()?.kind)}
                    </Text>
                  </View>
                  {!showOptions() && selected() ? (
                    <View
                      style={{
                        ...centered,
                        width: 15,
                        height: 15,
                        borderRadius: 8,
                        backgroundColor: "#ffffff",
                      }}
                    >
                      <Icon name="check" size={12} weight={3.1} color="#1178f8" />
                    </View>
                  ) : (
                    opensGroup(node()) && <Icon name="next" size={14} color={colors().muted} />
                  )}
                </View>
                {latency() && (
                  <Latency
                    node={node()!}
                    selected={selected()}
                    narrow={narrow()}
                    index={index()}
                    disabled={busy()}
                    test={() => {
                      const id = node()?.id;
                      if (id) test(id);
                    }}
                  />
                )}
                {showOptions() && (
                  <View
                    role="button"
                    testID={"options-" + index()}
                    accessibilityLabel={"Options for " + name()}
                    onPress={() => options(node())}
                    style={{
                      ...centered,
                      position: "absolute",
                      right: 5,
                      top: (cardHeight() - 24) / 2,
                      width: 23,
                      height: 23,
                      borderRadius: 12,
                      ...transition("background-color", 110),
                    }}
                    hoverStyle={{ backgroundColor: selected() ? "#ffffff33" : colors().hover }}
                  >
                    <Icon name="more" weight={3.7} size={16} color={selected() ? "#ffffff" : colors().blue} />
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
