import { Canvas, Path2D } from "nsh";

const paths = {
  nodes:
    "M3 5.5A2.5 2.5 0 1 0 8 5.5A2.5 2.5 0 1 0 3 5.5 M16 5.5A2.5 2.5 0 1 0 21 5.5A2.5 2.5 0 1 0 16 5.5 M9.5 18.5A2.5 2.5 0 1 0 14.5 18.5A2.5 2.5 0 1 0 9.5 18.5 M8 5.5H16 M6.5 8 11 16 M17.5 8 13 16",
  profiles: "M12 3 2 8 12 13 22 8Z M2 12 12 17 22 12 M2 16 12 21 22 16",
  rules:
    "M3 6H7 M11 6H21 M3 12H13 M17 12H21 M3 18H6 M10 18H21 M7 6a2 2 0 1 0 4 0a2 2 0 1 0-4 0M13 12a2 2 0 1 0 4 0a2 2 0 1 0-4 0M6 18a2 2 0 1 0 4 0a2 2 0 1 0-4 0",
  connections: "M2 12H6L9 4L14 20L17 12H22",
  logs: "M5 4H19Q21 4 21 6V18Q21 20 19 20H5Q3 20 3 18V6Q3 4 5 4Z M7 9 10 12 7 15 M13 15H17",
  settings:
    "M9 4 10 2H14L15 4 17 5 19 5 21 8 20 10V14L21 16 19 19 17 19 15 20 14 22H10L9 20 7 19H5L3 16 4 14V10L3 8 5 5H7Z M8.6 12a3.4 3.4 0 1 0 6.8 0a3.4 3.4 0 1 0-6.8 0",
  search: "M3 10.5a7.5 7.5 0 1 0 15 0a7.5 7.5 0 1 0-15 0M16 16 21 21",
  plus: "M5 12H19M12 5V19",
  check: "M4 12 9.5 17.5 20 6.5",
  cross: "M6 6 18 18M18 6 6 18",
  down: "M6 9 12 15 18 9",
  next: "M9 5 16 12 9 19",
  speed: "M12 18 17 10 M3 18a10 10 0 1 1 18 0 M3 14H5M7 8 8 9M12 6V8M19 14H21",
  sort: "M4 5H15M4 11H12M4 17H9M17 9V21M13 17 17 21 21 17",
  locate:
    "M4 12a8 8 0 1 0 16 0a8 8 0 1 0-16 0 M12 1V5M12 19V23M1 12H5M19 12H23 M9.5 12a2.5 2.5 0 1 0 5 0a2.5 2.5 0 1 0-5 0",
  refresh: "M20 11a8 8 0 1 0-1.2 5M20 5V11H14",
  upload: "M12 20V4M5 11 12 4 19 11",
  download: "M12 4V20M5 13 12 20 19 13",
  power: "M12 2V11 M7 5a9 9 0 1 0 10 0",
  pause: "M8 5V19M16 5V19",
  play: "M7 4 20 12 7 20Z",
  copy: "M5 15H3V3H15V5 M9 9H21V21H9Z",
  trash: "M3 6H21M9 6V3H15V6M5 6L6 21H18L19 6M10 10V17M14 10V17",
  edit: "M4 15 16 3Q17 2 18 3L21 6Q22 7 21 8L9 20 3 21Z M14 5 19 10",
  bolt: "M14 2 4 14H11L10 22 20 10H13Z",
  link: "M10 6 12 4A5.7 5.7 0 1 1 20 12L18 14M6 10 4 12A5.7 5.7 0 1 0 12 20L14 18M8 16 16 8",
  shield: "M12 2 3.5 5.5V11Q3.5 18 12 22Q20.5 18 20.5 11V5.5Z M8 12L11 15 16 9",
  info: "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0M12 11V16M12 7V7.5",
} as const;

export type Glyph = keyof typeof paths;
const cache = new Map<Glyph, Path2D>();

export function Icon(props: { name: Glyph; size?: number; color: string; weight?: number }) {
  return (
    <Canvas
      style={{ width: props.size ?? 17, height: props.size ?? 17, flexShrink: 0 }}
      draw={(cx, size) => {
        let path = cache.get(props.name);
        if (!path) {
          path = new Path2D(paths[props.name]);
          cache.set(props.name, path);
        }
        cx.scale(size.width / 24, size.height / 24);
        cx.strokeStyle = props.color;
        cx.lineWidth = props.weight ?? 1.85;
        cx.lineJoin = "round";
        cx.lineCap = "round";
        cx.stroke(path);
      }}
    />
  );
}
