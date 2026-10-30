import type { CSSProperties, ReactNode } from "react";
import { Block, CARD_TONES, Glyph, TYPE, pt, type CardTone, type GlyphName, type Pt } from "@explainer/kit";

/** A rectangle in figure coordinates; nodes sit on boxes and connectors join their edges. */
export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export const box = (x: number, y: number, w: number, h: number): Box => ({ x, y, w, h });

/** Points on a box edge; `f` is the fraction along that edge (0.5 is the middle). */
export const left = (b: Box, f = 0.5): Pt => pt(b.x, b.y + b.h * f);
export const right = (b: Box, f = 0.5): Pt => pt(b.x + b.w, b.y + b.h * f);
export const top = (b: Box, f = 0.5): Pt => pt(b.x + b.w * f, b.y);
export const bottom = (b: Box, f = 0.5): Pt => pt(b.x + b.w * f, b.y + b.h);

/** A glyph as an inline HTML element, for use inside cards. */
export function Icon({ name, size = 40, color, sw = 2.2 }: { name: GlyphName; size?: number; color: string; sw?: number }) {
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} style={{ flex: "none", display: "block" }}>
      <Glyph name={name} x={size / 2} y={size / 2} size={size} color={color} sw={sw} />
    </svg>
  );
}

/**
 * A card on a box: kicker, title and body, with an optional glyph on the left.
 * Same tones as the kit's Card; `dashed` outlines a card that stands for an absence (a named gap).
 */
export function Node({
  b,
  tone = "plain",
  kicker,
  title,
  icon,
  dashed,
  show = 1,
  pad = "20px 24px",
  center,
  style,
  children,
}: {
  b: Box;
  tone?: CardTone;
  kicker?: string;
  title?: string;
  icon?: GlyphName;
  dashed?: boolean;
  show?: number;
  pad?: string;
  center?: boolean;
  style?: CSSProperties;
  children?: ReactNode;
}) {
  const t = CARD_TONES[tone];
  return (
    <Block x={b.x} y={b.y} w={b.w} h={b.h} show={show}>
      <div
        data-fit=""
        style={{
          boxSizing: "border-box",
          height: "100%",
          background: dashed ? "transparent" : t.bg,
          border: dashed ? `2px dashed ${t.kicker}` : t.border,
          borderRadius: 6,
          padding: pad,
          display: "flex",
          gap: 18,
          alignItems: center ? "center" : "flex-start",
          ...style,
        }}
      >
        {icon && <Icon name={icon} size={38} color={t.kicker} />}
        <div style={{ flex: 1, minWidth: 0 }}>
          {kicker && <div style={{ ...TYPE.kicker, color: t.kicker, marginBottom: 6 }}>{kicker}</div>}
          {title && <div style={{ ...TYPE.heading, fontSize: 26, color: t.head, marginBottom: children ? 6 : 0 }}>{title}</div>}
          {children && <div style={{ ...TYPE.body, color: t.body }}>{children}</div>}
        </div>
      </div>
    </Block>
  );
}

/**
 * Where an idea comes from: the final deck's citation strip ("Why we are not just replicating the donor?"),
 * a Cinzel question on the left and the references on the right, works in italics.
 */
export function Sources({ b, title, show = 1, children }: { b: Box; title: string; show?: number; children: ReactNode }) {
  const t = CARD_TONES.dark;
  return (
    <Block x={b.x} y={b.y} w={b.w} h={b.h} show={show}>
      <div
        data-fit=""
        style={{ boxSizing: "border-box", height: "100%", background: t.bg, borderRadius: 6, padding: "14px 26px", display: "flex", gap: 30, alignItems: "center" }}
      >
        <div style={{ ...TYPE.heading, fontSize: 22, color: t.head, width: 250, flex: "none" }}>{title}</div>
        <div style={{ ...TYPE.body, fontSize: 19, lineHeight: 1.4, color: t.body }}>{children}</div>
      </div>
    </Block>
  );
}
