import {
  easeBackOut,
  easeCubicIn,
  easeCubicInOut,
  easeCubicOut,
  easeSinInOut,
  easeQuadOut,
} from "d3-ease";

export { easeBackOut, easeCubicIn, easeCubicInOut, easeCubicOut, easeSinInOut, easeQuadOut };

export const clamp = (x: number, a = 0, b = 1): number =>
  Math.min(b, Math.max(a, x));

export const lerp = (a: number, b: number, u: number): number => a + (b - a) * u;

/** Progress of the window [a, b] at time t, eased. 0 before a, 1 after b. */
export function seg(
  t: number,
  a: number,
  b: number,
  ease: (u: number) => number = easeCubicInOut,
): number {
  if (b <= a) return t >= b ? 1 : 0;
  return ease(clamp((t - a) / (b - a)));
}

/** 1 inside [a, b] with soft edges of width `edge`, else 0. */
export function window01(t: number, a: number, b: number, edge = 0.25): number {
  return seg(t, a, a + edge, easeCubicOut) * (1 - seg(t, b - edge, b, easeCubicIn));
}

/** Stagger helper: progress of item i of n inside [a, b], each taking `span` of the window. */
export function stagger(
  t: number,
  a: number,
  b: number,
  i: number,
  n: number,
  span = 0.35,
  ease: (u: number) => number = easeCubicOut,
): number {
  const w = b - a;
  const start = a + (w * (1 - span) * i) / Math.max(1, n - 1);
  return seg(t, start, start + w * span, ease);
}

/** Breathing: slow sine in [0, 1] with the product's 4.2 s period (KMotion.breath). */
export function breath(t: number, period = 4.2, phase = 0): number {
  return 0.5 - 0.5 * Math.cos(((t + phase) / period) * Math.PI * 2);
}
