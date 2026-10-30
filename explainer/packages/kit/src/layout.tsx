import type { CSSProperties, ReactNode } from "react";
import { FIG_H, FIG_W } from "./figure";
import { ThemeProvider } from "./parts";
import { C, F, MATURITY_LABEL, alpha, type Maturity } from "./theme";

/**
 * The slide grid of the final presentation deck, in slide pixels (1920 x 1080).
 * Figures are laid out in the content box: FIG_W x FIG_H at (margin, contentY).
 */
export const GRID = {
  margin: 128,
  eyebrowY: 128,
  titleY: 184,
  contentY: 280,
  footerY: 984,
  gutter: 24,
  col: (FIG_W - 2 * 24) / 3,
} as const;

/** Left edge of column `i` (0..2) in figure coordinates. */
export const colX = (i: number): number => i * (GRID.col + GRID.gutter);

/** Width of `n` adjacent columns with their gutters. */
export const span = (n: number): number => n * GRID.col + (n - 1) * GRID.gutter;

/** The deck's type scale. Cinzel sets lower case as small caps, so labels stay in natural case. */
export const TYPE = {
  eyebrow: { font: `500 24px/1 ${F.display}`, letterSpacing: "0.04em", color: C.ochre },
  wordmark: { font: `700 24px/1 ${F.display}`, letterSpacing: "0.3em", color: C.moss },
  title: { font: `600 56px/1.1 ${F.display}`, letterSpacing: "0.005em", color: C.moss },
  footer: { font: `italic 400 24px/1.3 ${F.serif}`, color: C.bark },
  heading: { font: `600 28px/1.2 ${F.display}`, letterSpacing: "0.01em", color: C.moss },
  tagline: { font: `italic 400 23px/1.35 ${F.serif}`, color: C.bark },
  kicker: { font: `600 19px/1.2 ${F.display}`, letterSpacing: "0.05em", color: C.ochre },
  lead: { font: `400 36px/1.4 ${F.serif}`, color: C.moss },
  item: { font: `600 26px/1.3 ${F.serif}`, color: C.moss },
  body: { font: `400 22px/1.4 ${F.serif}`, color: C.sage },
  stat: { font: `600 44px/1.1 ${F.display}`, color: C.moss },
  mono: { font: `400 18px/1.4 ${F.mono}`, color: C.bark },
} satisfies Record<string, CSSProperties>;

/** Fade in and rise as `show` goes from 0 to 1. */
export const rise = (show: number, d = 14): CSSProperties => ({
  opacity: show,
  transform: show >= 1 ? undefined : `translateY(${(1 - show) * d}px)`,
});

/** The content box as an HTML stage. Drawings go in an `Art` layer; text goes in blocks on the grid. */
export function Stage({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider name="plate">
      <div style={{ position: "relative", width: FIG_W, height: FIG_H }}>{children}</div>
    </ThemeProvider>
  );
}

/** A full-size SVG layer behind the stage's text. */
export function Art({ children }: { children: ReactNode }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={FIG_W}
      height={FIG_H}
      viewBox={`0 0 ${FIG_W} ${FIG_H}`}
      style={{ position: "absolute", left: 0, top: 0, overflow: "visible" }}
    >
      {children}
    </svg>
  );
}

/** An absolutely placed block. With a height, the linter fails it if its text overflows. */
export function Block({
  x,
  y,
  w,
  h,
  show = 1,
  style,
  children,
}: {
  x: number;
  y: number;
  w: number;
  h?: number;
  show?: number;
  style?: CSSProperties;
  children: ReactNode;
}) {
  return (
    <div data-fit="" style={{ position: "absolute", left: x, top: y, width: w, height: h, boxSizing: "border-box", ...rise(show), ...style }}>
      {children}
    </div>
  );
}

export type CardTone = "plain" | "accent" | "dark" | "prototype" | "planned";

export const CARD_TONES: Record<CardTone, { bg: string; border?: string; head: string; body: string; kicker: string }> = {
  plain: { bg: C.paperWarm, head: C.moss, body: C.sage, kicker: C.ochre },
  accent: { bg: C.oxblood, head: C.parchment, body: C.oxbloodInk, kicker: C.oxbloodHead },
  dark: { bg: C.moss, head: C.parchment, body: C.paperWarm, kicker: C.goldTan },
  prototype: { bg: alpha(C.goldTan, 0.42), border: `2px solid ${C.ochre}`, head: C.moss, body: C.sage, kicker: C.ochre },
  planned: { bg: "transparent", border: `2px dashed ${C.ochre}`, head: C.sage, body: C.sage, kicker: C.ochre },
};

/** The card tone that carries a part's maturity: solid running, gold prototype, dashed planned. */
export const maturityTone = (m: Maturity): CardTone => (m === "running" ? "plain" : m);

/** Final-deck card: flat paper, 6 px corners, Cinzel heading, serif body. At most one accent card per slide. */
export function Card({
  tone = "plain",
  kicker,
  title,
  chip,
  pad = "24px 30px",
  show = 1,
  style,
  children,
}: {
  tone?: CardTone;
  kicker?: string;
  title?: string;
  chip?: ReactNode;
  pad?: string;
  show?: number;
  style?: CSSProperties;
  children?: ReactNode;
}) {
  const t = CARD_TONES[tone];
  return (
    <div
      data-fit=""
      style={{
        position: "relative",
        boxSizing: "border-box",
        background: t.bg,
        border: t.border,
        borderRadius: 6,
        padding: pad,
        ...rise(show),
        ...style,
      }}
    >
      {kicker && <div style={{ ...TYPE.kicker, color: t.kicker, marginBottom: 8 }}>{kicker}</div>}
      {(title || chip) && (
        <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", gap: 12, marginBottom: children ? 8 : 0 }}>
          {title && <div style={{ ...TYPE.heading, color: t.head }}>{title}</div>}
          {chip}
        </div>
      )}
      {children && <div style={{ ...TYPE.body, color: t.body }}>{children}</div>}
    </div>
  );
}

/** The statement card: an ochre bar on the left and the lead size. */
export function Quote({ show = 1, style, children }: { show?: number; style?: CSSProperties; children: ReactNode }) {
  return (
    <div
      data-fit=""
      style={{
        boxSizing: "border-box",
        background: C.paperWarm,
        borderLeft: `5px solid ${C.ochre}`,
        borderRadius: 6,
        padding: "32px 44px",
        ...TYPE.lead,
        ...rise(show),
        ...style,
      }}
    >
      {children}
    </div>
  );
}

/** A number as evidence: ochre rule, Cinzel numeral, serif caption. */
export function Stat({ value, label, show = 1 }: { value: string; label: string; show?: number }) {
  return (
    <div style={{ borderTop: `2px solid ${C.ochre}`, paddingTop: 16, ...rise(show) }}>
      <div style={TYPE.stat}>{value}</div>
      <div style={{ ...TYPE.body, marginTop: 6 }}>{label}</div>
    </div>
  );
}

type ChipKind = "tag" | Maturity;

/** A small Cinzel tag. `tag` is a plain moss outline; maturity kinds use the maturity encoding. */
export function Chip({ kind = "tag", children }: { kind?: ChipKind; children: string }) {
  const look: Record<ChipKind, CSSProperties> = {
    tag: { border: `1.5px solid ${C.moss}`, color: C.moss },
    running: { border: `1.5px solid ${C.moss}`, color: C.moss, background: C.paperLight },
    prototype: { border: `1.5px solid ${C.ochre}`, color: C.moss, background: alpha(C.goldTan, 0.6) },
    planned: { border: `1.5px dashed ${C.ochre}`, color: C.bark },
  };
  return (
    <span
      style={{
        font: `600 15px/1 ${F.display}`,
        letterSpacing: "0.06em",
        padding: "6px 10px 5px",
        borderRadius: 4,
        whiteSpace: "nowrap",
        flex: "none",
        alignSelf: "center",
        ...look[kind],
      }}
    >
      {children}
    </span>
  );
}

/** The three-state legend for the maturity encoding. */
export function Legend({ show = 1 }: { show?: number }) {
  const items: Maturity[] = ["running", "prototype", "planned"];
  return (
    <div style={{ display: "flex", gap: 28, alignItems: "center", ...rise(show) }}>
      {items.map((m) => (
        <Chip key={m} kind={m}>
          {MATURITY_LABEL[m]}
        </Chip>
      ))}
    </div>
  );
}

export interface RowSpec {
  /** Small Cinzel line above the title, e.g. "L0" or "A person". */
  kicker?: string;
  title: string;
  sub?: string;
  /** A code line in mono: a path, a model name, a command. */
  code?: string;
  /** Plain tags shown on the right, e.g. "Graph". */
  tags?: string[];
  /** Prototype and planned rows carry a chip; running rows need none. */
  maturity?: Maturity;
  /** quote: italic title. negate: struck through in oxblood. gap: the code line sits in a dashed box. */
  variant?: "quote" | "negate" | "gap";
}

export interface ColumnSpec {
  heading: string;
  tagline?: string;
  /** Frame the whole column in the maturity encoding. */
  frame?: Maturity;
  /** Join the rows with a line and dots: a sequence, top to bottom. */
  flow?: boolean;
  rows: RowSpec[];
}

/** Height of a column's heading block; fixed so rows line up across columns. */
export const COLUMN_HEAD_H = 104;

function FlowMark({ first, last }: { first: boolean; last: boolean }) {
  const line: CSSProperties = { position: "absolute", left: 7, width: 2, background: C.ochre };
  return (
    <>
      {!first && <span style={{ ...line, top: 0, height: "50%" }} />}
      {!last && <span style={{ ...line, top: "50%", height: "50%" }} />}
      <span style={{ position: "absolute", left: 0, top: "50%", width: 16, height: 16, marginTop: -8, borderRadius: 8, background: C.parchment, border: `2px solid ${C.ochre}`, boxSizing: "border-box" }} />
    </>
  );
}

/** One hairline row: kicker, title, a line of explanation, an optional code line and chips. */
export function Row({
  row,
  h,
  flow,
  first = false,
  last = false,
  show = 1,
}: {
  row: RowSpec;
  h?: number;
  flow?: boolean;
  first?: boolean;
  last?: boolean;
  show?: number;
}) {
  const negate = row.variant === "negate";
  const planned = row.maturity === "planned";
  const chips: { label: string; kind: ChipKind }[] = [
    ...(row.tags ?? []).map((label) => ({ label, kind: "tag" as const })),
    ...(row.maturity && row.maturity !== "running" ? [{ label: MATURITY_LABEL[row.maturity], kind: row.maturity }] : []),
  ];
  return (
    <div
      data-fit=""
      style={{
        position: "relative",
        boxSizing: "border-box",
        height: h,
        padding: flow ? "12px 0 12px 40px" : "12px 0",
        borderBottom: last && flow ? undefined : `1px solid ${C.hairline}`,
        display: "flex",
        flexDirection: "column",
        justifyContent: "center",
        ...rise(show, 10),
      }}
    >
      {flow && <FlowMark first={first} last={last} />}
      {row.kicker && <div style={{ ...TYPE.kicker, color: negate ? C.oxblood : C.ochre, marginBottom: 4 }}>{row.kicker}</div>}
      <div style={{ display: "flex", alignItems: "baseline", gap: 10 }}>
        <div
          style={{
            ...TYPE.item,
            flex: 1,
            fontStyle: row.variant === "quote" ? "italic" : undefined,
            fontWeight: row.variant === "quote" ? 400 : undefined,
            color: negate ? C.rose : planned ? C.sage : C.moss,
            textDecoration: negate ? "line-through" : undefined,
          }}
        >
          {row.title}
        </div>
        {chips.map((c) => (
          <Chip key={c.label} kind={c.kind}>
            {c.label}
          </Chip>
        ))}
      </div>
      {row.sub && <div style={{ ...TYPE.body, marginTop: 4 }}>{row.sub}</div>}
      {row.code && (
        <div
          style={{
            ...TYPE.mono,
            marginTop: 6,
            color: negate ? C.oxblood : C.bark,
            alignSelf: "flex-start",
            ...(row.variant === "gap" ? { border: `1.5px dashed ${C.ochre}`, borderRadius: 4, padding: "1px 8px" } : {}),
          }}
        >
          {row.code}
        </div>
      )}
    </div>
  );
}

const FRAME: Record<Maturity, CSSProperties> = {
  running: { border: `2px solid ${C.moss}` },
  prototype: { border: `2px solid ${C.ochre}`, background: alpha(C.goldTan, 0.3) },
  planned: { border: `2px dashed ${C.ochre}` },
};

/** Cinzel heading, italic tagline and an ochre rule, bottom-aligned in a fixed height. */
export function ColumnHead({
  heading,
  tagline,
  chip,
  h = COLUMN_HEAD_H,
  show = 1,
}: {
  heading: string;
  tagline?: string;
  chip?: ReactNode;
  h?: number;
  show?: number;
}) {
  return (
    <div
      style={{
        height: h,
        boxSizing: "border-box",
        borderBottom: `2px solid ${C.ochre}`,
        display: "flex",
        flexDirection: "column",
        justifyContent: "flex-end",
        paddingBottom: 14,
        ...rise(show),
      }}
    >
      <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", gap: 12 }}>
        <div style={TYPE.heading}>{heading}</div>
        {chip}
      </div>
      {tagline && <div style={{ ...TYPE.tagline, marginTop: 6 }}>{tagline}</div>}
    </div>
  );
}

/** A column of rows under a Cinzel heading and an italic tagline; optionally framed by maturity. */
export function Column({
  spec,
  w,
  h,
  rowH,
  head = 1,
  rowShow,
}: {
  spec: ColumnSpec;
  w: number;
  /** Omit to let a framed column hug its rows. */
  h?: number;
  /** Fixed row height, so rows line up with the column opposite. */
  rowH?: number;
  head?: number;
  rowShow?: (i: number) => number;
}) {
  const framed = spec.frame !== undefined;
  return (
    <div
      data-fit=""
      style={{
        width: w,
        height: h,
        boxSizing: "border-box",
        borderRadius: 6,
        padding: framed ? "22px 28px 8px" : 0,
        ...(framed ? { ...FRAME[spec.frame as Maturity], opacity: head } : {}),
      }}
    >
      <ColumnHead
        heading={spec.heading}
        tagline={spec.tagline}
        chip={framed && spec.frame !== "running" ? <Chip kind={spec.frame as Maturity}>{MATURITY_LABEL[spec.frame as Maturity]}</Chip> : undefined}
        h={COLUMN_HEAD_H - (framed ? 22 : 0)}
        show={framed ? 1 : head}
      />
      {spec.rows.map((row, i) => (
        <Row
          key={row.title}
          row={row}
          h={rowH}
          flow={spec.flow}
          first={i === 0}
          last={i === spec.rows.length - 1}
          show={rowShow ? rowShow(i) : 1}
        />
      ))}
    </div>
  );
}
