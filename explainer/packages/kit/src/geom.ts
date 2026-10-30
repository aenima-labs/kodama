export interface Pt {
  x: number;
  y: number;
}

export const pt = (x: number, y: number): Pt => ({ x, y });

function cubic(p0: Pt, p1: Pt, p2: Pt, p3: Pt, u: number): Pt {
  const v = 1 - u;
  const a = v * v * v;
  const b = 3 * v * v * u;
  const c = 3 * v * u * u;
  const d = u * u * u;
  return {
    x: a * p0.x + b * p1.x + c * p2.x + d * p3.x,
    y: a * p0.y + b * p1.y + c * p2.y + d * p3.y,
  };
}

/**
 * A sampled path with arc-length parameterisation, usable without a DOM so
 * particles along it are deterministic in the browser and in Node.
 */
export class Path {
  readonly pts: Pt[];
  readonly cum: number[];
  readonly length: number;

  constructor(pts: Pt[]) {
    this.pts = pts;
    this.cum = [0];
    for (let i = 1; i < pts.length; i++) {
      const a = pts[i - 1] as Pt;
      const b = pts[i] as Pt;
      this.cum.push((this.cum[i - 1] as number) + Math.hypot(b.x - a.x, b.y - a.y));
    }
    this.length = this.cum[this.cum.length - 1] as number;
  }

  static cubic(p0: Pt, p1: Pt, p2: Pt, p3: Pt, n = 56): Path {
    const pts: Pt[] = [];
    for (let i = 0; i <= n; i++) pts.push(cubic(p0, p1, p2, p3, i / n));
    return new Path(pts);
  }

  /** S-curve between two points with horizontal (default) or vertical tangents. */
  static between(a: Pt, b: Pt, opts: { vertical?: boolean; bend?: number } = {}): Path {
    const bend = opts.bend ?? 0.5;
    if (opts.vertical) {
      const dy = (b.y - a.y) * bend;
      return Path.cubic(a, pt(a.x, a.y + dy), pt(b.x, b.y - dy), b);
    }
    const dx = (b.x - a.x) * bend;
    return Path.cubic(a, pt(a.x + dx, a.y), pt(b.x - dx, b.y), b);
  }

  static line(a: Pt, b: Pt): Path {
    return new Path([a, b]);
  }

  /** Open Catmull-Rom spline through the points, sampled `per` times per span. */
  static through(points: Pt[], per = 28): Path {
    const out: Pt[] = [];
    const at = (i: number) => points[Math.max(0, Math.min(points.length - 1, i))] as Pt;
    for (let i = 0; i < points.length - 1; i++) {
      const p0 = at(i - 1);
      const p1 = at(i);
      const p2 = at(i + 1);
      const p3 = at(i + 2);
      for (let k = 0; k < per; k++) {
        const u = k / per;
        const u2 = u * u;
        const u3 = u2 * u;
        out.push({
          x: 0.5 * (2 * p1.x + (-p0.x + p2.x) * u + (2 * p0.x - 5 * p1.x + 4 * p2.x - p3.x) * u2 + (-p0.x + 3 * p1.x - 3 * p2.x + p3.x) * u3),
          y: 0.5 * (2 * p1.y + (-p0.y + p2.y) * u + (2 * p0.y - 5 * p1.y + 4 * p2.y - p3.y) * u2 + (-p0.y + 3 * p1.y - 3 * p2.y + p3.y) * u3),
        });
      }
    }
    out.push(points[points.length - 1] as Pt);
    return new Path(out);
  }

  /** Concatenate paths end to start. */
  static join(...paths: Path[]): Path {
    const pts: Pt[] = [];
    for (const p of paths) pts.push(...(pts.length ? p.pts.slice(1) : p.pts));
    return new Path(pts);
  }

  reverse(): Path {
    return new Path(this.pts.slice().reverse());
  }

  at(u: number): Pt & { angle: number } {
    const target = Math.min(1, Math.max(0, u)) * this.length;
    let lo = 0;
    let hi = this.cum.length - 1;
    while (hi - lo > 1) {
      const mid = (lo + hi) >> 1;
      if ((this.cum[mid] as number) <= target) lo = mid;
      else hi = mid;
    }
    const a = this.pts[lo] as Pt;
    const b = this.pts[hi] as Pt;
    const span = (this.cum[hi] as number) - (this.cum[lo] as number) || 1;
    const f = (target - (this.cum[lo] as number)) / span;
    return {
      x: a.x + (b.x - a.x) * f,
      y: a.y + (b.y - a.y) * f,
      angle: Math.atan2(b.y - a.y, b.x - a.x),
    };
  }

  /** The first fraction u of the path as an SVG path string. */
  d(u = 1): string {
    const end = Math.min(1, Math.max(0, u)) * this.length;
    if (end <= 0) return "";
    const out: string[] = [];
    for (let i = 0; i < this.pts.length; i++) {
      const p = this.pts[i] as Pt;
      const c = this.cum[i] as number;
      if (c > end) {
        const q = this.at(u);
        out.push(`L${q.x.toFixed(1)} ${q.y.toFixed(1)}`);
        break;
      }
      out.push(`${i === 0 ? "M" : "L"}${p.x.toFixed(1)} ${p.y.toFixed(1)}`);
    }
    return out.join("");
  }
}

export function polarToXY(cx: number, cy: number, r: number, a: number): Pt {
  return { x: cx + r * Math.cos(a), y: cy + r * Math.sin(a) };
}
