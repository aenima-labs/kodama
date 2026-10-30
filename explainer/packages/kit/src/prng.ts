/** Deterministic randomness. No Math.random in figures: same inputs, same pixels. */

export function hash32(input: string | number): number {
  const s = String(input);
  let h = 2166136261 >>> 0;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export type Rng = () => number;

/** mulberry32 */
export function rng(seed: string | number): Rng {
  let a = typeof seed === "number" ? seed >>> 0 : hash32(seed);
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export const range = (r: Rng, a: number, b: number): number => a + (b - a) * r();

export function pick<T>(r: Rng, items: readonly T[]): T {
  const i = Math.min(items.length - 1, Math.floor(r() * items.length));
  return items[i] as T;
}

/** Smooth 1D value noise in [-1, 1]. */
export function noise1(x: number, seed: string | number = 0): number {
  const s = typeof seed === "number" ? seed : hash32(seed);
  const i = Math.floor(x);
  const f = x - i;
  const v = (k: number) => {
    const r = rng((s + k * 374761393) >>> 0);
    return r() * 2 - 1;
  };
  const u = f * f * (3 - 2 * f);
  return v(i) * (1 - u) + v(i + 1) * u;
}
