import { Badge, Bonsai, C, GRID, Label, colX, easeCubicOut, ringPath, seg } from "@explainer/kit";
import { mark } from "./data";

/** The tree sits in the middle column, at the same place and size on every slide that shares it. */
export const TREE_SIZE = 440;
export const TREE_CX = colX(1) + GRID.col / 2;
export const TREE_CY = 330;
/** Radius of the ensō, used to end lines at its edge. */
export const TREE_R = TREE_SIZE * 0.47;

export function TreeEmblem({ show = 1, label = "木霊 · A spirit in the tree" }: { show?: number; label?: string }) {
  return (
    <g>
      <Bonsai
        mark={mark}
        x={TREE_CX - TREE_SIZE / 2}
        y={TREE_CY - TREE_SIZE / 2}
        size={TREE_SIZE}
        treeColor={C.moss}
        potColor={C.moss}
        ringColor={C.ochre}
        reveal={show}
        opacity={Math.min(1, show * 1.4)}
      />
      <Label x={TREE_CX} y={TREE_CY + TREE_SIZE / 2 + 56} size={19} anchor="middle" tone="accent" opacity={show}>
        {label}
      </Label>
    </g>
  );
}

export interface Ring {
  code: string;
  color: string;
}

/** Heartwood first: L0 at the centre, L3 the outer ring. */
const RADII = [96, 150, 202, 236];
const SPEC = { seed: "kodama-rings", amp: 0.05, harmonics: [2, 3, 4, 5], drift: 0 } as const;
const BADGE_ANGLE = -0.82;

/** The four capture layers as a cross-section of the trunk; each ring grows outward in turn. */
export function RingsEmblem({ rings, t, label }: { rings: Ring[]; t: number; label: string }) {
  const cx = TREE_CX;
  const cy = TREE_CY - 10;
  const grow = (i: number) => seg(t, 0.1 * i, 0.1 * i + 0.8, easeCubicOut);
  const bands = rings
    .map((ring, i) => ({ ring, i, r: RADII[i] as number }))
    .reverse()
    .map(({ ring, i, r }) => {
      const g = grow(i);
      return (
        <g key={ring.code} opacity={Math.min(1, g * 1.6)} transform={`translate(${cx} ${cy}) scale(${0.2 + 0.8 * g}) translate(${-cx} ${-cy})`}>
          <path d={ringPath(cx, cy, r, SPEC)} fill={ring.color} />
        </g>
      );
    });
  const lines = [];
  for (let k = 1; k <= 9; k++) {
    lines.push(
      <path key={k} d={ringPath(cx, cy, (RADII[0] as number) * (k / 10), SPEC)} fill="none" stroke={C.parchment} strokeWidth={1.3} opacity={0.35 * grow(0)} />,
    );
  }
  const badges = rings.map((ring, i) => {
    const inner = i === 0 ? 0 : (RADII[i - 1] as number);
    const r = (inner + (RADII[i] as number)) / 2 + (i === 0 ? 20 : 0);
    return (
      <Badge
        key={ring.code}
        x={cx + r * Math.cos(BADGE_ANGLE)}
        y={cy + r * Math.sin(BADGE_ANGLE)}
        n={ring.code}
        r={19}
        light
        opacity={seg(t, 0.9, 1.2)}
      />
    );
  });
  return (
    <g>
      {bands}
      {lines}
      {badges}
      <Label x={cx} y={cy + (RADII[3] as number) + 70} size={19} anchor="middle" tone="accent" opacity={grow(3)}>
        {label}
      </Label>
    </g>
  );
}
