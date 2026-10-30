import { useId } from "react";
import { getStroke } from "perfect-freehand";
import { rng, range } from "./prng";
import type { Path, Pt } from "./geom";

export interface RingSpec {
  seed: string | number;
  /** Fractional radial wobble, shared by all rings of one tree. */
  amp?: number;
  harmonics?: readonly number[];
  /** How far successive rings drift from the shared shape (0 = perfectly nested). */
  drift?: number;
  squash?: number;
  rot?: number;
  n?: number;
}

/** Points of a hand-grown ring: harmonics with seeded phases, like real growth rings. */
export function ringPoints(
  cx: number,
  cy: number,
  r: number,
  spec: RingSpec,
  index = 0,
): Pt[] {
  const amp = spec.amp ?? 0.06;
  const harmonics = spec.harmonics ?? [2, 3, 4, 5, 7];
  const n = spec.n ?? 96;
  const R = rng(spec.seed);
  const comps = harmonics.map((k) => ({
    k,
    a: range(R, 0.4, 1) / Math.sqrt(k),
    phi: range(R, 0, Math.PI * 2),
    dphi: range(R, -1, 1),
  }));
  const pts: Pt[] = [];
  for (let i = 0; i < n; i++) {
    const th = (i / n) * Math.PI * 2;
    let w = 0;
    for (const c of comps) {
      w += c.a * Math.cos(c.k * th + c.phi + (spec.drift ?? 0) * index * c.dphi);
    }
    const rr = r * (1 + amp * w);
    const x = rr * Math.cos(th + (spec.rot ?? 0));
    const y = rr * Math.sin(th + (spec.rot ?? 0)) * (spec.squash ?? 1);
    pts.push({ x: cx + x, y: cy + y });
  }
  return pts;
}

/** Closed Catmull-Rom spline through the points, as cubic Beziers. */
export function smoothClosed(pts: Pt[]): string {
  const n = pts.length;
  const at = (i: number) => pts[(i + n) % n] as Pt;
  let d = `M${at(0).x.toFixed(1)} ${at(0).y.toFixed(1)}`;
  for (let i = 0; i < n; i++) {
    const p0 = at(i - 1);
    const p1 = at(i);
    const p2 = at(i + 1);
    const p3 = at(i + 2);
    const c1x = p1.x + (p2.x - p0.x) / 6;
    const c1y = p1.y + (p2.y - p0.y) / 6;
    const c2x = p2.x - (p3.x - p1.x) / 6;
    const c2y = p2.y - (p3.y - p1.y) / 6;
    d += `C${c1x.toFixed(1)} ${c1y.toFixed(1)} ${c2x.toFixed(1)} ${c2y.toFixed(1)} ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`;
  }
  return d + "Z";
}

export function ringPath(
  cx: number,
  cy: number,
  r: number,
  spec: RingSpec,
  index = 0,
): string {
  return smoothClosed(ringPoints(cx, cy, r, spec, index));
}

const avg = (a: number, b: number) => (a + b) / 2;

/** A pressure-varying brush stroke as a filled outline (vector, PDF-safe). */
export function brushPath(
  pts: Pt[],
  size = 8,
  opts: { thinning?: number; taperStart?: number; taperEnd?: number } = {},
): string {
  const outline = getStroke(
    pts.map((p) => [p.x, p.y]),
    {
      size,
      thinning: opts.thinning ?? 0.6,
      smoothing: 0.6,
      streamline: 0.4,
      simulatePressure: true,
      start: { taper: opts.taperStart ?? 0 },
      end: { taper: opts.taperEnd ?? 0 },
    },
  );
  const len = outline.length;
  if (len < 4) return "";
  const first = outline[0] as number[];
  const second = outline[1] as number[];
  const third = outline[2] as number[];
  let a = first;
  let b = second;
  let d = `M${(a[0] as number).toFixed(1)},${(a[1] as number).toFixed(1)} Q${(b[0] as number).toFixed(1)},${(b[1] as number).toFixed(1)} ${avg(b[0] as number, third[0] as number).toFixed(1)},${avg(b[1] as number, third[1] as number).toFixed(1)} T`;
  for (let i = 2; i < len - 1; i++) {
    a = outline[i] as number[];
    b = outline[i + 1] as number[];
    d += `${avg(a[0] as number, b[0] as number).toFixed(1)},${avg(a[1] as number, b[1] as number).toFixed(1)} `;
  }
  return d + "Z";
}

/**
 * A tapered filled stroke along a path (a branch or trunk): width runs from
 * w0 at the start to w1 at the end, drawn only up to fraction u, so it can grow.
 */
export function TaperStroke({
  path,
  u = 1,
  w0,
  w1,
  color,
  opacity = 1,
  steps = 36,
}: {
  path: Path;
  u?: number;
  w0: number;
  w1: number;
  color: string;
  opacity?: number;
  steps?: number;
}) {
  if (u <= 0.002) return null;
  const left: Pt[] = [];
  const right: Pt[] = [];
  for (let i = 0; i <= steps; i++) {
    const f = (i / steps) * u;
    const p = path.at(f);
    const width = (w0 + (w1 - w0) * f) / 2;
    const nx = -Math.sin(p.angle);
    const ny = Math.cos(p.angle);
    left.push({ x: p.x + nx * width, y: p.y + ny * width });
    right.push({ x: p.x - nx * width, y: p.y - ny * width });
  }
  const end = path.at(u);
  const endW = (w0 + (w1 - w0) * u) / 2;
  const d =
    "M" +
    left.map((p) => `${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join("L") +
    "L" +
    right
      .reverse()
      .map((p) => `${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
      .join("L") +
    "Z";
  return (
    <g opacity={opacity} fill={color}>
      <path d={d} />
      <circle cx={end.x} cy={end.y} r={Math.max(0.5, endW)} />
    </g>
  );
}

export interface MarkData {
  viewBox: number;
  ring: string;
  tree: string;
  pot: string;
}

/**
 * The traced bonsai (assets/brand/tree/mark.svg). `reveal` grows it from the
 * pot upward (0..1) so the tree can be "planted" in an animation. With
 * `ringColor`, the ensō around it fades in alongside.
 */
export function Bonsai({
  mark,
  x,
  y,
  size,
  treeColor,
  potColor,
  ringColor,
  reveal = 1,
  opacity = 1,
}: {
  mark: MarkData;
  /** Top-left. */
  x: number;
  y: number;
  size: number;
  treeColor: string;
  potColor?: string;
  ringColor?: string;
  reveal?: number;
  opacity?: number;
}) {
  const id = useId().replace(/:/g, "");
  const s = size / mark.viewBox;
  const top = mark.viewBox * (1 - reveal);
  return (
    <g transform={`translate(${x} ${y}) scale(${s})`} opacity={opacity}>
      {ringColor && <g fill={ringColor} opacity={reveal} dangerouslySetInnerHTML={{ __html: mark.ring }} />}
      <defs>
        <clipPath id={`bonsai-${id}`}>
          <rect x={0} y={top} width={mark.viewBox} height={mark.viewBox - top} />
        </clipPath>
      </defs>
      <g clipPath={`url(#bonsai-${id})`}>
        <g fill={treeColor} dangerouslySetInnerHTML={{ __html: mark.tree }} />
        <g fill={potColor ?? treeColor} dangerouslySetInnerHTML={{ __html: mark.pot }} />
      </g>
    </g>
  );
}
