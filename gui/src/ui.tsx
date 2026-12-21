import {
  colorScheme,
  createAnimatedValue,
  createMotion,
  effect,
  Image,
  reduceMotion,
  Text,
  View,
  type InputRef,
  type JSX,
  type ViewProps,
  type Signal,
  type TextStyle,
  type ViewStyle,
} from "nsh";
import { Dialog, Input, Switch, Tooltip } from "nsh/base";
import { Icon, type Glyph } from "./icons";
import logo from "../assets/ratash.svg";

const light = {
  background: "#f7f8fb",
  sidebar: "#eaf0fae8",
  surface: "#ffffff",
  panel: "#293b5c10",
  ink: "#1c202a",
  secondary: "#474f60",
  muted: "#697182",
  line: "#2a3c5b18",
  border: "#1a29452a",
  hover: "#314d7210",
  blue: "#096cdc",
  primary: "#0874ea",
  wash: "#e0eeff",
  green: "#148657",
  fast: "#1baf72",
  orange: "#e89716",
  red: "#dc4844",
  dangerWash: "#ffebe8",
  subtle: "#ffffffd9",
  hairline: "#1a29450e",
  shadow: "#01266109",
  cyan: "#0eb9a2",
  track: "#c6ccd5",
  bars: "#ccd4df",
  title: "#152748",
  caption: "#526887",
  chrome: "linear-gradient(155deg, #f1f4faad, #e3ebf9cc 40%, #e7ecf8aa 70%, #f4f5f8a8)",
  selection: "linear-gradient(130deg, #319aff, #0971f6 78%)",
};
const dark: typeof light = {
  background: "#181b22",
  sidebar: "#282f43ef",
  surface: "#242831",
  panel: "#c8dcff16",
  ink: "#f4f6fb",
  secondary: "#c8cfdd",
  muted: "#a7afc0",
  line: "#e1ecff18",
  border: "#d0e3ff30",
  hover: "#ffffff0f",
  blue: "#68b4ff",
  primary: "#1688fa",
  wash: "#233c5a",
  green: "#51d697",
  fast: "#48d69c",
  orange: "#f4b552",
  red: "#ff887f",
  dangerWash: "#492624",
  subtle: "#a6c3ff2b",
  hairline: "#dde9ff0e",
  shadow: "#00000014",
  cyan: "#51d9cd",
  track: "#636777",
  bars: "#485368",
  title: "#f2f6ff",
  caption: "#c1cee7",
  chrome: "linear-gradient(150deg, #313955ce, #272e45bc 40%, #292f42cf 72%, #222737bd)",
  selection: "linear-gradient(130deg, #1c8af5, #066be4)",
};

export const colors = () => (colorScheme() === "dark" ? dark : light);
export const row: ViewStyle = { flexDirection: "row", alignItems: "center" };
export const centered: ViewStyle = { alignItems: "center", justifyContent: "center" };
export const ellipsis: TextStyle = { numberOfLines: 1, textOverflow: "ellipsis", minWidth: 0 };
export const figures: TextStyle = { fontVariant: ["tabular-nums"] };
export const transition = (property: string, duration = 140) => ({
  transitionProperty: property,
  transitionDuration: reduceMotion() ? 0 : duration,
  transitionTimingFunction: "cubic-bezier(0.23, 1, 0.32, 1)" as const,
});

// Animate the live view without capturing the previous and next subtrees.
export function Fade(props: Pick<ViewProps, "desktop" | "children"> & {
  value: string | boolean;
  duration?: number;
  style: ViewStyle;
}) {
  const opacity = createAnimatedValue(1);
  let previous = props.value;
  effect(() => {
    if (previous === props.value) return;
    previous = props.value;
    if (!reduceMotion()) {
      void opacity.keyframes([0.72, 1], { duration: props.duration ?? 160, easing: [0.23, 1, 0.32, 1] });
    }
  });
  return (
    <View desktop={props.desktop} style={{ ...props.style, opacity }}>
      {props.children}
    </View>
  );
}

export const surface = (): ViewStyle => ({
  backgroundColor: colors().surface,
  borderCurve: "continuous",
  borderRadius: 15,
  borderWidth: 0.5,
  borderColor: colors().hairline,
  boxShadow: "0 1px 3px " + colors().shadow,
});

export function Mark(props: { size: number }) {
  return <Image src={logo} style={{ width: props.size, height: props.size }} />;
}

export function Hint(props: { text: string; end?: boolean }) {
  return (
    <Tooltip
      align={props.end ? "end" : "center"}
      delay={620}
      offset={6}
      style={{
        ...surface(),
        maxWidth: 310,
        paddingVertical: 6,
        paddingHorizontal: 10,
        borderRadius: 8,
        borderColor: colors().border,
      }}
    >
      <Text style={{ fontSize: 12, lineHeight: 16, color: colors().ink, numberOfLines: 4 }}>{props.text}</Text>
    </Tooltip>
  );
}

type ButtonProps = {
  icon?: Glyph;
  label?: string;
  hint?: string;
  primary?: boolean;
  danger?: boolean;
  active?: boolean;
  quiet?: boolean;
  disabled?: boolean;
  small?: boolean;
  id?: string;
  onPress: () => void;
};

export function Button(props: ButtonProps) {
  const background = () =>
    props.active
      ? colors().wash
      : props.primary
        ? props.danger
          ? "#c7343b"
          : colors().primary
        : props.quiet
          ? "transparent"
          : colors().surface;
  const ink = () =>
    props.active
      ? colors().blue
      : props.primary
        ? "#ffffff"
        : props.danger
          ? colors().red
          : props.quiet
            ? colors().secondary
            : colors().ink;
  return (
    <View
      role="button"
      focusable
      accessibilityLabel={props.hint ?? props.label}
      testID={props.id}
      tooltip={props.hint ? <Hint end text={props.hint} /> : undefined}
      disabled={props.disabled}
      onPress={() => {
        if (!props.disabled) props.onPress();
      }}
      style={{
        ...row,
        justifyContent: "center",
        gap: 6,
        height: props.small ? 27 : 32,
        paddingHorizontal: props.label ? (props.small ? 11 : 14) : 0,
        width: props.label ? undefined : props.small ? 27 : 32,
        backgroundColor: background(),
        borderRadius: 16,
        borderWidth: props.quiet || props.primary ? 0 : 0.5,
        borderColor: colors().line,
        boxShadow: props.quiet ? "none" : "0 1px 3px " + colors().shadow,
        ...transition("background-color, opacity, scale", 110),
        opacity: props.disabled ? 0.48 : 1,
      }}
      hoverStyle={{
        backgroundColor: props.primary
          ? props.danger
            ? "#ae2831"
            : "#006be2"
          : props.quiet
            ? colors().hover
            : colors().subtle,
      }}
      activeStyle={{ opacity: 0.78, scale: reduceMotion() ? 1 : 0.97 }}
      focusVisibleStyle={{ outlineWidth: 2, outlineOffset: 1, outlineColor: colors().blue }}
    >
      {props.icon && <Icon name={props.icon} size={props.small ? 14 : 16} color={ink()} />}
      {props.label && (
        <Text style={{ fontSize: props.small ? 12 : 13, fontWeight: 550, color: ink() }}>{props.label}</Text>
      )}
    </View>
  );
}

export function Search(props: {
  query: Signal<string>;
  placeholder: string;
  input?: (input: InputRef) => void;
  submit?: () => void;
  width?: number;
}) {
  return (
    <View
      style={{
        ...row,
        width: props.width ?? 202,
        flexShrink: 1,
        minWidth: 128,
        height: 32,
        gap: 6,
        paddingHorizontal: 11,
        backgroundColor: colors().panel,
        borderColor: "transparent",
        borderWidth: 1,
        borderRadius: 16,
        ...transition("background-color, border-color"),
      }}
      focusWithinStyle={{ borderColor: colors().primary, backgroundColor: colors().surface }}
    >
      <Icon name="search" size={15} color={colors().muted} />
      <Input
        testID="search"
        accessibilityLabel={props.placeholder}
        ref={props.input}
        placeholder={props.placeholder}
        maxLength={256}
        autoCorrect={false}
        value={props.query()}
        onChange={(event) => props.query.set(event.value)}
        onSubmit={() => props.submit?.()}
        style={{
          flex: 1,
          fontSize: 13,
          height: 28,
          color: colors().ink,
          placeholderColor: colors().muted,
          padding: 0,
          borderWidth: 0,
          backgroundColor: "transparent",
        }}
      />
      {!!props.query() && (
        <View
          role="button"
          accessibilityLabel="Clear search"
          onPress={() => props.query.set("")}
          style={{ ...centered, width: 15, height: 15, borderRadius: 8, backgroundColor: colors().muted }}
        >
          <Icon name="cross" weight={3} size={11} color={colors().surface} />
        </View>
      )}
    </View>
  );
}

export function Header(props: { title: string; badge?: string; children?: JSX.Element }) {
  return (
    <View
      desktop={{ windowDrag: true }}
      style={{ ...row, paddingHorizontal: 22, gap: 9, height: 70 }}
    >
      <Text role="header" style={{ fontSize: 24, letterSpacing: -0.65, fontWeight: 670, color: colors().ink }}>
        {props.title}
      </Text>
      {!!props.badge && <Text style={{ ...figures, fontSize: 13, color: colors().muted }}>{props.badge}</Text>}
      <View style={{ flex: 1 }} />
      {props.children}
    </View>
  );
}

export const listPanel = (length: number, height: number): ViewStyle => ({
  ...surface(),
  flex: 1,
  maxHeight: length * height + 2,
  marginHorizontal: 22,
  marginBottom: 16,
  overflow: "hidden",
});

export const listRow = (height: number): ViewStyle => ({
  ...row,
  height,
  marginHorizontal: 12,
  paddingHorizontal: 5,
  borderBottomWidth: 0.5,
  borderBottomColor: colors().hairline,
});

export function Message(props: { text: string; retry?: () => void; dismiss?: () => void; warning?: boolean }) {
  const motion = createMotion({
    enter: { keyframes: { opacity: [0, 1], translateY: [-3, 0] }, duration: 160, easing: [0.23, 1, 0.32, 1] },
  });
  return (
    <View
      role="alert"
      style={{
        ...row,
        ...motion.style,
        paddingHorizontal: 12,
        paddingVertical: 9,
        gap: 9,
        borderRadius: 9,
        backgroundColor: props.warning ? colors().panel : colors().dangerWash,
      }}
    >
      <Icon name="info" color={props.warning ? colors().muted : colors().red} />
      <Text
        style={{
          flex: 1,
          fontSize: 13,
          lineHeight: 18,
          color: props.warning ? colors().secondary : colors().red,
        }}
      >
        {props.text}
      </Text>
      {props.retry && <Button label="Retry" small onPress={props.retry} />}
      {props.dismiss && <Button icon="cross" hint="Dismiss" quiet small onPress={props.dismiss} />}
    </View>
  );
}

export function Empty(props: { icon?: Glyph; title: string; detail?: string; children?: JSX.Element }) {
  return (
    <View style={{ flex: 1, ...centered, padding: 36, gap: 10 }}>
      {props.icon ? <Icon name={props.icon} size={31} color={colors().muted} /> : <Mark size={92} />}
      <Text style={{ fontSize: 22, letterSpacing: -0.45, fontWeight: 660, color: colors().ink }}>
        {props.title}
      </Text>
      {props.detail && (
        <Text
          style={{
            maxWidth: 385,
            fontSize: 14,
            textAlign: "center",
            lineHeight: 21,
            color: colors().secondary,
          }}
        >
          {props.detail}
        </Text>
      )}
      {props.children && <View style={{ paddingTop: 8, gap: 10, alignItems: "center" }}>{props.children}</View>}
    </View>
  );
}

export function Sheet(props: {
  title: string;
  close: () => void;
  children: JSX.Element;
  blocked?: boolean;
  width?: number;
}) {
  return (
    <Dialog
      open
      animation={reduceMotion() ? "none" : "fade"}
      closeOnBackdropPress={!props.blocked}
      closeOnEscape={!props.blocked}
      accessibilityLabel={props.title}
      onCancel={() => {
        if (!props.blocked) props.close();
      }}
      onOpenChange={({ open }) => {
        if (!open && !props.blocked) props.close();
      }}
      backdropStyle={{ backgroundColor: "#0c0c1240" }}
      style={{
        margin: "auto",
        width: props.width ?? 448,
        boxShadow: "0 14px 54px #07081540",
        borderCurve: "continuous",
        borderWidth: 0.5,
        borderColor: colors().border,
        padding: 24,
        borderRadius: 21,
        gap: 15,
        backgroundColor: colors().background,
      }}
    >
      <Text style={{ fontSize: 18, fontWeight: 650, color: colors().ink }}>{props.title}</Text>
      {props.children}
    </Dialog>
  );
}

export function Actions(props: { close: () => void; blocked?: boolean; children: JSX.Element }) {
  return (
    <View style={{ ...row, gap: 9, justifyContent: "flex-end", paddingTop: 6 }}>
      <Button label="Cancel" disabled={props.blocked} onPress={props.close} />
      {props.children}
    </View>
  );
}

export function Field(props: { label: string; value: string; color?: string }) {
  return (
    <View style={{ ...row, alignItems: "flex-start", gap: 18 }}>
      <Text style={{ width: 96, color: colors().muted, fontSize: 13, lineHeight: 18 }}>{props.label}</Text>
      <Text
        style={{
          fontSize: 13,
          color: props.color ?? colors().ink,
          lineHeight: 18,
          userSelect: "text",
          flex: 1,
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

export function Toggle(props: {
  id?: string;
  label: string;
  checked: boolean;
  disabled?: boolean;
  change: (checked: boolean) => void;
}) {
  return (
    <Switch
      accessibilityLabel={props.label}
      testID={props.id}
      checked={props.checked}
      disabled={props.disabled}
      style={{
        width: 34,
        height: 22,
        justifyContent: "center",
        opacity: props.disabled ? 0.55 : 1,
        ...transition("opacity"),
      }}
      trackStyle={{
        width: 34,
        height: 20,
        padding: 2,
        borderRadius: 10,
        backgroundColor: props.checked ? "#34c759" : colors().track,
        ...transition("background-color", 180),
      }}
      thumbStyle={{
        width: 16,
        height: 16,
        borderRadius: 8,
        translate: props.checked ? [14, 0] : [0, 0],
        ...transition("translate", 180),
        backgroundColor: "#ffffff",
        boxShadow: "0 1px 3px #0f162333",
      }}
      onChange={({ checked }) => props.change(checked)}
    />
  );
}
