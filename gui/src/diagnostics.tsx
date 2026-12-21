import { cleanup, Clipboard, computed, effect, List, Scroll, signal, Text, untracked, View } from "nsh";
import { Menu } from "nsh/desktop";
import type { Connection, LogLine } from "ratash-native";
import { Icon } from "./icons";
import { bytes, clock, dateTime, errorText, type WithModel } from "./model";
import { searchField } from "./list";
import {
  listPanel,
  listRow,
  Button,
  colors,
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

function Copy(props: { value: () => string; disabled?: boolean; label?: string }) {
  const copied = signal(false);
  const failed = signal(false);
  let timer = 0;
  cleanup(() => clearTimeout(timer));
  async function copy() {
    try {
      await Clipboard.writeText(props.value());
      copied.set(true);
    } catch {
      failed.set(true);
    }
    clearTimeout(timer);
    timer = setTimeout(() => {
      copied.set(false);
      failed.set(false);
    }, 1500);
  }
  return (
    <Button
      icon={copied() ? "check" : "copy"}
      disabled={props.disabled}
      label={copied() ? "Copied" : failed() ? "Copy failed" : (props.label ?? "Copy")}
      onPress={() => void copy()}
    />
  );
}

export function Connections(props: WithModel) {
  const model = props.model;
  const search = searchField(model);
  const rows = signal<Connection[]>([]);
  const detail = signal<Connection | null>(null);
  const error = signal("");
  effect(() => {
    if (!model.onScreen()) return;
    const query = search.query();
    model.status()?.sampledAt;
    let disposed = false;
    const timer = setTimeout(() => {
      void model.port
        .connections(query)
        .then((data) => {
          if (!disposed) {
            rows.set(data);
            error.set("");
          }
        })
        .catch((e) => {
          if (!disposed) error.set(errorText(e));
        });
    }, 12);
    return () => {
      disposed = true;
      clearTimeout(timer);
    };
  });
  return (
    <View style={{ flex: 1 }}>
      <Header title="Connections" badge={String(model.status()?.count ?? 0)}>
        <Search {...search} width={246} placeholder="Search destination, rule, chain" />
      </Header>
      {(!model.status()?.connectionsLive || !!error()) && (
        <View style={{ marginHorizontal: 25, marginBottom: 10 }}>
          <Message warning text={error() || "Connection data is not live."} />
        </View>
      )}
      {rows().length ? (
        <List
          each={rows()}
          testID="connections"
          keyExtractor={(r) => r.id}
          estimatedItemSize={56}
          style={listPanel(rows().length, 56)}
        >
          {(item) => (
            <View
              role="button"
              focusable
              testID={"flow-" + item().id}
              onPress={() => detail.set(item())}
              style={listRow(56)}
              hoverStyle={{ backgroundColor: colors().panel }}
            >
              <View style={{ flex: 1, minWidth: 0, gap: 4, paddingRight: 12 }}>
                <Text style={{ ...ellipsis, color: colors().ink, fontSize: 14, fontWeight: 560 }}>
                  {item().destination || item().address || "Unknown"}
                </Text>
                <Text style={{ ...ellipsis, fontSize: 12, color: colors().muted }}>
                  {[item().network.toUpperCase(), item().rule, item().chain].filter(Boolean).join("  ·  ")}
                </Text>
              </View>
              {(["download", "upload"] as const).map((key) => (
                <View style={{ ...row, width: 99, gap: 4 }}>
                  <Icon
                    name={key}
                    size={14}
                    weight={2.4}
                    color={key === "download" ? colors().primary : colors().cyan}
                  />
                  <Text style={{ ...figures, fontSize: 12, color: colors().secondary }}>
                    {bytes(item()[key])}
                  </Text>
                </View>
              ))}
              <Icon name="next" size={14} color={colors().muted} />
            </View>
          )}
        </List>
      ) : search.query().trim() || !model.status()?.count ? (
        <Empty
          icon="connections"
          title={search.query().trim() ? "No matching connections" : "No active connections"}
        />
      ) : null}
      {(model.status()?.count ?? 0) > 256 && (
        <Text style={{ color: colors().muted, fontSize: 12, padding: 16 }}>
          Showing a snapshot of up to 256 connections.
        </Text>
      )}
      {detail() && (
        <Sheet title="Connection snapshot" close={() => detail.set(null)} width={490}>
          <Scroll style={{ maxHeight: 320 }} contentStyle={{ gap: 15 }}>
            <Field label="Destination" value={detail()!.destination} />
            <Field label="Address" value={detail()!.address} />
            <Field label="Network" value={detail()!.network.toUpperCase()} />
            <Field label="Matched rule" value={detail()!.rule || "—"} />
            <Field label="Proxy chain" value={detail()!.chain || "—"} />
            <Field
              label="Transferred"
              value={bytes(detail()!.download) + " down, " + bytes(detail()!.upload) + " up"}
            />
          </Scroll>
          <View style={{ ...row, gap: 8, justifyContent: "flex-end" }}>
            <Copy label="Copy destination" value={() => detail()?.destination ?? ""} />
            <Button label="Done" primary onPress={() => detail.set(null)} />
          </View>
        </Sheet>
      )}
    </View>
  );
}

const levels = ["All levels", "Debug", "Info", "Warn", "Error"];
const text = (line: LogLine) =>
  [dateTime(line.time), line.level.toUpperCase(), line.source, line.message].join("  ");
function shade(level: string) {
  return level === "error"
    ? colors().red
    : level === "warn"
      ? colors().orange
      : level === "info"
        ? colors().blue
        : colors().muted;
}

export function Logs(props: WithModel) {
  const model = props.model;
  const search = searchField(model);
  const lines = signal<LogLine[] | null>(null);
  const level = signal(levels[0]);
  const paused = signal(false);
  const selected = signal<LogLine | null>(null);
  const error = signal("");
  const gap = signal("");
  let cursor: string | null = null;
  let disposed = false;
  let reading = false;
  let dropped = 0;
  let session = "";
  cleanup(() => {
    disposed = true;
  });

  async function read() {
    if (reading || paused() || disposed) return;
    reading = true;
    try {
      if (session !== model.session()) {
        if (session) gap.set("The Supervisor restarted. Some log entries may be missing.");
        cursor = null;
        session = model.session();
        dropped = 0;
        lines.set(null);
      }
      const batch = await model.port.logs(cursor);
      if (disposed || paused() || session !== model.session()) return;
      if (batch.gap || (cursor && batch.dropped > dropped))
        gap.set("Earlier entries were dropped. Showing the latest available logs.");
      dropped = batch.dropped;
      cursor = batch.cursor ?? null;
      error.set("");
      const existing = lines();
      if (!batch.rows.length && existing) return;
      const next = [...batch.rows.reverse(), ...(existing ?? [])];
      let chars = 0;
      let count = 0;
      while (count < Math.min(500, next.length)) {
        chars += next[count].message.length;
        if (chars > 512 * 1024) break;
        count++;
      }
      lines.set(next.slice(0, count));
    } catch (e) {
      if (!disposed) {
        gap.set("The log stream was interrupted. Some entries may be missing.");
        error.set(errorText(e));
      }
    } finally {
      reading = false;
    }
  }
  effect(() => {
    if (!model.onScreen()) return;
    model.status()?.sampledAt;
    if (!paused()) untracked(() => void read());
  });
  const filtered = computed(() => {
    const needle = search.query().trim().toLowerCase();
    return (lines() ?? []).filter(
      (line) =>
        (level() === levels[0] || line.level === level().toLowerCase()) &&
        (!needle || line.message.toLowerCase().includes(needle) || line.source.toLowerCase().includes(needle)),
    );
  });
  function chooseLevel() {
    void Menu.popup(
      levels.map((name) => ({ label: name, checked: name === level(), onSelect: () => level.set(name) })),
    );
  }
  return (
    <View style={{ flex: 1 }}>
      <Header title="Logs">
        <Search {...search} width={182} placeholder="Search logs" />
        <Button label={level()} icon="down" id="level" onPress={chooseLevel} />
        <Button
          label={paused() ? "Resume" : "Pause"}
          icon={paused() ? "play" : "pause"}
          onPress={() => paused.set(!paused())}
        />
        <Copy value={() => filtered().map(text).join("\n")} disabled={!filtered().length} />
      </Header>
      {(gap() || error() || !model.status()?.logsLive) && (
        <View style={{ marginHorizontal: 25, marginBottom: 10 }}>
          <Message
            warning
            text={error() || gap() || "The Core log stream is not live."}
            dismiss={gap() ? () => gap.set("") : undefined}
          />
        </View>
      )}
      {filtered().length ? (
        <List
          each={filtered()}
          keyExtractor={(l) => l.id}
          testID="logs"
          estimatedItemSize={40}
          style={listPanel(filtered().length, 40)}
        >
          {(line) => (
            <View
              role="button"
              testID={"log-" + line().id}
              onPress={() => selected.set(line())}
              style={listRow(40)}
              hoverStyle={{ backgroundColor: colors().panel }}
            >
              <Text style={{ ...figures, width: 85, fontSize: 12, color: colors().muted }}>
                {clock(line().time)}
              </Text>
              <Text style={{ width: 63, fontSize: 11, fontWeight: 650, color: shade(line().level) }}>
                {line().level.toUpperCase()}
              </Text>
              <Text style={{ ...ellipsis, flex: 1, color: colors().ink, fontFamily: "Menlo", fontSize: 12 }}>
                {line().message}
              </Text>
            </View>
          )}
        </List>
      ) : lines() && (
        <Empty icon="logs" title={lines()?.length ? "No matching entries" : "No log entries"} />
      )}
      {selected() && (
        <Sheet title="Log entry" width={516} close={() => selected.set(null)}>
          <Field label="Time" value={dateTime(selected()!.time)} />
          <Field label="Source" value={selected()!.source} />
          <Field label="Level" value={selected()!.level.toUpperCase()} color={shade(selected()!.level)} />
          <Scroll style={{ maxHeight: 225 }}>
            <Text
              style={{
                fontFamily: "Menlo",
                fontSize: 12,
                lineHeight: 19,
                color: colors().ink,
                userSelect: "text",
              }}
            >
              {selected()!.message}
            </Text>
          </Scroll>
          <View style={{ ...row, justifyContent: "flex-end", gap: 8 }}>
            <Copy value={() => text(selected()!)} />
            <Button label="Done" primary onPress={() => selected.set(null)} />
          </View>
        </Sheet>
      )}
    </View>
  );
}
