import type { FC } from "react";
import type { ThemeName } from "./theme";

/** The figure canvas. The slide frame leaves exactly this much room (the final deck's content box). */
export const FIG_W = 1664;
export const FIG_H = 680;

export interface StepMeta {
  id: string;
  /** Short label for the presenter and the contact sheet. */
  label: string;
  /** Figure time (seconds) at which this step has fully landed and holds. */
  to: number;
}

export interface FigureProps {
  /** Seconds on the figure clock, 0..duration. A figure is a pure function of its props. */
  t: number;
  /** Index of the active step (the first step whose `to` is >= t). */
  step: number;
  w: number;
  h: number;
}

export interface FigureMeta {
  id: string;
  /** Eyebrow, "Section · Topic", e.g. "One turn · Cite or abstain". */
  eyebrow: string;
  /** Title: one sentence stating the claim, on one line. */
  title: string;
  /** Footer note: 25 words or fewer, on one line. */
  caption: string;
  /** Speaker notes; also written into the PPTX. */
  notes: string;
  theme: ThemeName;
  /** The figure draws its own chrome (cover, closing): no eyebrow, title or footer. */
  bare?: boolean;
  /** Seconds. The last frame (t = duration) is the printable still. */
  duration: number;
  steps: StepMeta[];
  /** Fact ids from data/facts.yaml that this figure shows. */
  facts: string[];
}

export interface FigureDef extends FigureMeta {
  Component: FC<FigureProps>;
}

export function defineFigure(def: FigureDef): FigureDef {
  return def;
}

export function stepIndexAt(steps: StepMeta[], t: number): number {
  for (let i = 0; i < steps.length; i++) {
    if (t <= (steps[i] as StepMeta).to + 1e-6) return i;
  }
  return steps.length - 1;
}
