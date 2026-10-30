import {
  createContext,
  useContext,
  type CSSProperties,
  type ReactNode,
} from "react";
import {
  C,
  F,
  THEMES,
  maturityStyle,
  type Maturity,
  type Theme,
  type ThemeName,
} from "./theme";
import type { Pt } from "./geom";
import { Glyph, type GlyphName } from "./glyphs";

const ThemeCtx = createContext<Theme>(THEMES.plate);

export const useTheme = (): Theme => useContext(ThemeCtx);

export function ThemeProvider({
  name,
  children,
}: {
  name: ThemeName;
  children: ReactNode;
}) {
  return <ThemeCtx.Provider value={THEMES[name]}>{children}</ThemeCtx.Provider>;
}

type Tone = "ink" | "soft" | "accent" | "negate" | "panel" | "glow";

function toneColor(theme: Theme, tone: Tone): string {
  switch (tone) {
    case "ink":
      return theme.ink;
    case "soft":
      return theme.inkSoft;
    case "accent":
      return theme.accent;
    case "negate":
      return theme.negate;
    case "panel":
      return theme.panelInk;
    case "glow":
      return theme.glow;
  }
}

export interface TextProps {
  x: number;
  y: number;
  children: string;
  size?: number;
  anchor?: "start" | "middle" | "end";
  tone?: Tone;
  color?: string;
  weight?: number;
  opacity?: number;
  /** Line height multiplier for multi-line strings (\n). */
  lh?: number;
  strike?: boolean;
}

function lines(text: string): string[] {
  return text.split("\n");
}

function multiline(
  x: number,
  y: number,
  text: string,
  size: number,
  lh: number,
  anchor: "start" | "middle" | "end",
) {
  const parts = lines(text);
  return parts.map((l, i) => (
    <tspan key={i} x={x} y={y + i * size * lh} textAnchor={anchor}>
      {l}
    </tspan>
  ));
}

/** Cinzel in natural case, lightly tracked: lower case sets as small caps. The label voice of the deck. */
export function Label({
  x,
  y,
  children,
  size = 20,
  anchor = "start",
  tone = "accent",
  color,
  weight = 600,
  opacity = 1,
  lh = 1.3,
  track = 0.04,
}: TextProps & { track?: number }) {
  const theme = useTheme();
  const style: CSSProperties = { letterSpacing: `${track}em` };
  return (
    <text
      x={x}
      y={y}
      fontFamily={F.display}
      fontSize={size}
      fontWeight={weight}
      fill={color ?? toneColor(theme, tone)}
      opacity={opacity}
      textAnchor={anchor}
      style={style}
    >
      {multiline(x, y, children, size, lh, anchor)}
    </text>
  );
}

/** Mono, natural case, no tracking: numbers, paths, identifiers. */
export function Mono({
  x,
  y,
  children,
  size = 18,
  anchor = "start",
  tone = "soft",
  color,
  weight = 400,
  opacity = 1,
  lh = 1.4,
  strike,
}: TextProps) {
  const theme = useTheme();
  return (
    <text
      x={x}
      y={y}
      fontFamily={F.mono}
      fontSize={size}
      fontWeight={weight}
      fill={color ?? toneColor(theme, tone)}
      opacity={opacity}
      textAnchor={anchor}
      textDecoration={strike ? "line-through" : undefined}
    >
      {multiline(x, y, children, size, lh, anchor)}
    </text>
  );
}

/** Serif body voice. */
export function Serif({
  x,
  y,
  children,
  size = 24,
  anchor = "start",
  tone = "ink",
  color,
  weight = 400,
  opacity = 1,
  lh = 1.35,
  italic,
  strike,
}: TextProps & { italic?: boolean }) {
  const theme = useTheme();
  return (
    <text
      x={x}
      y={y}
      fontFamily={F.serif}
      fontSize={size}
      fontWeight={weight}
      fontStyle={italic ? "italic" : "normal"}
      fill={color ?? toneColor(theme, tone)}
      opacity={opacity}
      textAnchor={anchor}
      textDecoration={strike ? "line-through" : undefined}
    >
      {multiline(x, y, children, size, lh, anchor)}
    </text>
  );
}

/** Cinzel: titles and names only. */
export function Display({
  x,
  y,
  children,
  size = 30,
  anchor = "start",
  tone = "ink",
  color,
  weight = 600,
  opacity = 1,
  lh = 1.2,
  track = 0.04,
  upper = false,
}: TextProps & { track?: number; upper?: boolean }) {
  const theme = useTheme();
  return (
    <text
      x={x}
      y={y}
      fontFamily={F.display}
      fontSize={size}
      fontWeight={weight}
      fill={color ?? toneColor(theme, tone)}
      opacity={opacity}
      textAnchor={anchor}
      style={{ letterSpacing: `${track}em` }}
    >
      {multiline(x, y, upper ? children.toUpperCase() : children, size, lh, anchor)}
    </text>
  );
}

/** Numbered disc tying a callout to a figure part (oxblood in plate; light on dark). */
export function Badge({
  x,
  y,
  n,
  r = 17,
  light,
  opacity = 1,
  scale = 1,
}: {
  x: number;
  y: number;
  n: number | string;
  r?: number;
  light?: boolean;
  opacity?: number;
  scale?: number;
}) {
  const theme = useTheme();
  const fill = light ? C.parchment : theme.name === "plate" ? C.oxblood : "#B4503F";
  const ink = light ? C.ink : C.parchment;
  return (
    <g transform={`translate(${x} ${y}) scale(${scale})`} opacity={opacity}>
      <circle r={r} fill={fill} stroke={light ? C.ink : "none"} strokeWidth={light ? 1 : 0} />
      <text
        y={r * 0.36}
        textAnchor="middle"
        fontFamily={F.display}
        fontWeight={700}
        fontSize={r * 1.05}
        fill={ink}
      >
        {n}
      </text>
    </g>
  );
}

/** Hairline leader with a small dot at the anchored end. */
export function Leader({
  from,
  to,
  tone = "accent",
  dot = true,
  opacity = 1,
  width = 1.5,
  dash,
}: {
  from: Pt;
  to: Pt;
  tone?: Tone;
  dot?: boolean;
  opacity?: number;
  width?: number;
  dash?: string;
}) {
  const theme = useTheme();
  const color = toneColor(theme, tone);
  return (
    <g opacity={opacity}>
      <line
        x1={from.x}
        y1={from.y}
        x2={to.x}
        y2={to.y}
        stroke={color}
        strokeWidth={width}
        strokeDasharray={dash}
      />
      {dot && <circle cx={from.x} cy={from.y} r={3.5} fill={color} />}
    </g>
  );
}

export function Tile({
  x,
  y,
  w,
  h,
  r = 14,
  fill,
  stroke,
  strokeWidth = 0,
  dash,
  opacity = 1,
  children,
}: {
  x: number;
  y: number;
  w: number;
  h: number;
  r?: number;
  fill?: string;
  stroke?: string;
  strokeWidth?: number;
  dash?: string;
  opacity?: number;
  children?: ReactNode;
}) {
  const theme = useTheme();
  return (
    <g opacity={opacity}>
      <rect
        x={x}
        y={y}
        width={w}
        height={h}
        rx={r}
        fill={fill ?? theme.tile}
        stroke={stroke ?? "none"}
        strokeWidth={strokeWidth}
        strokeDasharray={dash}
      />
      {children}
    </g>
  );
}

/**
 * A system part drawn with the maturity encoding: solid = running today,
 * gold fill = prototype, dashed = planned.
 */
export function Part({
  x,
  y,
  w,
  h,
  title,
  sub,
  maturity,
  glyph,
  r = 14,
  titleSize = 24,
  subSize = 17,
  opacity = 1,
  align = "left",
}: {
  x: number;
  y: number;
  w: number;
  h: number;
  title: string;
  sub?: string;
  maturity: Maturity;
  glyph?: GlyphName;
  r?: number;
  titleSize?: number;
  subSize?: number;
  opacity?: number;
  align?: "left" | "center";
}) {
  const theme = useTheme();
  const s = maturityStyle(theme, maturity);
  const gx = glyph ? 24 + titleSize * 0.9 : 0;
  const tx = align === "center" ? x + w / 2 : x + 20 + (glyph ? gx : 0);
  const anchor = align === "center" ? "middle" : "start";
  const cy = y + h / 2;
  return (
    <g opacity={opacity}>
      <rect
        x={x}
        y={y}
        width={w}
        height={h}
        rx={r}
        fill={s.fill}
        stroke={s.stroke}
        strokeWidth={s.strokeWidth}
        strokeDasharray={s.dash}
      />
      {glyph && (
        <Glyph
          name={glyph}
          x={x + 20 + titleSize * 0.7}
          y={cy}
          size={titleSize * 1.55}
          color={s.stroke}
          sw={2}
        />
      )}
      <Serif
        x={tx}
        y={sub ? cy - 2 : cy + titleSize * 0.33}
        size={titleSize}
        weight={600}
        color={s.text}
        anchor={anchor}
      >
        {title}
      </Serif>
      {sub && (
        <Mono
          x={tx}
          y={cy + subSize * 1.35}
          size={subSize}
          color={s.textSoft}
          anchor={anchor}
        >
          {sub}
        </Mono>
      )}
    </g>
  );
}

/** Figure root: sizes the SVG and provides the theme. */
export function FigureSvg({
  theme,
  w,
  h,
  children,
}: {
  theme: ThemeName;
  w: number;
  h: number;
  children: ReactNode;
}) {
  return (
    <ThemeProvider name={theme}>
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width={w}
        height={h}
        viewBox={`0 0 ${w} ${h}`}
        style={{ display: "block", overflow: "visible" }}
      >
        {children}
      </svg>
    </ThemeProvider>
  );
}

/** "FIG. 02 · CROSS-SECTION": the plate caption in the figure's top-left corner. */
export function FigTag({ n, children }: { n: number; children: string }) {
  return (
    <Label x={0} y={16} size={16} tone="soft" track={0.16}>
      {`Fig. ${String(n).padStart(2, "0")} · ${children}`}
    </Label>
  );
}

/** A small rounded status chip in the maturity encoding. */
export function MaturityChip({
  x,
  y,
  maturity,
  w = 150,
  h = 34,
  label,
  opacity = 1,
}: {
  x: number;
  y: number;
  maturity: Maturity;
  w?: number;
  h?: number;
  label?: string;
  opacity?: number;
}) {
  const theme = useTheme();
  const s = maturityStyle(theme, maturity);
  return (
    <g opacity={opacity}>
      <rect
        x={x}
        y={y}
        width={w}
        height={h}
        rx={8}
        fill={s.fill}
        stroke={s.stroke}
        strokeWidth={2}
        strokeDasharray={s.dash}
      />
      <Label x={x + w / 2} y={y + h / 2 + 6} size={16} anchor="middle" tone="ink" track={0.1} color={s.text}>
        {label ?? maturity}
      </Label>
    </g>
  );
}

/** The three-state legend for the maturity encoding. */
export function MaturityLegend({ x, y, size = 17 }: { x: number; y: number; size?: number }) {
  const theme = useTheme();
  const items: { m: Maturity; label: string }[] = [
    { m: "running", label: "Running today" },
    { m: "prototype", label: "Prototype" },
    { m: "planned", label: "Planned" },
  ];
  let cx = x;
  return (
    <g>
      {items.map(({ m, label }) => {
        const s = maturityStyle(theme, m);
        const at = cx;
        cx += size * 0.62 * label.length + 74;
        return (
          <g key={m}>
            <rect
              x={at}
              y={y - size * 0.95}
              width={34}
              height={size * 1.25}
              rx={5}
              fill={s.fill}
              stroke={s.stroke}
              strokeWidth={2}
              strokeDasharray={s.dash}
            />
            <Label x={at + 46} y={y} size={size} tone="soft" track={0.1}>
              {label}
            </Label>
          </g>
        );
      })}
    </g>
  );
}
