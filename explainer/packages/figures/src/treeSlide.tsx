import {
  Art,
  Block,
  C,
  COLUMN_HEAD_H,
  Column,
  FIG_H,
  GRID,
  Glyph,
  Path,
  Stage,
  Thread,
  colX,
  defineFigure,
  easeCubicOut,
  pt,
  seg,
  stagger,
  type ColumnSpec,
  type FigureDef,
  type FigureMeta,
  type FigureProps,
} from "@explainer/kit";
import { RingsEmblem, TREE_CX, TREE_CY, TREE_R, TreeEmblem, type Ring } from "./emblem";

export interface TreeSlideSpec extends Omit<FigureMeta, "theme" | "duration" | "steps"> {
  left: ColumnSpec;
  right: ColumnSpec;
  /** The centre: the bonsai (default) or the four rings in cross-section. */
  rings?: Ring[];
  centreLabel?: string;
  /** Fixed row height, so the rows on both sides line up. */
  rowH?: number;
  /**
   * Draw each left row through the tree to the right row opposite (needs `rowH`).
   * A right row with variant "negate" is stopped at the tree.
   */
  links?: boolean;
}

const T = { tree: 1.2, left: 3.0, right: 5.0 } as const;

/** Rows share the height from under the column heading down to the tree's foot, up to a comfortable maximum. */
const ROWS_BOTTOM = 600;
const MAX_ROW_H = 140;
const autoRowH = (n: number) => Math.min(MAX_ROW_H, Math.floor((ROWS_BOTTOM - COLUMN_HEAD_H) / n));

/** Where a line from (x, y) meets the ensō, 10 px outside it. */
function onRing(x: number, y: number) {
  const a = Math.atan2(y - TREE_CY, x - TREE_CX);
  return pt(TREE_CX + (TREE_R + 10) * Math.cos(a), TREE_CY + (TREE_R + 10) * Math.sin(a));
}

/** The tree in the middle column, a column of rows on either side: the deck's signature layout. */
export function defineTreeSlide(spec: TreeSlideSpec): FigureDef {
  const { left, right, rings, centreLabel, rowH, links, ...meta } = spec;

  function TreeSlide({ t }: FigureProps) {
    const tree = seg(t, 0, T.tree, easeCubicOut);
    const leftHead = seg(t, T.tree, T.tree + 0.6, easeCubicOut);
    const leftRow = (i: number) => stagger(t, T.tree + 0.3, T.left, i, left.rows.length, 0.45);
    const rightHead = seg(t, T.left, T.left + 0.6, easeCubicOut);
    const rightRow = (i: number) => stagger(t, T.left + 0.3, T.right, i, right.rows.length, 0.45);
    const rowY = (i: number) => COLUMN_HEAD_H + (rowH as number) * (i + 0.5);

    return (
      <Stage>
        <Art>
          {rings ? (
            <RingsEmblem rings={rings} t={t} label={centreLabel ?? ""} />
          ) : (
            <TreeEmblem show={tree} label={centreLabel} />
          )}
          {links &&
            left.rows.map((_, i) => {
              const y = rowY(i);
              const from = pt(GRID.col + 14, y);
              const to = pt(colX(2) - 14, y);
              const stopped = right.rows[i]?.variant === "negate";
              const gap = right.rows[i]?.variant === "gap";
              const out = onRing(to.x, to.y);
              return (
                <g key={i}>
                  <Thread path={Path.line(from, onRing(from.x, from.y))} u={leftRow(i)} color={C.ochre} width={2} />
                  {stopped ? (
                    <g opacity={rightRow(i)}>
                      <Glyph name="cross" x={out.x + 18} y={out.y} size={26} color={C.oxblood} sw={3} />
                    </g>
                  ) : (
                    <Thread path={Path.line(out, to)} u={rightRow(i)} color={C.ochre} width={2} dash={gap ? "7 6" : undefined} arrow />
                  )}
                </g>
              );
            })}
        </Art>
        {[
          { spec: left, x: 0, head: leftHead, rowShow: leftRow },
          { spec: right, x: colX(2), head: rightHead, rowShow: rightRow },
        ].map((side) => (
          <Block key={side.spec.heading} x={side.x} y={0} w={GRID.col} h={FIG_H}>
            <Column
              spec={side.spec}
              w={GRID.col}
              h={side.spec.frame ? undefined : FIG_H}
              rowH={rowH ?? autoRowH(side.spec.rows.length)}
              head={side.head}
              rowShow={side.rowShow}
            />
          </Block>
        ))}
      </Stage>
    );
  }

  return defineFigure({
    ...meta,
    theme: "plate",
    duration: T.right,
    steps: [
      { id: "tree", label: rings ? "the rings" : "the tree", to: T.tree },
      { id: "left", label: left.heading.toLowerCase(), to: T.left },
      { id: "right", label: right.heading.toLowerCase(), to: T.right },
    ],
    Component: TreeSlide,
  });
}
