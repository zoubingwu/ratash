import {
  colorScheme,
  Image,
  Text,
  View,
  type InputRef,
  type JSX,
  type Signal,
  type TextStyle,
  type ViewStyle,
} from "nsh";
import { Dialog, Input, Switch } from "nsh/base";
import { Icon, type Glyph } from "./icons";
import logo from "../assets/ratash.svg";

const light = {
  background: "#ffffff",
  sidebar: "#f1f4f9",
  panel: "#f7f9fc",
  ink: "#1d2739",
  secondary: "#556379",
  muted: "#728198",
  line: "#e5eaf1",
  border: "#d8e0eb",
  hover: "#eef2f8",
  blue: "#2764e8",
  primary: "#2863e5",
  wash: "#eaf2ff",
  green: "#08885f",
  greenWash: "#e5f7ef",
  orange: "#bf7314",
  red: "#c83b45",
  dangerWash: "#fff0f0",
  subtle: "#e3e8f1",
};
const dark: typeof light = {
  background: "#1c2028",
  sidebar: "#171b22",
  panel: "#232934",
  ink: "#f0f3fa",
  secondary: "#bdc6d6",
  muted: "#97a7be",
  line: "#303845",
  border: "#404a59",
  hover: "#2a3340",
  blue: "#7aa7ff",
  primary: "#356bee",
  wash: "#24395d",
  green: "#51d5a6",
  greenWash: "#163e34",
  orange: "#f7b257",
  red: "#ff888b",
  dangerWash: "#40272f",
  subtle: "#363f4f",
};

export const colors = () => (colorScheme() === "dark" ? dark : light);
export const row: ViewStyle = { flexDirection: "row", alignItems: "center" };
export const centered: ViewStyle = { alignItems: "center", justifyContent: "center" };
export const ellipsis: TextStyle = { numberOfLines: 1, textOverflow: "ellipsis", minWidth: 0 };
export const figures: TextStyle = { fontVariant: ["tabular-nums"] };

export function Mark(props: { size: number }) {
  return <Image src={logo} style={{ width: props.size, height: props.size }} />;
}

type ButtonProps = {
  icon?: Glyph;
  label?: string;
  hint?: string;
  primary?: boolean;
  danger?: boolean;
  quiet?: boolean;
  disabled?: boolean;
  small?: boolean;
  id?: string;
  onPress: () => void;
};

export function Button(props: ButtonProps) {
  const background = () =>
    props.primary
      ? props.danger
        ? "#c7343b"
        : colors().primary
      : props.quiet
        ? "transparent"
        : colors().background;
  const ink = () =>
    props.primary ? "#ffffff" : props.danger ? colors().red : props.quiet ? colors().muted : colors().ink;
  return (
    <View
      role="button"
      focusable
      accessibilityLabel={props.hint ?? props.label}
      testID={props.id}
      tooltip={props.hint ? <Text>{props.hint}</Text> : undefined}
      disabled={props.disabled}
      onPress={() => {
        if (!props.disabled) props.onPress();
      }}
      style={{
        ...row,
        justifyContent: "center",
        gap: 6,
        height: props.small ? 26 : 31,
        paddingHorizontal: props.label ? (props.small ? 9 : 12) : 0,
        width: props.label ? undefined : props.small ? 26 : 31,
        backgroundColor: background(),
        borderRadius: 7,
        borderCurve: "continuous",
        borderWidth: props.quiet || props.primary ? 0 : 1,
        borderColor: colors().border,
        opacity: props.disabled ? 0.48 : 1,
      }}
      hoverStyle={{ backgroundColor: props.primary ? (props.danger ? "#ae2831" : "#2054c8") : colors().hover }}
      activeStyle={{ opacity: 0.72 }}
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
        width: props.width ?? 222,
        height: 31,
        gap: 6,
        paddingHorizontal: 9,
        backgroundColor: colors().panel,
        borderColor: colors().line,
        borderWidth: 1,
        borderRadius: 8,
      }}
      focusWithinStyle={{ borderColor: colors().blue, backgroundColor: colors().background }}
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
        <View role="button" accessibilityLabel="Clear search" onPress={() => props.query.set("")}>
          <Icon name="cross" size={15} color={colors().muted} />
        </View>
      )}
    </View>
  );
}

export function Header(props: { title: string; badge?: string; children?: JSX.Element }) {
  return (
    <View desktop={{ windowDrag: true }} style={{ ...row, paddingHorizontal: 26, gap: 9, height: 72 }}>
      <Text role="header" style={{ fontSize: 24, letterSpacing: -0.65, fontWeight: 700, color: colors().ink }}>
        {props.title}
      </Text>
      {!!props.badge && <Text style={{ fontSize: 14, color: colors().muted }}>{props.badge}</Text>}
      <View style={{ flex: 1 }} />
      {props.children}
    </View>
  );
}

export function Band(props: { children: JSX.Element }) {
  return (
    <View
      style={{
        ...row,
        height: 34,
        marginHorizontal: 25,
        borderBottomWidth: 1,
        borderBottomColor: colors().line,
      }}
    >
      {props.children}
    </View>
  );
}

export function Column(props: { label: string; width?: number; grow?: number; end?: boolean; pad?: number }) {
  return (
    <Text
      style={{
        fontWeight: 550,
        fontSize: 12,
        color: colors().muted,
        flex: props.width ? undefined : (props.grow ?? 1),
        width: props.width,
        textAlign: props.end ? "right" : "left",
        paddingLeft: props.pad,
      }}
    >
      {props.label}
    </Text>
  );
}

export function Message(props: { text: string; retry?: () => void; dismiss?: () => void; warning?: boolean }) {
  return (
    <View
      role="alert"
      style={{
        ...row,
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
      {props.icon ? <Icon name={props.icon} size={31} color={colors().muted} /> : <Mark size={78} />}
      <Text style={{ fontSize: 19, fontWeight: 620, color: colors().ink }}>{props.title}</Text>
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
      animation="fade"
      closeOnBackdropPress={!props.blocked}
      closeOnEscape={!props.blocked}
      accessibilityLabel={props.title}
      onCancel={() => {
        if (!props.blocked) props.close();
      }}
      onOpenChange={({ open }) => {
        if (!open && !props.blocked) props.close();
      }}
      backdropStyle={{ backgroundColor: "#0c162d47" }}
      style={{
        margin: "auto",
        width: props.width ?? 448,
        boxShadow: "0 14px 54px #15203630",
        padding: 23,
        borderRadius: 16,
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
      style={{ width: 34, height: 22, justifyContent: "center", opacity: props.disabled ? 0.55 : 1 }}
      trackStyle={{
        width: 34,
        height: 20,
        padding: 2,
        borderRadius: 10,
        backgroundColor: props.checked ? colors().primary : colors().muted,
      }}
      thumbStyle={{
        width: 16,
        height: 16,
        borderRadius: 8,
        translate: props.checked ? [14, 0] : [0, 0],
        backgroundColor: "#ffffff",
        boxShadow: "0 1px 3px #0f162333",
      }}
      onChange={({ checked }) => props.change(checked)}
    />
  );
}
