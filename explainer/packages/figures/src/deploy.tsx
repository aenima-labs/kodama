import {
  Art,
  Block,
  Bonsai,
  C,
  COLUMN_HEAD_H,
  ColumnHead,
  Flow,
  Glyph,
  Label,
  Path,
  Row,
  Serif,
  Stage,
  Thread,
  defineFigure,
  easeCubicOut,
  pt,
  seg,
  stagger,
  type ColumnSpec,
  type FigureProps,
} from "@explainer/kit";
import { mark } from "./data";
import { Node, box } from "./schematic";

const PANEL_W = 640;
const RIGHT_X = 1024;
const ROWS_Y = 370;
const ROW_H = 103;

const HOME: ColumnSpec = {
  heading: "On their own device",
  tagline: "For ultimate data safety.",
  rows: [
    { title: "Nothing leaves the house", sub: "Memory, models and voice run on the device." },
    { title: "Opened in person", sub: "A tap on the device unlocks the presence." },
    { title: "Theirs to keep", sub: "It keeps working without us." },
  ],
};

const CLOUD: ColumnSpec = {
  heading: "Hosted by Kodama",
  tagline: "For convenience.",
  rows: [
    { title: "Ready on day one", sub: "Nothing to install; we run updates and backups." },
    { title: "Reachable anywhere", sub: "Both apps, at home or travelling." },
    { title: "EU only, a key per donor", sub: "Destroy the key and the archive is gone." },
  ],
};

const HOUSE_CX = 320;
const DEVICE = { x: HOUSE_CX - 64, y: 236, w: 128, h: 92 };
const CLOUD_D = "M14 37 a8 8 0 0 1 -1 -16 a11 11 0 0 1 21 -3 a9 9 0 0 1 1 19 z";
const CLOUD_S = 7.2;
const CLOUD_CX = RIGHT_X + PANEL_W / 2;
const CLOUD_X = CLOUD_CX - 24.5 * CLOUD_S;
const CLOUD_Y = 236 - 24.5 * CLOUD_S;

const SAME = box(684, 140, 320, 210);

function Deploy({ t }: FigureProps) {
  const home = seg(t, 0, 1.0, easeCubicOut);
  const homeRow = (i: number) => stagger(t, 0.6, 1.8, i, 3, 0.5);
  const cloud = seg(t, 1.8, 2.8, easeCubicOut);
  const cloudRow = (i: number) => stagger(t, 2.4, 3.6, i, 3, 0.5);
  const same = seg(t, 3.6, 4.4, easeCubicOut);

  const devMid = pt(DEVICE.x + DEVICE.w / 2, DEVICE.y + DEVICE.h / 2);
  const homeLinks = [pt(150, 290), pt(490, 290)].map((p) => Path.between(p, devMid));
  const cloudMid = pt(CLOUD_CX, 232);
  const cloudLinks = [pt(RIGHT_X + 40, 330), pt(RIGHT_X + PANEL_W - 40, 330)].map((p) =>
    Path.through([p, pt((p.x + cloudMid.x) / 2, 300), cloudMid]),
  );

  return (
    <Stage>
      <Art>
        {/* the home: the device sits in the family's own house or office */}
        <g opacity={home}>
          <path d={`M80 196 L${HOUSE_CX} 120 L560 196 V350 H80 Z`} fill={C.paperWarm} />
          <path d={`M44 214 L${HOUSE_CX} 112 L596 214`} fill="none" stroke={C.moss} strokeWidth={4} strokeLinejoin="round" strokeLinecap="round" />
          {homeLinks.map((p, i) => (
            <Thread key={i} path={p} color={C.ochre} width={2} />
          ))}
          {homeLinks.map((p, i) => (
            <Flow key={i} path={p} t={t} color={C.ochre} r={4} count={2} phase={i * 0.4} />
          ))}
          <rect x={DEVICE.x} y={DEVICE.y} width={DEVICE.w} height={DEVICE.h} rx={14} fill={C.moss} />
          <Bonsai mark={mark} x={HOUSE_CX - 36} y={DEVICE.y + 10} size={72} treeColor={C.parchment} ringColor={C.goldTan} />
          <Glyph name="person" x={130} y={290} size={52} color={C.moss} />
          <Glyph name="person" x={510} y={290} size={52} color={C.moss} />
          <Glyph name="lock" x={HOUSE_CX} y={168} size={34} color={C.ochre} />
        </g>

        {/* the cloud: the same presence, run by us in the EU */}
        <g opacity={cloud}>
          {cloudLinks.map((p, i) => (
            <Thread key={i} path={p} color={C.ochre} width={2} />
          ))}
          {cloudLinks.map((p, i) => (
            <Flow key={i} path={p} t={t} color={C.ochre} r={4} count={2} phase={0.2 + i * 0.4} to={0.7} />
          ))}
          <path d={CLOUD_D} transform={`translate(${CLOUD_X} ${CLOUD_Y}) scale(${CLOUD_S})`} fill={C.paperWarm} stroke={C.moss} strokeWidth={4 / CLOUD_S} />
          <Glyph name="server" x={CLOUD_CX} y={226} size={58} color={C.moss} />
          <Label x={CLOUD_CX} y={288} size={18} anchor="middle">
            EU data centre
          </Label>
          <Glyph name="phone" x={RIGHT_X + 40} y={350} size={44} color={C.moss} />
          <Glyph name="laptop" x={RIGHT_X + PANEL_W - 40} y={350} size={48} color={C.moss} />
        </g>

        <g opacity={same}>
          <Thread path={Path.line(pt(SAME.x, SAME.y + SAME.h / 2), pt(612, SAME.y + SAME.h / 2))} color={C.moss} width={2.5} arrow />
          <Thread path={Path.line(pt(SAME.x + SAME.w, SAME.y + SAME.h / 2), pt(RIGHT_X + 60, SAME.y + SAME.h / 2))} color={C.moss} width={2.5} arrow />
          <Serif x={SAME.x + SAME.w / 2} y={SAME.y + SAME.h + 44} size={21} anchor="middle" italic tone="soft" lh={1.4}>
            {"The family chooses,\nand may change their mind."}
          </Serif>
        </g>
      </Art>

      <Node b={SAME} tone="dark" kicker="Either way" title="The same presence" show={same} pad="22px 26px">
        Same memory, same guide, same limits.
      </Node>

      {[
        { spec: HOME, x: 0, head: home, row: homeRow },
        { spec: CLOUD, x: RIGHT_X, head: cloud, row: cloudRow },
      ].map((side) => (
        <Block key={side.spec.heading} x={side.x} y={0} w={PANEL_W}>
          <ColumnHead heading={side.spec.heading} tagline={side.spec.tagline} show={side.head} />
          <div style={{ marginTop: ROWS_Y - COLUMN_HEAD_H }}>
            {side.spec.rows.map((row, i) => (
              <Row key={row.title} row={row} h={ROW_H} last={i === side.spec.rows.length - 1} show={side.row(i)} />
            ))}
          </div>
        </Block>
      ))}
    </Stage>
  );
}

export const deploy = defineFigure({
  id: "deploy",
  eyebrow: "How · Where it runs",
  title: "On their own device, or in our cloud",
  caption: "The guide behaves the same in both. Hosted is the convenient default; the device is the safest.",
  notes:
    "Where a presence lives. For ultimate data safety it runs on the family's own hardware: a Kodama device kept in the home or the family office, with the memorome, every model and the voice on it. Nothing leaves the house, it is opened in person with a tap, and it keeps working without us. For convenience it is hosted by us, in the EU: nothing to install, updates and backups handled, reachable from both apps wherever the family is, with a key per donor so that destroying the key removes the archive everywhere. It is the same presence either way: the same memory, the same guide, the same limits. The family chooses, and may change their mind.",
  theme: "plate",
  duration: 4.4,
  steps: [
    { id: "home", label: "their device", to: 1.8 },
    { id: "cloud", label: "our cloud", to: 3.6 },
    { id: "same", label: "the same presence", to: 4.4 },
  ],
  facts: [],
  Component: Deploy,
});
