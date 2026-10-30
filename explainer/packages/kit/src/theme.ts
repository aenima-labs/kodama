import tokens from "../tokens.json";

const p = tokens.palette;

/** Palette from the IVC53 summary (tokens.json), camelCased. */
export const C = {
  parchment: p.parchment.hex,
  paperWarm: p["paper-warm"].hex,
  paperLight: p["paper-light"].hex,
  ink: p["forest-ink"].hex,
  moss: p.moss.hex,
  forestDeep: p["forest-deep"].hex,
  ochre: p.ochre.hex,
  goldTan: p["gold-tan"].hex,
  gold: p.gold.hex,
  oxblood: p.oxblood.hex,
  rose: p.rose.hex,
  taupe: p.taupe.hex,
  leaf: p.leaf.hex,
  leadPale: p["lead-pale"].hex,
  sage: p.sage.hex,
  bark: p.bark.hex,
  hairline: p.hairline.hex,
  oxbloodInk: p["oxblood-ink"].hex,
  oxbloodHead: p["oxblood-head"].hex,
} as const;

export const F = {
  display: "'Cinzel Variable', 'Cinzel', Georgia, serif",
  serif: "'IBM Plex Serif', Georgia, serif",
  mono: "'IBM Plex Mono', ui-monospace, Menlo, monospace",
} as const;

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace("#", "");
  return [
    parseInt(h.slice(0, 2), 16),
    parseInt(h.slice(2, 4), 16),
    parseInt(h.slice(4, 6), 16),
  ];
}

export function mix(a: string, b: string, t: number): string {
  const [ar, ag, ab] = hexToRgb(a);
  const [br, bg, bb] = hexToRgb(b);
  const ch = (x: number, y: number) =>
    Math.round(x + (y - x) * t)
      .toString(16)
      .padStart(2, "0");
  return `#${ch(ar, br)}${ch(ag, bg)}${ch(ab, bb)}`;
}

export function alpha(hex: string, a: number): string {
  const [r, g, b] = hexToRgb(hex);
  return `rgba(${r}, ${g}, ${b}, ${a})`;
}

export type ThemeName = "plate" | "night" | "moss";

export interface Theme {
  name: ThemeName;
  bg: string;
  ink: string;
  inkSoft: string;
  faint: string;
  hair: string;
  tile: string;
  tileHi: string;
  panel: string;
  panelInk: string;
  accent: string;
  glow: string;
  negate: string;
  ok: string;
}

export const THEMES: Record<ThemeName, Theme> = {
  plate: {
    name: "plate",
    bg: C.parchment,
    ink: C.moss,
    inkSoft: C.sage,
    faint: alpha(C.ochre, 0.45),
    hair: alpha(C.ochre, 0.4),
    tile: C.paperWarm,
    tileHi: C.paperLight,
    panel: C.moss,
    panelInk: C.parchment,
    accent: C.ochre,
    glow: C.gold,
    negate: C.oxblood,
    ok: C.moss,
  },
  night: {
    name: "night",
    bg: C.forestDeep,
    ink: C.parchment,
    inkSoft: C.goldTan,
    faint: alpha(C.goldTan, 0.4),
    hair: alpha(C.goldTan, 0.35),
    tile: mix(C.forestDeep, C.moss, 0.55),
    tileHi: mix(C.forestDeep, C.moss, 0.85),
    panel: C.moss,
    panelInk: C.parchment,
    accent: C.goldTan,
    glow: C.gold,
    negate: "#B4503F",
    ok: C.leaf,
  },
  moss: {
    name: "moss",
    bg: C.moss,
    ink: C.parchment,
    inkSoft: C.goldTan,
    faint: alpha(C.goldTan, 0.45),
    hair: alpha(C.goldTan, 0.4),
    tile: mix(C.moss, C.forestDeep, 0.35),
    tileHi: mix(C.moss, C.forestDeep, 0.15),
    panel: C.forestDeep,
    panelInk: C.parchment,
    accent: C.goldTan,
    glow: C.gold,
    negate: "#B4503F",
    ok: C.leaf,
  },
};

/** What exists today. Solid = running, gold fill = prototype, dashed = planned. */
export type Maturity = "running" | "prototype" | "planned";

export interface MaturityStyle {
  fill: string;
  stroke: string;
  strokeWidth: number;
  dash: string | undefined;
  text: string;
  textSoft: string;
}

export function maturityStyle(theme: Theme, m: Maturity): MaturityStyle {
  const dark = theme.name !== "plate";
  switch (m) {
    case "running":
      return {
        fill: dark ? theme.tileHi : theme.tileHi,
        stroke: dark ? C.parchment : C.moss,
        strokeWidth: 2.5,
        dash: undefined,
        text: theme.ink,
        textSoft: theme.inkSoft,
      };
    case "prototype":
      return {
        fill: dark ? alpha(C.gold, 0.28) : alpha(C.goldTan, 0.55),
        stroke: dark ? C.gold : C.ochre,
        strokeWidth: 2.5,
        dash: undefined,
        text: theme.ink,
        textSoft: theme.inkSoft,
      };
    case "planned":
      return {
        fill: "none",
        stroke: dark ? C.goldTan : C.ochre,
        strokeWidth: 2.5,
        dash: "9 7",
        text: theme.inkSoft,
        textSoft: theme.inkSoft,
      };
  }
}

export const MATURITY_LABEL: Record<Maturity, string> = {
  running: "Running today",
  prototype: "Prototype",
  planned: "Planned",
};
