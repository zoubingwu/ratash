import { colorScheme, computed, Image, reduceMotion, Text, View } from "nsh";
import { Icon } from "./icons";
import { centered, colors, transition } from "./ui";
import flags from "../assets/flags.webp";
import tokyo from "../assets/scenes/tokyo.webp";
import tokyoNight from "../assets/scenes/tokyo-dark.webp";
import osaka from "../assets/scenes/osaka.webp";
import osakaNight from "../assets/scenes/osaka-dark.webp";
import hongKong from "../assets/scenes/hong-kong.webp";
import hongKongNight from "../assets/scenes/hong-kong-dark.webp";
import singapore from "../assets/scenes/singapore.webp";
import singaporeNight from "../assets/scenes/singapore-dark.webp";
import taipei from "../assets/scenes/taipei.webp";
import taipeiNight from "../assets/scenes/taipei-dark.webp";
import bay from "../assets/scenes/san-francisco.webp";
import bayNight from "../assets/scenes/san-francisco-dark.webp";
import newYork from "../assets/scenes/new-york.webp";
import newYorkNight from "../assets/scenes/new-york-dark.webp";
import paris from "../assets/scenes/paris.webp";
import parisNight from "../assets/scenes/paris-dark.webp";
import london from "../assets/scenes/london.webp";
import londonNight from "../assets/scenes/london-dark.webp";
import mountains from "../assets/scenes/zurich.webp";
import mountainsNight from "../assets/scenes/zurich-dark.webp";
import harbor from "../assets/scenes/sydney.webp";
import harborNight from "../assets/scenes/sydney-dark.webp";
import skyline from "../assets/scenes/skyline.webp";
import skylineNight from "../assets/scenes/skyline-dark.webp";

// The atlas has seven 90-pixel tiles per row, in this order.
const regions =
  "JP HK SG TW KR TH PH US CA GB AU NZ NL DE FR CH SE FI IT ES AT PL IE NO AE ID MY DK IN VN PT CN MO RU TR".split(
    " ",
  );
type City = [pattern: RegExp, region: string, day?: typeof skyline, night?: typeof skyline];
const cities: City[] = [
  [/\bosaka\b|\u5927\u962a/i, "JP", osaka, osakaNight],
  [/\btokyo\b|\u4e1c\u4eac|\u6771\u4eac/i, "JP", tokyo, tokyoNight],
  [/\bhong[ -]?kong\b|\u9999\u6e2f|^HK(?![a-z])/i, "HK", hongKong, hongKongNight],
  [/\bsingapore\b|\u65b0\u52a0\u5761|^SG(?![a-z])/i, "SG", singapore, singaporeNight],
  [/\btaipei\b|[\u53f0\u81fa]\u5317/i, "TW", taipei, taipeiNight],
  [/\bsan (jose|francisco)\b|\u65e7\u91d1\u5c71/i, "US", bay, bayNight],
  [/\bnew york\b|\u7ebd\u7ea6/i, "US", newYork, newYorkNight],
  [/\bparis\b|\u5df4\u9ece/i, "FR", paris, parisNight],
  [/\blondon\b|\u4f26\u6566/i, "GB", london, londonNight],
  [/\bseattle\b/i, "US", mountains, mountainsNight],
  [/\bvancouver\b/i, "CA", mountains, mountainsNight],
  [/\b(zurich|geneva)\b/i, "CH", mountains, mountainsNight],
  [/\boslo\b/i, "NO", mountains, mountainsNight],
  [/\b(sydney|melbourne)\b/i, "AU", harbor, harborNight],
  [/\bauckland\b/i, "NZ", harbor, harborNight],
  [/\b(los angeles|dallas|chicago)\b|\u7f8e\u56fd/i, "US"],
  [/\btoronto\b/i, "CA"],
  [/\bseoul\b|\u9996\u5c14|\u97e9\u56fd/i, "KR"],
  [/\b(japan|nagoya)\b|\u65e5\u672c|^JP(?![a-z])/i, "JP", osaka, osakaNight],
  [/\btaiwan\b|[\u53f0\u81fa][\u6e7e\u7063]/i, "TW"],
  [/\b(mumbai|delhi)\b/i, "IN"],
  [/\bhanoi\b/i, "VN"],
  [/\blisbon\b/i, "PT"],
  [/\bbangkok\b/i, "TH"],
  [/\bmanila\b/i, "PH"],
  [/\bamsterdam\b/i, "NL"],
  [/\b(frankfurt|berlin)\b/i, "DE"],
  [/\bstockholm\b/i, "SE"],
  [/\bhelsinki\b/i, "FI"],
  [/\b(milan|rome)\b/i, "IT"],
  [/\bmadrid\b/i, "ES"],
  [/\bwarsaw\b/i, "PL"],
  [/\bvienna\b/i, "AT"],
  [/\bdublin\b/i, "IE"],
  [/\bjakarta\b/i, "ID"],
  [/\bdubai\b/i, "AE"],
  [/\bcopenhagen\b/i, "DK"],
  [/\bkuala lumpur\b/i, "MY"],
];

// Decorations never change the original name or the identity sent to Mihomo.
export function place(name: string) {
  const flag = name.match(/^\s*([\u{1f1e6}-\u{1f1ff}]{2})\s*/u);
  const code =
    flag && Array.from(flag[1], (ch) => String.fromCharCode(ch.codePointAt(0)! - 0x1f1e6 + 65)).join("");
  const region =
    code ||
    cities.find(([pattern]) => pattern.test(name))?.[1] ||
    name.match(/^([A-Z]{2})(?=[^A-Za-z]|$)/)?.[1] ||
    "";
  return { title: name.slice(flag?.[0].length ?? 0) || name, tile: regions.indexOf(region), emoji: flag?.[1] };
}

export function Panorama(props: { name: string; online: boolean }) {
  const location = computed(() => cities.find(([pattern]) => pattern.test(props.name)));
  const dark = () => colorScheme() === "dark";
  return (
    <View
      style={{
        position: "absolute",
        width: "100%",
        height: "100%",
        alignItems: "flex-end",
        backgroundColor: dark() ? "#17213d" : "#f3f8ff",
        opacity: props.online ? 1 : 0.56,
        ...transition("opacity, background-color", 190),
      }}
    >
      <Image
        src={dark() ? (location()?.[3] ?? skylineNight) : (location()?.[2] ?? skyline)}
        style={{
          aspectRatio: 1500 / 384,
          height: "100%",
          maxWidth: "100%",
          objectFit: "cover",
          objectPosition: "right center",
          maskImage: "linear-gradient(to right, transparent, black 18%)",
        }}
        fadeDuration={reduceMotion() ? 0 : 150}
      />
    </View>
  );
}

export function Region(props: { location: ReturnType<typeof place>; group: boolean; size: number }) {
  return (
    <View
      style={{
        ...centered,
        width: props.size,
        height: props.size,
        borderRadius: 14,
        backgroundColor: colors().surface,
        boxShadow: "0 1px 3px #1527481c",
      }}
    >
      {props.location.tile >= 0 && !props.group ? (
        <View style={{ width: props.size, height: props.size, overflow: "hidden" }}>
          <Image
            src={flags}
            fadeDuration={0}
            style={{
              position: "absolute",
              width: props.size * 7,
              height: props.size * 5,
              left: -(props.location.tile % 7) * props.size,
              top: -Math.floor(props.location.tile / 7) * props.size,
            }}
          />
        </View>
      ) : props.location.emoji ? (
        <Text style={{ fontSize: 19 }}>{props.location.emoji}</Text>
      ) : (
        <Icon name={props.group ? "profiles" : "nodes"} size={18} color={colors().blue} />
      )}
    </View>
  );
}
