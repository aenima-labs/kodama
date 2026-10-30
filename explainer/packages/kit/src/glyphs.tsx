/**
 * Line pictograms on a 48 x 48 box, one stroke weight, round caps. The fixed
 * glyph vocabulary of the explainer: every kind of part keeps its glyph.
 */

const PATHS = {
  mic: [
    "M19 6 h10 a5 5 0 0 1 5 5 v11 a10 10 0 0 1 -20 0 v-11 a5 5 0 0 1 5 -5 z",
    "M10 24 a14 14 0 0 0 28 0",
    "M24 38 v6 M17 44 h14",
  ],
  speaker: [
    "M8 19 h8 l11 -9 v28 l-11 -9 h-8 z",
    "M32 17 a10 10 0 0 1 0 14",
    "M37 12 a17 17 0 0 1 0 24",
  ],
  phone: ["M14 5 h20 a4 4 0 0 1 4 4 v30 a4 4 0 0 1 -4 4 h-20 a4 4 0 0 1 -4 -4 v-30 a4 4 0 0 1 4 -4 z", "M21 37 h6"],
  browser: [
    "M7 9 h34 a3 3 0 0 1 3 3 v24 a3 3 0 0 1 -3 3 h-34 a3 3 0 0 1 -3 -3 v-24 a3 3 0 0 1 3 -3 z",
    "M4 17 h40",
    "M10 13 h0.01 M15 13 h0.01",
  ],
  laptop: ["M10 12 h28 v21 h-28 z", "M5 38 h38 l-3 4 h-32 z"],
  server: [
    "M9 8 h30 a2 2 0 0 1 2 2 v10 a2 2 0 0 1 -2 2 h-30 a2 2 0 0 1 -2 -2 v-10 a2 2 0 0 1 2 -2 z",
    "M9 26 h30 a2 2 0 0 1 2 2 v10 a2 2 0 0 1 -2 2 h-30 a2 2 0 0 1 -2 -2 v-10 a2 2 0 0 1 2 -2 z",
    "M13 15 h0.01 M13 33 h0.01 M33 15 h4 M33 33 h4",
  ],
  db: [
    "M10 12 c0 -4 6 -6 14 -6 s14 2 14 6 s-6 6 -14 6 s-14 -2 -14 -6 z",
    "M10 12 v24 c0 4 6 6 14 6 s14 -2 14 -6 v-24",
    "M10 24 c0 4 6 6 14 6 s14 -2 14 -6",
  ],
  cloud: ["M14 37 a8 8 0 0 1 -1 -16 a11 11 0 0 1 21 -3 a9 9 0 0 1 1 19 z"],
  page: ["M12 5 h18 l8 8 v30 h-26 z", "M30 5 v8 h8", "M17 24 h16 M17 31 h16 M17 38 h10"],
  torii: ["M5 12 c6 3 32 3 38 0", "M10 19 h28", "M16 13 v29 M32 13 v29"],
  satellite: [
    "M19 24 a5 5 0 1 0 10 0 a5 5 0 1 0 -10 0 z",
    "M6 24 a18 18 0 1 0 36 0 a18 18 0 1 0 -36 0",
    "M37.5 11.5 h0.01",
  ],
  socket: ["M18 5 v10 M30 5 v10", "M11 15 h26 v7 a13 13 0 0 1 -26 0 z", "M24 35 v9"],
  shield: [
    "M24 5 l16 6 v13 c0 10 -7 16 -16 20 c-9 -4 -16 -10 -16 -20 v-13 z",
    "M16 24 l6 6 l11 -12",
  ],
  quote: [
    "M9 32 v-7 a9 9 0 0 1 9 -9 h1 v5 h-1 a4 4 0 0 0 -4 4 h5 v7 z",
    "M26 32 v-7 a9 9 0 0 1 9 -9 h1 v5 h-1 a4 4 0 0 0 -4 4 h5 v7 z",
  ],
  person: ["M24 6 a7.5 7.5 0 1 0 0.01 0 z", "M9 43 c0 -10 6 -15 15 -15 s15 5 15 15"],
  people: [
    "M17 9 a6 6 0 1 0 0.01 0 z",
    "M5 38 c0 -8 5 -12 12 -12 s12 4 12 12",
    "M33 13 a5 5 0 1 0 0.01 0 z",
    "M31 27 c7 0 12 4 12 11",
  ],
  wave: ["M7 24 v0.01 M13 18 v12 M19 9 v30 M25 15 v18 M31 7 v34 M37 17 v14 M42 24 v0.01"],
  chip: [
    "M14 14 h20 v20 h-20 z",
    "M20 8 v6 M28 8 v6 M20 34 v6 M28 34 v6 M8 20 h6 M8 28 h6 M34 20 h6 M34 28 h6",
    "M20 20 h8 v8 h-8 z",
  ],
  flask: [
    "M19 5 h10 M20 5 v15 L9 39 a3 3 0 0 0 3 5 h24 a3 3 0 0 0 3 -5 L28 20 V5",
    "M14 33 h20",
  ],
  layers: ["M24 6 l19 10 l-19 10 l-19 -10 z", "M5 25 l19 10 l19 -10", "M5 34 l19 10 l19 -10"],
  embed: ["M10 14 h0.01 M24 10 h0.01 M38 16 h0.01", "M14 26 h0.01 M28 24 h0.01 M40 30 h0.01", "M12 38 h0.01 M24 36 h0.01 M36 40 h0.01"],
  key: ["M15 22 a9 9 0 1 0 0.01 0 z", "M24 26 l18 12 M34 33 l-4 5 M39 36 l-4 5"],
  scroll: ["M12 6 h24 v32 a4 4 0 0 1 -4 4 h-20 a4 4 0 0 0 4 -4 v-30 a2 2 0 0 0 -4 0 v6 h4", "M18 14 h12 M18 21 h12 M18 28 h8"],
  gauge: ["M6 34 a18 18 0 0 1 36 0", "M24 34 l9 -12", "M24 34 h0.01"],
  clock: ["M24 5 a19 19 0 1 0 0.01 0 z", "M24 12 v12 l8 5"],
  branch: ["M24 44 v-24", "M24 28 l-10 -9 v-9", "M24 22 l11 -9", "M14 10 h0.01 M35 13 h0.01"],
  eye: ["M3 24 c6 -11 14 -16 21 -16 s15 5 21 16 c-6 11 -14 16 -21 16 s-15 -5 -21 -16 z", "M24 18 a6 6 0 1 0 0.01 0 z"],
  bolt: ["M27 4 l-15 24 h11 l-3 16 l16 -25 h-11 z"],
  nfc: ["M10 36 c-6 -8 -6 -16 0 -24", "M18 31 c-4 -5 -4 -9 0 -14", "M26 26 c-2 -2 -2 -4 0 -6", "M34 8 v32"],
  check: ["M8 25 l11 11 l22 -24"],
  cross: ["M11 11 l26 26 M37 11 l-26 26"],
  home: ["M5 23 L24 7 L43 23", "M10 19 v24 h28 v-24", "M20 43 v-11 h8 v11"],
  photo: ["M6 11 h36 v27 h-36 z", "M6 32 l10 -9 l8 7 l6 -5 l12 9", "M33 16 a3 3 0 1 0 0.01 0 z"],
  film: ["M8 9 h32 v30 h-32 z", "M15 9 v30 M33 9 v30", "M8 17 h7 M8 24 h7 M8 31 h7 M33 17 h7 M33 24 h7 M33 31 h7"],
  letter: ["M6 12 h36 v25 h-36 z", "M6 12 l18 14 l18 -14"],
  book: ["M24 13 c-5 -4 -12 -5 -18 -3 v29 c6 -2 13 -1 18 3 c5 -4 12 -5 18 -3 v-29 c-6 -2 -13 -1 -18 3 z", "M24 13 v29"],
  search: ["M20 7 a13 13 0 1 0 0.01 0 z", "M30 30 l12 12"],
  lock: ["M11 22 h26 v21 h-26 z", "M16 22 v-6 a8 8 0 0 1 16 0 v6", "M24 30 v6"],
  graph: ["M12 8 a4 4 0 1 0 0.01 0 z", "M37 11 a4 4 0 1 0 0.01 0 z", "M24 28 a4 4 0 1 0 0.01 0 z", "M10 36 a4 4 0 1 0 0.01 0 z", "M15 15 l7 10 M34 17 l-8 9 M16 13 h17 M21 34 l-8 4"],
  loop: ["M38 21 a15 15 0 1 0 1 9", "M39 10 v11 h-11"],
  list: ["M9 12 h0.01 M9 24 h0.01 M9 36 h0.01", "M16 12 h24 M16 24 h24 M16 36 h24"],
  scales: ["M24 7 v34", "M15 41 h18", "M8 14 h32", "M8 14 l-5 12 h10 z", "M40 14 l-5 12 h10 z"],
} as const;

export type GlyphName = keyof typeof PATHS;

export function Glyph({
  name,
  x,
  y,
  size = 44,
  color = "currentColor",
  sw = 2.2,
  opacity = 1,
}: {
  name: GlyphName;
  /** Centre of the glyph. */
  x: number;
  y: number;
  size?: number;
  color?: string;
  sw?: number;
  opacity?: number;
}) {
  const s = size / 48;
  return (
    <g
      transform={`translate(${x - size / 2} ${y - size / 2}) scale(${s})`}
      fill="none"
      stroke={color}
      strokeWidth={sw / s}
      strokeLinecap="round"
      strokeLinejoin="round"
      opacity={opacity}
    >
      {PATHS[name].map((d, i) => (
        <path key={i} d={d} />
      ))}
    </g>
  );
}

/** A glyph on a filled disc, as used for the pictogram rows in the IVC53 summary. */
export function GlyphDisc({
  name,
  x,
  y,
  r = 34,
  fill,
  color,
  sw = 2.2,
  opacity = 1,
}: {
  name: GlyphName;
  x: number;
  y: number;
  r?: number;
  fill: string;
  color: string;
  sw?: number;
  opacity?: number;
}) {
  return (
    <g opacity={opacity}>
      <circle cx={x} cy={y} r={r} fill={fill} />
      <Glyph name={name} x={x} y={y} size={r * 1.1} color={color} sw={sw} />
    </g>
  );
}
