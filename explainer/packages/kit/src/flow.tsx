import type { Path } from "./geom";
import { clamp } from "./motion";

/** A drawn line, optionally only the first fraction `u` of it. */
export function Thread({
  path,
  u = 1,
  color,
  width = 2,
  dash,
  opacity = 1,
  arrow,
}: {
  path: Path;
  u?: number;
  color: string;
  width?: number;
  dash?: string;
  opacity?: number;
  arrow?: boolean;
}) {
  if (u <= 0) return null;
  const end = path.at(u);
  return (
    <g opacity={opacity}>
      <path
        d={path.d(u)}
        fill="none"
        stroke={color}
        strokeWidth={width}
        strokeDasharray={dash}
        strokeLinecap="round"
      />
      {arrow && u >= 0.999 && (
        <path
          d="M-10 -6 L0 0 L-10 6"
          fill="none"
          stroke={color}
          strokeWidth={width}
          strokeLinecap="round"
          strokeLinejoin="round"
          transform={`translate(${end.x} ${end.y}) rotate(${(end.angle * 180) / Math.PI})`}
        />
      )}
    </g>
  );
}

/**
 * Particles travelling along a path. A pure function of t: position is
 * (t * speed + phase + k / count) mod 1, so frames are reproducible.
 */
export function Flow({
  path,
  t,
  speed = 0.16,
  count = 3,
  phase = 0,
  color,
  r = 5,
  opacity = 1,
  trail = 0.035,
  from = 0,
  to = 1,
}: {
  path: Path;
  t: number;
  speed?: number;
  count?: number;
  phase?: number;
  color: string;
  r?: number;
  opacity?: number;
  trail?: number;
  /** Restrict travel to this portion of the path. */
  from?: number;
  to?: number;
}) {
  const dots = [];
  for (let k = 0; k < count; k++) {
    const raw = (((t * speed + phase + k / count) % 1) + 1) % 1;
    const u = from + (to - from) * raw;
    const fade = Math.min(clamp(raw / 0.1), clamp((1 - raw) / 0.1));
    const p = path.at(u);
    const q = path.at(Math.max(from, u - trail));
    dots.push(
      <g key={k} opacity={fade * opacity}>
        <line
          x1={q.x}
          y1={q.y}
          x2={p.x}
          y2={p.y}
          stroke={color}
          strokeWidth={r * 1.1}
          strokeLinecap="round"
          opacity={0.35}
        />
        <circle cx={p.x} cy={p.y} r={r} fill={color} />
      </g>,
    );
  }
  return <g>{dots}</g>;
}
